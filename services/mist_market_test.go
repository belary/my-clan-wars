package services

import (
	"errors"
	"my-clan-wars/models"
	"testing"
	"time"
)

func buildTestMarket(t *testing.T, f *fixture, city int64, level int) {
	t.Helper()
	exec(t, f.s.DB, `INSERT INTO city_building(city_id,building_type_id,slot_no,level)
 SELECT ?,b.id,19,? FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id
 WHERE w.id=? AND b.code='market'`, city, level, f.world)
	rebuildAidCity(t, f, city)
}

func TestMySQLMarketPreview(t *testing.T) {
	f := mistFixture(t)
	a, b := governanceTarget(f), addMarchCity(t, f, "market-recipient")
	ctx := t.Context()
	team := createAlliance(t, f, a, b, "goods")
	if _, err := f.s.ChangeAlliance(ctx, b, acceptAllianceCmd(team, a)); err != nil {
		t.Fatal(err)
	}
	req := MarketShipment{Target: b.City, Wood: 200, Clay: 30, Iron: 30, Crop: 40}
	if _, err := f.s.PreviewMarket(ctx, a, req); !errors.Is(err, ErrMarketProtected) {
		t.Fatal(err)
	}
	f.clock.Add(24 * 3600)
	if _, err := f.s.PreviewMarket(ctx, a, req); !errors.Is(err, ErrMarketRequired) {
		t.Fatal(err)
	}
	buildTestMarket(t, f, a.City, 1)
	rev := scalar(t, f.s.DB, "SELECT read_rev FROM city_mist_stock WHERE city_id=?", a.City)
	q, err := f.s.PreviewMarket(ctx, a, req)
	if err != nil || q.Merchants != 1 || q.Capacity != 300 || q.Speed != 12 || q.Return.Sub(q.Departure) != 2*q.Arrival.Sub(q.Departure) {
		t.Fatal(q, err)
	}
	req.Wood++
	if _, err := f.s.PreviewMarket(ctx, a, req); !errors.Is(err, ErrMarketMerchants) {
		t.Fatal(err)
	}
	if scalar(t, f.s.DB, "SELECT read_rev FROM city_mist_stock WHERE city_id=?", a.City) != rev ||
		scalar(t, f.s.DB, "SELECT COUNT(*) FROM mist_caravan") != 0 {
		t.Fatal("preview changed persisted state")
	}
}

func TestMarketDistances(t *testing.T) {
	for _, tc := range []struct {
		x, y           int
		speed, seconds int64
	}{{3, 4, 12000, 1500}, {3, 4, 15000, 1200}, {1, 1, 12000, 425}} {
		got, err := mistMarchSeconds(0, 0, tc.x, tc.y, tc.speed)
		if err != nil || got != tc.seconds {
			t.Fatal(tc, got, err)
		}
	}
}

func TestMySQLMarketShipment(t *testing.T) {
	f := mistFixture(t)
	a, b := governanceTarget(f), addMarchCity(t, f, "caravan-recipient")
	ctx, db := t.Context(), f.s.DB
	team := createAlliance(t, f, a, b, "goods")
	if _, err := f.s.ChangeAlliance(ctx, b, acceptAllianceCmd(team, a)); err != nil {
		t.Fatal(err)
	}
	f.clock.Add(24 * 3600)
	buildTestMarket(t, f, a.City, 2)
	cmd := MarketDispatch{MarketShipment: MarketShipment{Target: b.City, Wood: 200, Clay: 120, Iron: 80, Crop: 160}, Request: "supply"}
	q, err := f.s.PreviewMarket(ctx, a, cmd.MarketShipment)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Version = q.Version
	receipt, err := f.s.StartMarketShipment(ctx, a, cmd)
	if err != nil || len(receipt.Caravans) != 1 {
		t.Fatal(receipt, err)
	}
	trip := receipt.Caravans[0]
	repeat, err := f.s.StartMarketShipment(ctx, a, cmd)
	if err != nil || repeat.Caravans[0].ID != trip.ID {
		t.Fatal(repeat, err)
	}
	saved, err := f.s.MarketResult(ctx, a, cmd.Request)
	if err != nil || saved.Caravans[0].ID != trip.ID {
		t.Fatal(saved, err)
	}
	if status, err := f.s.Market(ctx, a); err != nil || status.Outbound != 2 || status.Available != 0 {
		t.Fatal(status, err)
	}
	if debit := scalar(t, db, "SELECT -SUM(delta) FROM resource_ledger WHERE city_id=? AND reason=7", a.City); debit != 560*models.Unit {
		t.Fatal(debit)
	}
	if _, err := f.s.ChangeAlliance(ctx, b, AllianceCommand{Request: "leave-in-flight", Action: "leave", Alliance: team.Alliance, Peer: a.City}); err != nil {
		t.Fatal(err)
	}
	// Fix the recipient balances at the arrival second to verify per-resource caps.
	exec(t, db, `UPDATE city_mist_stock SET wood=1100000000,clay=1050000000,iron=1120000000,crop=1190000000,
 settled_at=? WHERE city_id=?`, trip.Arrival, b.City)

	f.clock.Store(trip.Arrival.Unix())
	wake := Wake{World: f.world, City: b.City, Event: scalar(t, db, "SELECT id FROM world_event WHERE event_type=9 AND subject_id=?", trip.ID)}
	exec(t, db, `CREATE TRIGGER fail_caravan BEFORE UPDATE ON mist_caravan FOR EACH ROW
 SIGNAL SQLSTATE '40001' SET MYSQL_ERRNO=1213,MESSAGE_TEXT='rollback shipment'`)
	err = f.s.HandleWake(ctx, wake)
	exec(t, db, "DROP TRIGGER fail_caravan")
	if !Transient(err) || scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE reason=8") != 0 {
		t.Fatal(err)
	}
	restarted := &GameService{DB: db, Now: f.s.Now, MaxCatchup: 64}
	for range 2 {
		if err := restarted.HandleWake(ctx, wake); err != nil {
			t.Fatal(err)
		}
	}
	list, err := restarted.MarketCaravans(ctx, b)
	want := models.Goods{Wood: 100 * models.Unit, Clay: 120 * models.Unit, Iron: 80 * models.Unit, Crop: 10 * models.Unit}
	if err != nil || len(list) != 1 || *list[0].Received != want || *list[0].Overflow != (models.Goods{Wood: 100 * models.Unit, Crop: 150 * models.Unit}) {
		t.Fatal(list, err)
	}
	if status, err := restarted.Market(ctx, a); err != nil || status.Returning != 2 || status.Available != 0 {
		t.Fatal(status, err)
	}
	f.clock.Store(trip.Return.Add(time.Hour).Unix())
	if err := restarted.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if status, err := restarted.Market(ctx, a); err != nil || status.Level != 2 || status.Available != 2 {
		t.Fatal(status, err)
	}
	if got := scalar(t, db, "SELECT SUM(delta) FROM resource_ledger WHERE city_id=? AND reason=8", b.City); got != 310*models.Unit {
		t.Fatal(got)
	}
}

func TestMySQLMarketOccupation(t *testing.T) {
	f := newSiegeFixture(t)
	ctx, db := t.Context(), f.s.DB
	buildTestMarket(t, f.fixture, f.owner.City, 1)
	buildTestMarket(t, f.fixture, f.branch.City, 1)
	f.clock.Add(7200)
	siege, err := f.s.March(ctx, MarchTarget(f.first), siegeCommand(t, f, f.first, 5, "market-capture"))
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Store(siege.Preview.Arrival.Unix() - 1)
	send := func(source, target TrainingTarget, request string) MarketCaravan {
		t.Helper()
		options := MarketShipment{Target: target.City, Wood: 20}
		quote, err := f.s.PreviewMarket(ctx, source, options)
		if err != nil {
			t.Fatal(err)
		}
		receipt, err := f.s.StartMarketShipment(ctx, source, MarketDispatch{MarketShipment: options, Request: request, Version: quote.Version})
		if err != nil {
			t.Fatal(err)
		}
		return receipt.Caravans[0]
	}
	inbound := send(f.owner, f.branch, "inbound-before-occupation")
	outbound := send(f.branch, f.owner, "outbound-before-occupation")
	f.clock.Store(siege.Preview.Arrival.Unix())
	if err := f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	captor := TrainingTarget{f.world, f.first.Player, f.branch.City}
	status, err := f.s.Market(ctx, captor)
	if err != nil || status.Outbound != 1 || status.Available != 0 {
		t.Fatal(status, err)
	}
	f.clock.Store(max(inbound.Return.Unix(), outbound.Return.Unix()) + 60)
	restarted := &GameService{DB: db, Now: f.s.Now, MaxCatchup: 64}
	for range 2 {
		if err := restarted.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	list, err := restarted.MarketCaravans(ctx, captor)
	if err != nil || len(list) != 1 || list[0].ID != inbound.ID || !list[0].ChangedOwner || list[0].Status != 2 || list[0].Received.Wood != 20*models.Unit {
		t.Fatal(list, err)
	}
	if status, err := restarted.Market(ctx, captor); err != nil || status.Available != 1 {
		t.Fatal(status, err)
	}
	if _, err := restarted.MarketCaravans(ctx, f.branch); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if receipt, err := restarted.MarketResult(ctx, f.branch, "outbound-before-occupation"); err != nil || receipt.Caravans[0].ID != outbound.ID {
		t.Fatal(receipt, err)
	}
}
