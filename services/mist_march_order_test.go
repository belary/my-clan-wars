package services

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

func startMarchTroops(t *testing.T, f *fixture, city TrainingTarget, quantity int64) {
	t.Helper()
	order := trainingBarracks(t, f, city)
	f.clock.Store(order.FinishAt.Unix())
	if err := f.s.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	_, batch := orderTroops(t, f, city, "obs_shield", "march-training", quantity)
	f.clock.Store(batch.Order.Finish.Unix())
	if err := f.s.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func marchSelectionFor(t *testing.T, f *fixture, city int64, quantity int64) MarchSelection {
	t.Helper()
	var c MarchSelection
	if err := f.s.DB.QueryRow("SELECT t.x,t.y FROM city c JOIN map_tile t ON t.id=c.tile_id WHERE c.id=?", city).Scan(&c.X, &c.Y); err != nil {
		t.Fatal(err)
	}
	c.Quantity, c.Code = quantity, "obs_shield"
	return c
}

func TestMySQLMarchDeparture(t *testing.T) {
	f, base := trainingFixture(t)
	db, ctx := f.s.DB, t.Context()
	from := MarchTarget(base)
	to := addMarchCity(t, f, "destination")
	f.clock.Add(24 * 3600)
	sel := marchSelectionFor(t, f, to.City, 2)
	for _, check := range []struct {
		source MarchTarget
		want   error
	}{
		{from, ErrMarchDisabled},
		{MarchTarget{f.world, to.Player, from.City}, ErrForbidden},
		{MarchTarget{f.world - 1, f.player, from.City}, ErrForbidden},
	} {
		if _, err := f.s.MarchPreview(ctx, check.source, sel); !errors.Is(err, check.want) {
			t.Fatal(check, err)
		}
	}
	exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", f.world)
	exec(t, db, `UPDATE cfg_building_level l JOIN cfg_building b ON b.id=l.building_type_id
 SET l.effects=JSON_REMOVE(l.effects,'$.wall_flat_defense') WHERE b.code='wall' AND l.level=1`)
	if _, err := f.s.MarchPreview(ctx, from, sel); !errors.Is(err, ErrMarchDisabled) {
		t.Fatal("missing battle configuration allowed", err)
	}
	exec(t, db, `UPDATE cfg_building_level l JOIN cfg_building b ON b.id=l.building_type_id
 SET l.effects=JSON_SET(l.effects,'$.wall_flat_defense',10) WHERE b.code='wall' AND l.level=1`)
	if _, err := f.s.MarchPreview(ctx, from, sel); !errors.Is(err, ErrPrerequisite) {
		t.Fatal("missing rally allowed", err)
	}
	startMarchTroops(t, f, base, 2)
	orderTroops(t, f, base, "obs_shield", "more-troops", 1) // Pending, so it cannot depart.
	if _, err := f.s.MarchPreview(ctx, from, marchSelectionFor(t, f, to.City, 3)); !errors.Is(err, ErrMarchTroops) {
		t.Fatal("pending training was available to march", err)
	}
	if _, err := f.s.MarchPreview(ctx, from, marchSelectionFor(t, f, from.City, 1)); !errors.Is(err, ErrMarchTarget) {
		t.Fatal("self target allowed", err)
	}
	before := f.city(t)
	targetBefore, err := f.s.City(ctx, to.World, to.Player, to.City)
	if err != nil {
		t.Fatal(err)
	}
	q, err := f.s.MarchPreview(ctx, from, sel)
	if err != nil || q.Remaining != 0 || q.Upkeep != 2*models.Unit || q.MaxCarry != 48*models.Unit ||
		q.Target != to.City || q.Version == "" || !reflect.DeepEqual(before, f.city(t)) {
		t.Fatal(q, err)
	}
	stale := MarchCommand{MarchSelection: sel, Target: to.City, Request: "stale", Version: q.Version}
	stale.X, stale.Y = marchSelectionFor(t, f, from.City, 1).X, marchSelectionFor(t, f, from.City, 1).Y
	if _, err = f.s.March(ctx, from, stale); !errors.Is(err, ErrQuoteChanged) {
		t.Fatal("changed target accepted", err)
	}
	cmd := MarchCommand{MarchSelection: sel, Target: q.Target, Request: "depart", Version: q.Version}
	got, err := f.s.March(ctx, from, cmd)
	if err != nil || got.MarchID <= 0 || !reflect.DeepEqual(got.Preview, q) {
		t.Fatal(got, q, err)
	}
	out := f.city(t)
	other, err := f.s.City(ctx, to.World, to.Player, to.City)
	if err != nil || other.ReadRevision != targetBefore.ReadRevision+1 || other.ActiveMarch != nil ||
		other.Projection.NextEvent == nil || !other.Projection.NextEvent.Equal(q.Arrival) || *other.Economy != *targetBefore.Economy {
		t.Fatal("target projection or stock incorrect", other, err)
	}
	if out.ReadRevision != before.ReadRevision+1 || len(out.Garrison) != 0 || out.ActiveMarch == nil ||
		out.ActiveMarch.Quantity != 2 || out.ActiveTraining == nil || out.TroopUpkeep != 2*models.Unit ||
		out.Economy.Rate.Crop != before.Economy.Rate.Crop || out.TroopReserved != before.TroopReserved {
		t.Fatal("outbound troop projection or crop rate incorrect", out)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM city_troop WHERE city_id=?", from.City) != 0 ||
		scalar(t, db, `SELECT COUNT(*) FROM world_event WHERE event_type=3 AND subject_type=2 AND subject_id=?
 AND world_id=? AND city_id=? AND peer_city_id=? AND due_at=?`, got.MarchID, f.world, to.City, from.City, q.Arrival) != 1 {
		t.Fatal("march authority is inconsistent")
	}
	checkStoredCity(t, f, out.ReadRevision)
	if _, err = f.s.MarchPreview(ctx, from, sel); !errors.Is(err, ErrMarchPending) {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE march_troop SET quantity=0 WHERE march_id=?", got.MarchID)
	expectInvalidMarchRebuild(t, f)
}

func expectInvalidMarchRebuild(t *testing.T, f *fixture) {
	t.Helper()
	ctx, id := t.Context(), f.joined.CityID
	tx, err := f.s.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	stock, err := models.LoadMist(ctx, tx, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = citystate.Derive(ctx, tx, id, stock); err == nil {
		t.Fatal("invalid march details admitted")
	}
}

func TestMySQLMarchRollback(t *testing.T) {
	f, base := trainingFixture(t)
	db, ctx := f.s.DB, t.Context()
	destination := addMarchCity(t, f, "rollback-destination")
	f.clock.Add(24 * 3600)
	startMarchTroops(t, f, base, 2)
	exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", f.world)
	f.clock.Add(1) // Produce a ledger row during the failed departure attempts.
	from := MarchTarget(base)
	selection := marchSelectionFor(t, f, destination.City, 2)
	p, err := f.s.MarchPreview(ctx, from, selection)
	if err != nil {
		t.Fatal(err)
	}
	original, err := f.s.City(ctx, destination.World, destination.Player, destination.City)
	if err != nil {
		t.Fatal(err)
	}
	home := f.city(t)
	ledger := scalar(t, db, "SELECT COUNT(*) FROM resource_ledger")
	for _, point := range []struct{ name, action, table string }{
		{"request", "INSERT", "command_request"},
		{"march", "INSERT", "army_march"},
		{"detail", "INSERT", "march_troop"},
		{"garrison", "DELETE", "city_troop"},
		{"event", "INSERT", "world_event"},
		{"production", "INSERT", "resource_ledger"},
		{"source_projection", "UPDATE", "city_mist_stock"},
		{"target_projection", "UPDATE", "city_mist_stock"},
		{"receipt", "UPDATE", "command_request"},
	} {
		t.Run(point.name, func(t *testing.T) {
			body := "SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='march test failure'"
			if point.name == "target_projection" {
				body = fmt.Sprintf("BEGIN IF NEW.city_id=%d THEN %s; END IF; END", destination.City, body)
			}
			exec(t, db, "CREATE TRIGGER march_rollback BEFORE "+point.action+" ON "+point.table+" FOR EACH ROW "+body)
			defer exec(t, db, "DROP TRIGGER march_rollback")
			cmd := MarchCommand{MarchSelection: selection, Target: p.Target, Request: "fault-" + point.name, Version: p.Version}
			if _, err := f.s.March(ctx, from, cmd); err == nil || !strings.Contains(err.Error(), "march test failure") {
				t.Fatal("failure did not occur at", point.name, err)
			}
			if _, err := f.s.MarchResult(ctx, from, cmd.Request); !errors.Is(err, ErrMarchReceipt) {
				t.Fatal(err)
			}
			other, err := f.s.City(ctx, destination.World, destination.Player, destination.City)
			if err != nil || !reflect.DeepEqual(original, other) || !reflect.DeepEqual(home, f.city(t)) ||
				scalar(t, db, "SELECT COUNT(*) FROM army_march") != 0 ||
				scalar(t, db, "SELECT COUNT(*) FROM march_troop") != 0 ||
				scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE subject_type=2") != 0 ||
				scalar(t, db, "SELECT COUNT(*) FROM resource_ledger") != ledger ||
				scalar(t, db, "SELECT quantity FROM city_troop WHERE city_id=?", from.City) != 2 {
				t.Fatal("fault left partially persisted march", point.name, err)
			}
		})
	}
	got, err := f.s.March(ctx, from, MarchCommand{MarchSelection: selection, Target: p.Target, Request: "fault-receipt", Version: p.Version})
	if err != nil || got.MarchID == 0 || scalar(t, db, "SELECT COUNT(*) FROM army_march") != 1 {
		t.Fatal(got, err)
	}
}

func TestMySQLMarchMode(t *testing.T) {
	f, base := trainingFixture(t)
	home := MarchTarget(base)
	ctx, s := t.Context(), f.s
	s.CityActors = true
	exec(t, s.DB, "UPDATE game_world SET march_enabled=1 WHERE id=?", home.World)
	seedMarchAttacker(t, f, home.City, 6)
	peer := addMarchAttacker(t, f, home.City, 2)

	var camp MarchSelection
	for _, c := range scoutCamps(t, f, home) {
		if c.CampCode == "bandit" {
			camp = c
			break
		}
	}
	camp.Scout, camp.Quantity = false, 6
	ordinary, err := s.MarchPreview(ctx, home, camp)
	hcPrivateOK(t, err)
	camp.Mode = modeRaid
	raid, err := s.MarchPreview(ctx, home, camp)
	hcPrivateOK(t, err)
	if ordinary.Mode != modeAttack || raid.Mode != modeRaid || raid.Version == ordinary.Version || raid.Limit != ordinary.Limit || raid.BreaksProtection {
		t.Fatal(ordinary, raid)
	}
	cmd := MarchCommand{MarchSelection: camp, Request: "raid-camp", Version: ordinary.Version}
	if _, err = s.March(ctx, home, cmd); !errors.Is(err, ErrQuoteChanged) {
		t.Fatal("raid with ordinary quote", err)
	}
	cmd.Version = raid.Version
	sent, err := s.March(ctx, home, cmd)
	hcPrivateOK(t, err)
	if got, err := s.MarchResult(ctx, home, cmd.Request); err != nil || !reflect.DeepEqual(got, sent) || !reflect.DeepEqual(got.Preview, raid) {
		t.Fatal(got, err)
	}
	cmd.Mode = modeAttack
	if _, err = s.March(ctx, home, cmd); !errors.Is(err, ErrConflict) {
		t.Fatal("different mode replayed", err)
	}
	scoutAdvance(t, f, raid.ExpectedReturn)
	page, err := s.Reports(ctx, home, FeedQuery{Limit: 1})
	hcPrivateOK(t, err)
	report := page.Items[0]
	if report.AttackLoss != 0 || report.DefenseLoss != 2 || report.Loot != (models.Goods{Wood: 50 * models.Unit, Clay: 42 * models.Unit, Iron: 20 * models.Unit, Crop: 20 * models.Unit}) {
		t.Fatal(report)
	}

	f.clock.Add(24 * 3600)
	city := marchSelectionFor(t, f, peer.City, 6)
	city.Mode = modeRaid
	q, err := s.MarchPreview(ctx, home, city)
	hcPrivateOK(t, err)
	r, err := s.March(ctx, home, MarchCommand{MarchSelection: city, Target: peer.City, Request: "raid-city", Version: q.Version})
	hcPrivateOK(t, err)
	scoutAdvance(t, f, q.ExpectedReturn)
	if scalar(t, s.DB, "SELECT report_type FROM battle_report WHERE march_id=?", r.MarchID) != 2 || f.city(t).ActiveMarch != nil {
		t.Fatal("player city raid did not finish")
	}
}
