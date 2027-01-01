package services

import (
	"errors"
	"fmt"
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
	exec(t, f.s.DB, `UPDATE city_building cb JOIN cfg_building b ON b.id=cb.building_type_id
 SET cb.level=3 WHERE cb.city_id=? AND b.code='main'`, a.City)
	rebuildAidCity(t, f, a.City)
	order, err := f.s.Build(ctx, a.World, a.Player, a.City, SiteCommand{Slot: 19, Code: "market", TargetLevel: 2}, "upgrade-market")
	if err != nil {
		t.Fatal(err)
	}
	if status, err := f.s.Market(ctx, a); err != nil || status.Available != 1 {
		t.Fatal(status, err)
	}
	f.clock.Store(order.FinishAt.Unix())
	if err := f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if status, err := f.s.Market(ctx, a); err != nil || status.Available != 2 {
		t.Fatal(status, err)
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
	t.Run("deliver-after-capture", func(t *testing.T) { verifyMarketOccupation(t, false) })
	t.Run("deliver-at-capture-second", func(t *testing.T) { verifyMarketOccupation(t, true) })
}

func verifyMarketOccupation(t *testing.T, sameSecond bool) {
	t.Helper()
	f := newSiegeFixture(t)
	ctx, db := t.Context(), f.s.DB
	buildTestMarket(t, f.fixture, f.owner.City, 1)
	buildTestMarket(t, f.fixture, f.branch.City, 1)
	f.clock.Add(7200)
	siege, err := f.s.March(ctx, MarchTarget(f.first), siegeCommand(t, f, f.first, 5, "market-capture"))
	if err != nil {
		t.Fatal(err)
	}
	depart := siege.Preview.Arrival.Add(-time.Second)
	if sameSecond {
		quote, err := f.s.PreviewMarket(ctx, f.owner, MarketShipment{Target: f.branch.City, Wood: 20})
		if err != nil {
			t.Fatal(err)
		}
		depart = siege.Preview.Arrival.Add(-quote.Arrival.Sub(quote.Departure))
		if depart.Before(f.s.now()) {
			t.Fatal("shipment cannot catch up to the siege in this fixture")
		}
	}
	f.clock.Store(depart.Unix())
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
	if sameSecond && (!inbound.Arrival.Equal(siege.Preview.Arrival) || !outbound.Arrival.Equal(siege.Preview.Arrival)) {
		t.Fatal("expected same-second arrival for the siege and both shipments")
	}
	f.clock.Store(siege.Preview.Arrival.Unix())
	if err := f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	captor := TrainingTarget{f.world, f.first.Player, f.branch.City}
	status, err := f.s.Market(ctx, captor)
	if err != nil || status.Outbound+status.Returning != 1 || status.Available != 0 {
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
	if receipt, err := restarted.MarketResult(ctx, f.branch, "outbound-before-occupation"); err != nil || receipt.Caravans[0].ID != outbound.ID || receipt.Caravans[0].Status != 2 {
		t.Fatal(receipt, err)
	}
}

func TestMySQLMarketTrade(t *testing.T) {
	f := mistFixture(t)
	a, c := governanceTarget(f), addMarchCity(t, f, "buyer-rival")
	ctx, db := t.Context(), f.s.DB
	forest := scalar(t, db, `SELECT f.id FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=? AND f.code='forest'`, f.world)
	p, err := f.s.CreateDevPlayer(ctx, "market-forest")
	if err != nil {
		t.Fatal(err)
	}
	joined, err := f.s.JoinMist(ctx, f.world, p, forest, "market-forest")
	if err != nil {
		t.Fatal(err)
	}
	b := TrainingTarget{f.world, p, joined.CityID}
	for _, city := range []int64{a.City, b.City, c.City} {
		buildTestMarket(t, f, city, 1)
	}
	f.clock.Add(24 * 3600)
	input := MarketOfferInput{GiveType: 1, GiveAmount: 200, WantType: 3, WantAmount: 150, Request: "offer"}
	offer, err := f.s.CreateMarketOffer(ctx, a, input)
	if err != nil {
		t.Fatal(err)
	}
	if status, err := f.s.Market(ctx, a); err != nil || status.Reserved != 1 || status.Available != 0 {
		t.Fatal(status, err)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE reason=7") != 0 {
		t.Fatal("listing debited goods")
	}
	q, err := f.s.PreviewMarketTrade(ctx, b, offer.Offer)
	if err != nil || !q.Buyer.Arrival.Before(q.Seller.Arrival) {
		t.Fatal(q, err)
	}
	qc, err := f.s.PreviewMarketTrade(ctx, c, offer.Offer)
	if err != nil {
		t.Fatal(err)
	}
	accept := MarketOfferAction{Request: "accept", Version: q.Version}
	exec(t, db, fmt.Sprintf(`CREATE TRIGGER fail_second_caravan BEFORE INSERT ON mist_caravan FOR EACH ROW
 BEGIN IF NEW.source_city_id=%d THEN SIGNAL SQLSTATE '40001' SET MYSQL_ERRNO=1213,MESSAGE_TEXT='rollback bilateral shipment'; END IF; END`, b.City))
	_, err = f.s.AcceptMarketOffer(ctx, b, offer.Offer, accept)
	exec(t, db, "DROP TRIGGER fail_second_caravan")
	if !Transient(err) || scalar(t, db, "SELECT COUNT(*) FROM mist_caravan") != 0 ||
		scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE reason=7") != 0 ||
		scalar(t, db, "SELECT status FROM mist_market_offer WHERE id=?", offer.Offer) != 0 {
		t.Fatal("half trade", err)
	}
	type result struct {
		buyer   TrainingTarget
		action  MarketOfferAction
		receipt MarketReceipt
		err     error
	}
	results := make(chan result, 2)
	for _, r := range []result{{buyer: b, action: accept}, {buyer: c, action: MarketOfferAction{Request: "race", Version: qc.Version}}} {
		go func(r result) {
			r.receipt, r.err = f.s.AcceptMarketOffer(ctx, r.buyer, offer.Offer, r.action)
			results <- r
		}(r)
	}
	first, second := <-results, <-results
	if first.err != nil {
		first, second = second, first
	}
	if first.err != nil || !errors.Is(second.err, ErrMarketOfferClosed) || len(first.receipt.Caravans) != 2 {
		t.Fatal(first, second)
	}
	again, err := f.s.AcceptMarketOffer(ctx, first.buyer, offer.Offer, first.action)
	if err != nil || again.Caravans[0].ID != first.receipt.Caravans[0].ID {
		t.Fatal(again, err)
	}
	if count := scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE reason=7"); count != 2 {
		t.Fatal(count)
	}
	if count := scalar(t, db, "SELECT COUNT(*) FROM mist_caravan WHERE offer_id=?", offer.Offer); count != 2 {
		t.Fatal(count)
	}
	firstTrip, secondTrip := first.receipt.Caravans[0], first.receipt.Caravans[1]
	f.clock.Store(max(firstTrip.Return.Unix(), secondTrip.Return.Unix()) + 1)
	for range 2 {
		if err := f.s.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if count := scalar(t, db, "SELECT COUNT(*) FROM mist_caravan WHERE offer_id=? AND status=2", offer.Offer); count != 2 {
		t.Fatal(count)
	}
	input.Request = "offer-cancel"
	cancel, err := f.s.CreateMarketOffer(ctx, a, input)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE city_mist_stock SET wood=0,wood_carry=0,settled_at=? WHERE city_id=?", f.s.now(), a.City)
	own, err := f.s.MarketOffers(ctx, a, true, 0, 3)
	if err != nil || len(own) != 1 || !own[0].Short {
		t.Fatal(own, err)
	}
	if _, err := f.s.PreviewMarketTrade(ctx, b, cancel.Offer); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	action := MarketOfferAction{Request: "cancel-last"}
	for range 2 {
		if _, err := f.s.CancelMarketOffer(ctx, a, cancel.Offer, action); err != nil {
			t.Fatal(err)
		}
	}
	if status, err := f.s.Market(ctx, a); err != nil || status.Available != 1 {
		t.Fatal(status, err)
	}
}

func TestMySQLMarketOfferOccupation(t *testing.T) {
	f := newSiegeFixture(t)
	ctx := t.Context()
	buildTestMarket(t, f.fixture, f.branch.City, 1)
	f.clock.Add(7200)
	offer, err := f.s.CreateMarketOffer(ctx, f.branch, MarketOfferInput{GiveType: 1, GiveAmount: 100, WantType: 3, WantAmount: 100, Request: "branch-offer"})
	if err != nil {
		t.Fatal(err)
	}
	siege, err := f.s.March(ctx, MarchTarget(f.first), siegeCommand(t, f, f.first, 5, "market-offer-capture"))
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Store(siege.Preview.Arrival.Unix())
	if err := f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, f.s.DB, `SELECT COUNT(*) FROM mist_market_offer WHERE id=? AND status=2 AND close_reason='occupation'`, offer.Offer); n != 1 {
		t.Fatal(n)
	}
	captor := TrainingTarget{f.world, f.first.Player, f.branch.City}
	if status, err := f.s.Market(ctx, captor); err != nil || status.Available != 1 {
		t.Fatal(status, err)
	}
}

func TestMySQLMarketAcceptCancelRace(t *testing.T) {
	f := mistFixture(t)
	a, b := governanceTarget(f), addMarchCity(t, f, "cancellation-buyer")
	ctx, db := t.Context(), f.s.DB
	buildTestMarket(t, f, a.City, 1)
	buildTestMarket(t, f, b.City, 1)
	f.clock.Add(24 * 3600)
	offer, err := f.s.CreateMarketOffer(ctx, a, MarketOfferInput{GiveType: 1, GiveAmount: 100, WantType: 3, WantAmount: 100, Request: "race-offer"})
	if err != nil {
		t.Fatal(err)
	}
	q, err := f.s.PreviewMarketTrade(ctx, b, offer.Offer)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	go func() {
		_, err := f.s.AcceptMarketOffer(ctx, b, offer.Offer, MarketOfferAction{Request: "race-accept", Version: q.Version})
		results <- err
	}()
	go func() {
		_, err := f.s.CancelMarketOffer(ctx, a, offer.Offer, MarketOfferAction{Request: "race-cancel"})
		results <- err
	}()
	x, y := <-results, <-results
	if x != nil {
		x, y = y, x
	}
	if x != nil || !errors.Is(y, ErrMarketOfferClosed) {
		t.Fatal(x, y)
	}
	state := scalar(t, db, "SELECT status FROM mist_market_offer WHERE id=?", offer.Offer)
	count := scalar(t, db, "SELECT COUNT(*) FROM mist_caravan WHERE offer_id=?", offer.Offer)
	if state == 1 && count != 2 || state == 2 && count != 0 || state == 0 {
		t.Fatal(state, count)
	}
}

func TestMySQLMarketLastMerchant(t *testing.T) {
	f := mistFixture(t)
	seller, buyer, ally := governanceTarget(f), addMarchCity(t, f, "last-merchant-buyer"), addMarchCity(t, f, "last-merchant-ally")
	ctx, db := t.Context(), f.s.DB
	buildTestMarket(t, f, seller.City, 1)
	buildTestMarket(t, f, buyer.City, 1)
	team := createAlliance(t, f, buyer, ally, "transport")
	if _, err := f.s.ChangeAlliance(ctx, ally, acceptAllianceCmd(team, buyer)); err != nil {
		t.Fatal(err)
	}
	f.clock.Add(24 * 3600)
	offer, err := f.s.CreateMarketOffer(ctx, seller, MarketOfferInput{GiveType: 1, GiveAmount: 200, WantType: 3, WantAmount: 150, Request: "one-merchant-offer"})
	if err != nil {
		t.Fatal(err)
	}
	trade, err := f.s.PreviewMarketTrade(ctx, buyer, offer.Offer)
	if err != nil {
		t.Fatal(err)
	}
	shipment := MarketShipment{Target: ally.City, Crop: 100}
	quote, err := f.s.PreviewMarket(ctx, buyer, shipment)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	go func() {
		_, err := f.s.AcceptMarketOffer(ctx, buyer, offer.Offer, MarketOfferAction{Request: "one-merchant-buy", Version: trade.Version})
		results <- err
	}()
	go func() {
		_, err := f.s.StartMarketShipment(ctx, buyer, MarketDispatch{MarketShipment: shipment, Request: "one-merchant-ship", Version: quote.Version})
		results <- err
	}()
	x, y := <-results, <-results
	if x != nil {
		x, y = y, x
	}
	if x != nil || !errors.Is(y, ErrMarketMerchants) {
		t.Fatal(x, y)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM mist_caravan WHERE world_id=? AND source_city_id=?", f.world, buyer.City) != 1 {
		t.Fatal("merchant allocated twice")
	}
}
