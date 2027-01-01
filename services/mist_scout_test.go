package services

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"my-clan-wars/models"
)

func scoutOrder(t *testing.T, f *fixture, home MarchTarget, target int64, sel MarchSelection, request string) MarchCommand {
	t.Helper()
	q, err := f.s.MarchPreview(t.Context(), home, sel)
	if err != nil || q.Scout != sel.Scout || q.Target != target || q.Scout && (q.BreaksProtection || q.MaxCarry != 0) {
		t.Fatal(q, err)
	}
	return MarchCommand{MarchSelection: sel, Target: target, Request: request, Version: q.Version}
}

func scoutAdvance(t *testing.T, f *fixture, at time.Time) {
	t.Helper()
	f.clock.Store(at.Unix())
	// Offline catch-up can require several scanner pages, especially when
	// the target's actor yields to an earlier source-city event.
	for range 8 {
		if err := f.s.Tick(t.Context()); err != nil && !errors.Is(err, ErrBacklog) {
			t.Fatal(err)
		}
		if scalar(t, f.s.DB, "SELECT COUNT(*) FROM world_event WHERE world_id=? AND status<>1 AND due_at<=?", f.world, at) == 0 {
			return
		}
	}
	t.Fatal("due events did not drain")
}

func scoutCamps(t *testing.T, f *fixture, home MarchTarget) []MarchSelection {
	t.Helper()
	guide, err := f.s.MistGuide(t.Context(), home.World, home.Player, home.City)
	hcPrivateOK(t, err)
	var camps []MarchSelection
	for _, cell := range guide.Cells {
		if cell.Camp != nil {
			camps = append(camps, MarchSelection{X: cell.X, Y: cell.Y, Code: "obs_shield", Quantity: 1, TargetType: "camp", CampCode: cell.Camp.Code, Scout: true})
		}
	}
	if len(camps) != 5 {
		t.Fatal(camps)
	}
	return camps
}

func TestMySQLScoutParallel(t *testing.T) {
	f, base := trainingFixture(t)
	home := MarchTarget(base)
	ctx, s := t.Context(), f.s
	s.CityActors = true
	exec(t, s.DB, "UPDATE game_world SET march_enabled=1 WHERE id=?", home.World)
	exec(t, s.DB, "UPDATE city_building SET level=5 WHERE city_id=? AND slot_no=2", home.City)
	seedMarchAttacker(t, f, home.City, 20)
	camps := scoutCamps(t, f, home)
	var last time.Time
	for i := range 2 {
		cmd := scoutOrder(t, f, home, 0, camps[i], fmt.Sprintf("scout-first-%d", i))
		r, err := s.March(ctx, home, cmd)
		if err != nil || r.Preview.Limit != 3 || r.Preview.Used != i {
			t.Fatal(r, err)
		}
	}
	cmd := scoutOrder(t, f, home, 0, camps[2], "scout-race")
	type outcome struct {
		cmd MarchCommand
		r   MarchReceipt
		err error
	}
	results := make(chan outcome, 2)
	for i := range 2 {
		c := cmd
		c.Request = fmt.Sprintf("scout-race-%d", i)
		go func() { r, e := s.March(ctx, home, c); results <- outcome{c, r, e} }()
	}
	a, b := <-results, <-results
	if a.err != nil {
		a, b = b, a
	}
	if a.err != nil || !errors.Is(b.err, ErrMarchFull) {
		t.Fatal(a, b)
	}
	if replay, err := s.March(ctx, home, a.cmd); err != nil || !reflect.DeepEqual(replay, a.r) {
		t.Fatal(replay, err)
	}
	if _, err := s.MarchPreview(ctx, home, camps[3]); !errors.Is(err, ErrMarchFull) {
		t.Fatal(err)
	}
	if c := f.city(t); c.Garrison[0].Quantity != 17 || c.TroopUpkeep != 20*models.Unit {
		t.Fatal(c.Garrison, c.TroopUpkeep)
	}
	for i, camp := range camps {
		camp.Scout = false
		camp.Quantity = 3
		r, err := s.March(ctx, home, scoutOrder(t, f, home, 0, camp, fmt.Sprintf("wave-%d", i)))
		if err != nil || r.Preview.Limit != 5 || r.Preview.Used != i {
			t.Fatal(r, err)
		}
		if r.Preview.ExpectedReturn.After(last) {
			last = r.Preview.ExpectedReturn
		}
		if _, err := s.MarchPreview(ctx, home, camp); !errors.Is(err, ErrMarchPending) {
			t.Fatal("repeat attack", err)
		}
	}
	moves, err := s.Marches(ctx, home, FeedQuery{Limit: 10})
	if err != nil || len(moves.Items) != 8 || moves.AttackLimit != 5 || moves.ScoutLimit != 3 || moves.ScoutReturn.IsZero() {
		t.Fatal(moves, err)
	}
	c := f.city(t)
	if len(c.ActiveMarch.All()) != 8 || c.Garrison[0].Quantity != 2 || c.TroopUpkeep != 20*models.Unit {
		t.Fatal(c.ActiveMarch, c.Garrison, c.TroopUpkeep)
	}
	exec(t, s.DB, "UPDATE game_world SET scout_limit=1,attack_limit=2 WHERE id=?", home.World)
	if _, err := s.MarchPreview(ctx, home, camps[3]); !errors.Is(err, ErrMarchFull) {
		t.Fatal(err)
	}
	scoutAdvance(t, f, last)
	reports, err := s.Reports(ctx, home, FeedQuery{Limit: 10})
	if err != nil || len(reports.Items) != 8 {
		t.Fatal(reports, err)
	}
	intel := 0
	left := int64(20)
	for _, r := range reports.Items {
		left -= r.AttackLoss
		if r.Intel != nil {
			intel++
			if r.Winner != 4 || r.Intel.Stock == nil || r.Intel.Guard == "" || r.Intel.Defense <= 0 || r.Loot != (models.Goods{}) || r.AttackLoss != 0 {
				t.Fatal(r)
			}
		}
	}
	c = f.city(t)
	if intel != 3 || c.ActiveMarch != nil || c.Garrison[0].Quantity != left || c.TroopUpkeep != left*models.Unit {
		t.Fatal(c.ActiveMarch, c.Garrison, left, intel)
	}
}

func TestMySQLScoutLimitsAndRecovery(t *testing.T) {
	f, base := trainingFixture(t)
	home := MarchTarget(base)
	ctx, s := t.Context(), f.s
	exec(t, s.DB, "UPDATE game_world SET march_enabled=1,scout_limit=1,attack_limit=1 WHERE id=?", home.World)
	seedMarchAttacker(t, f, home.City, 6)
	camps := scoutCamps(t, f, home)
	var goblin MarchSelection
	for _, sel := range camps {
		if sel.CampCode == "goblin" {
			goblin = sel
			break
		}
	}
	attack := goblin
	attack.Scout = false
	attack.Quantity = 3
	win, err := s.March(ctx, home, scoutOrder(t, f, home, 0, attack, "hit-first"))
	hcPrivateOK(t, err)
	other := camps[0]
	if reflect.DeepEqual(other, goblin) {
		other = camps[1]
	}
	other.Scout = false
	if _, err = s.MarchPreview(ctx, home, other); !errors.Is(err, ErrMarchFull) {
		t.Fatal(err)
	}
	f.clock.Add(1)
	scout, err := s.March(ctx, home, scoutOrder(t, f, home, 0, goblin, "see-recovery"))
	hcPrivateOK(t, err)
	scoutAdvance(t, f, scout.Preview.Arrival)
	page, err := s.Reports(ctx, home, FeedQuery{Limit: 1})
	hcPrivateOK(t, err)
	i := page.Items[0].Intel
	ready := win.Preview.Arrival.Add(campRecovery)
	if i == nil || i.Stock != nil || !i.ReadyAt.Equal(ready) || i.Guard != "" {
		t.Fatal(i)
	}
	scoutAdvance(t, f, win.Preview.ExpectedReturn)
	if c := f.city(t); c.ActiveMarch.ID != scout.MarchID || c.Garrison[0].Quantity != 5 {
		t.Fatal(c.ActiveMarch)
	}
	if _, err = s.MarchPreview(ctx, home, other); err != nil {
		t.Fatal(err)
	}
	other.Scout = true
	if _, err = s.MarchPreview(ctx, home, other); !errors.Is(err, ErrMarchFull) {
		t.Fatal(err)
	}
	scoutAdvance(t, f, scout.Preview.ExpectedReturn)
	if _, err = s.MarchPreview(ctx, home, goblin); !errors.Is(err, ErrCampRecovering) {
		t.Fatal(err)
	}
	scoutAdvance(t, f, ready)
	if q, err := s.MarchPreview(ctx, home, goblin); err != nil || q.Limit != 1 || q.Used != 0 {
		t.Fatal(q, err)
	}
}

func TestMySQLScoutPrivacy(t *testing.T) {
	f, base := trainingFixture(t)
	a := MarchTarget(base)
	ctx, s := t.Context(), f.s
	s.CityActors = true
	exec(t, s.DB, "UPDATE game_world SET march_enabled=1 WHERE id=?", a.World)
	seedMarchAttacker(t, f, a.City, 5)
	f.clock.Add(3600)
	b := addMarchAttacker(t, f, a.City, 5)
	// The same privacy bands apply to mixed garrisons. Replace one infantry
	// with cavalry, so counting only infantry would miss the threshold below.
	exec(t, s.DB, "UPDATE city_troop SET quantity=4 WHERE city_id=?", b.City)
	exec(t, s.DB, `INSERT INTO city_troop(city_id,troop_type_id,quantity)
 SELECT ?,t.id,1 FROM cfg_troop t JOIN game_world w ON w.ruleset_id=t.ruleset_id WHERE w.id=? AND t.code='obs_light_cav'`, b.City, b.World)
	exec(t, s.DB, "UPDATE city_building SET level=1 WHERE city_id=? AND slot_no=2", b.City)
	// Prepare a barracks and a hide. Training must complete before the scout
	// reads the defender, moving it across the five/six soldier threshold.
	exec(t, s.DB, `INSERT INTO city_building(city_id,building_type_id,slot_no,level)
 SELECT ?,b.id,IF(b.code='hide',20,19),1 FROM cfg_building b
 JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND b.code IN ('hide','barracks')`, b.City, b.World)
	rebuildBattleFixture(t, f, b.City)
	fromA, fromB := marchSelectionFor(t, f, b.City, 1), marchSelectionFor(t, f, a.City, 1)
	fromA.Scout, fromB.Scout = true, true
	f.clock.Add(23 * 3600)
	if _, err := s.MarchPreview(ctx, a, fromA); !errors.Is(err, ErrMarchProtected) {
		t.Fatal(err)
	}
	if _, err := s.MarchPreview(ctx, b, fromB); !errors.Is(err, ErrScoutProtected) {
		t.Fatal(err)
	}
	f.clock.Add(3600)
	for i, camp := range scoutCamps(t, f, a)[:2] {
		_, err := s.March(ctx, a, scoutOrder(t, f, a, 0, camp, fmt.Sprintf("mixed-%d", i)))
		hcPrivateOK(t, err)
	}
	r, err := s.March(ctx, a, scoutOrder(t, f, a, b.City, fromA, "player-intel"))
	if err != nil || r.Preview.Used != 2 {
		t.Fatal(r, err)
	}
	if incoming, err := s.IncomingMarches(ctx, b); err != nil || len(incoming.Items) != 0 {
		t.Fatal(incoming, err)
	}
	if page, err := s.Marches(ctx, b, FeedQuery{Limit: 10}); err != nil || len(page.Items) != 0 {
		t.Fatal(page, err)
	}
	_, batch := orderTroops(t, f, TrainingTarget(b), "obs_shield", "train-before-scout", 1)
	if !batch.Order.Finish.Before(r.Preview.Arrival) {
		t.Fatal(batch.Order.Finish)
	}
	scoutAdvance(t, f, r.Preview.Arrival)
	page, err := s.Reports(ctx, a, FeedQuery{Limit: 10})
	hcPrivateOK(t, err)
	var report ReportView
	for _, item := range page.Items {
		if item.MarchID == r.MarchID {
			report = item
		}
	}
	if report.Intel == nil || report.Intel.Garrison != "中等" || len(report.Intel.Resources) != 4 || report.Defense != 0 || !report.At.Equal(r.Preview.Arrival) {
		t.Fatal(report)
	}
	if p, err := s.Reports(ctx, b, FeedQuery{Limit: 10}); err != nil || len(p.Items) != 0 {
		t.Fatal(p, err)
	}
	if _, err = s.Reports(ctx, b, FeedQuery{ID: report.ID}); !errors.Is(err, ErrPrivateMissing) {
		t.Fatal(err)
	}
	if n, err := s.BattleNotifications(ctx, b); err != nil || n.Unread != 0 {
		t.Fatal(n, err)
	}
	if _, err = s.MarchPreview(ctx, a, marchSelectionFor(t, f, b.City, 1)); err != nil {
		t.Fatal(err)
	}
	exec(t, s.DB, "UPDATE city_mist_stock SET wood=0 WHERE city_id=?", b.City)
	scoutAdvance(t, f, r.Preview.ExpectedReturn)
	old, err := s.Reports(ctx, a, FeedQuery{ID: report.ID})
	if err != nil || old.Items[0].Intel.Resources[0] != report.Intel.Resources[0] || f.city(t).Garrison[0].Quantity != 5 {
		t.Fatal(old, err)
	}
}

func TestScoutResourceBands(t *testing.T) {
	const u = models.Unit
	intel := cityIntel(marchAuthority{}, 5, models.Goods{Wood: 99 * u, Clay: 199 * u, Iron: 200 * u, Crop: 600 * u}, 100*u)
	if intel.Stock != nil || intel.Garrison != "少量" || fmt.Sprint(intel.Resources) != "[无 少量 中等 充足]" {
		t.Fatal(intel)
	}
}
