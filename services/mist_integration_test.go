package services

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"my-clan-wars/models"
	"my-clan-wars/settings"
)

func mistFixture(t *testing.T) *fixture {
	t.Helper()
	return mistFixtureWithMigrations(t, func(db *sql.DB) error {
		return settings.MigrateMist(testContext, db, "../migrations")
	})
}

func mistFixtureWithMigrations(t *testing.T, migrate func(*sql.DB) error) *fixture {
	t.Helper()
	f := setupBaseline(t)
	f.s.CityActors = os.Getenv("SLG_TEST_ACTOR_COMMANDS") == "1"
	// Read the pre-migration fixture directly: v1 has no city event queue yet.
	oldStone := scalar(t, f.s.DB, "SELECT stone FROM city_resource WHERE city_id=?", f.joined.CityID)
	other, err := f.s.CreateDevPlayer(testContext, "mist-neighbour")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.JoinMist(testContext, f.world, other, f.faction, "mist-legacy"); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	db := f.s.DB
	for i := 0; i < 2; i++ {
		if err := migrate(db); err != nil {
			t.Fatal(err)
		}
	}
	world, err := f.s.CreateMistWorld(testContext, "mist-test", 42, os.DirFS("../docs/design"))
	if err != nil {
		t.Fatal(err)
	}
	repeated, err := f.s.CreateMistWorld(testContext, "mist-test", 42, nil)
	if err != nil || repeated != world {
		t.Fatal(repeated, err)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM cfg_building_level l JOIN cfg_building b ON b.id=l.building_type_id JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=?", world); n != 375 {
		t.Fatal(n)
	}
	if _, err = f.s.Join(testContext, world, f.player, f.faction, "wrong faction"); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err = f.s.Build(testContext, f.world, f.player, f.joined.CityID, SiteCommand{1, "wood", 1}, "legacy"); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	f.upgrade(t, "lumber", "legacy-ok")
	f.clock.Add(5)
	if err = f.s.Tick(testContext); err != nil {
		t.Fatal(err)
	}
	if after := f.city(t); after.Economy != nil || after.Resources.Balance.Stone != oldStone-10*models.Unit || after.Resources.Rate.Wood != 10000 {
		t.Fatal(after)
	}
	f.world = world
	f.faction = scalar(t, db, "SELECT MIN(f.id) FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=?", world)
	f.joined, err = f.s.Join(testContext, world, f.player, f.faction, "新城")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := f.s.Join(testContext, world, f.player, f.faction, "重试"); err != nil || again != f.joined {
		t.Fatal(again, err)
	}
	if _, err = f.s.JoinMist(testContext, world, other, f.faction, "新城"); !errors.Is(err, ErrNameTaken) {
		t.Fatal(err)
	}
	joined, err := f.s.JoinMist(testContext, world, other, f.faction, "邻村")
	if err != nil {
		t.Fatal(err)
	}
	guide, err := f.s.MistGuide(testContext, world, other, joined.CityID)
	if err != nil || guide.Home != (MapCell{X: 56, Y: 62, Kind: "meadow", Village: "邻村"}) {
		t.Fatal(guide.Home, err)
	}
	return f
}

func (f *fixture) order(c SiteCommand, key string) (models.Order, error) {
	return f.s.Build(testContext, f.world, f.player, f.joined.CityID, c, key)
}

func TestMySQLCityReadBoundary(t *testing.T) {
	f := mistFixture(t)
	city := f.joined.CityID
	db := f.s.DB
	order, err := f.order(SiteCommand{2, "crop", 1}, "queue")
	if err != nil {
		t.Fatal(err)
	}
	var plan string
	if err = db.QueryRow("EXPLAIN ANALYZE "+cityReadSQL, MistRuleset, f.world, city, f.world, city, f.world, f.player).Scan(&plan); err != nil {
		t.Fatal(err)
	}
	t.Log(plan)
	if err = db.QueryRow("EXPLAIN ANALYZE "+stateReadSQL, f.world, MistRuleset, city, f.world, f.player).Scan(&plan); err != nil {
		t.Fatal(err)
	}
	t.Log(plan)
	// A foreign queue must not truncate this city's estimate. Moving it to the
	// global scope must block even when it is in backoff or terminal failure.
	other := scalar(t, db, "SELECT id FROM city WHERE world_id=? AND id<>? LIMIT 1", f.world, city)
	exec(t, db, `INSERT INTO world_event(world_id,city_id,event_type,subject_type,subject_id,due_at,priority,retry_after)
 VALUES(?,?,1,1,987654321,?,10,?)`, f.world, other, order.StartAt.Add(time.Second), order.FinishAt)
	f.clock.Add(5)
	got := f.city(t)
	if got.PendingEvents || !got.Projection.NextEvent.Equal(order.FinishAt) {
		t.Fatal("foreign city blocked read")
	}
	for _, status := range []int{0, 2} {
		exec(t, db, "UPDATE world_event SET city_id=0,status=? WHERE world_id=? AND subject_id=987654321", status, f.world)
		got = f.city(t)
		if !got.PendingEvents || !got.EstimatedAt.Equal(order.StartAt.Add(time.Second)) || !got.Projection.NextEvent.Equal(got.EstimatedAt) {
			t.Fatal("skipped global head", status)
		}
	}
	f.s.CheckUTC = func(a, db, b time.Time) error { return ErrClock }
	if _, err = f.s.City(testContext, f.world, f.player, city); !errors.Is(err, ErrClock) {
		t.Fatal("clock error lost", err)
	}
	if _, err = f.s.City(testContext, f.world, f.player+1, city); !errors.Is(err, ErrForbidden) {
		t.Fatal("owner error lost", err)
	}
}

func TestMySQLMistProjection(t *testing.T) {
	f := mistFixture(t)
	order, err := f.order(SiteCommand{2, "crop", 1}, "projection")
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Add(1)
	first := f.city(t)
	if first.Projection == nil || first.Projection.NextEvent == nil || !first.Projection.NextEvent.Equal(order.FinishAt) || first.Projection.Carry != first.Economy.Carry || first.Projection.Carry == [4]int64{} {
		t.Fatal(first.Projection)
	}
	want, err := first.Economy.At(order.FinishAt)
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Store(order.FinishAt.Unix() + 10)
	pending := f.city(t)
	if !pending.PendingEvents || !pending.EstimatedAt.Equal(order.FinishAt) || *pending.Economy != want || pending.ActiveOrder == nil || *pending.ActiveOrder != order {
		t.Fatal(pending)
	}
	if done, err := f.s.ProcessOne(testContext, f.world); err != nil || !done {
		t.Fatal(done, err)
	}
	after := f.city(t)
	if after.PendingEvents || after.Projection.NextEvent != nil || after.ActiveOrder != nil || after.Economy.Rate == want.Rate {
		t.Fatal(after)
	}
}

func TestMySQLMistOpening(t *testing.T) {
	f := mistFixture(t)
	city := f.city(t)
	guide, err := f.s.MistGuide(testContext, f.world, f.player, city.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(guide.Catalog) != 25 || guide.Home != (MapCell{X: 61, Y: 63, Kind: "meadow", Village: "新城"}) || len(guide.Cells) < 80 || guide.Catalog["crop"].Levels[0].Seconds[0] != 150 || guide.Catalog["market"].Requirements["main"] != 3 {
		t.Fatal(guide.Home, len(guide.Cells), len(guide.Catalog))
	}
	var neighbour bool
	for _, cell := range guide.Cells {
		if cell.Village == "邻村" {
			neighbour = true
		}
		dx, dy := cell.X-61, cell.Y-63
		if dx*dx+4*dy*dy > 64 || cell.Kind == "" {
			t.Fatal(cell)
		}
	}
	if !neighbour {
		t.Fatal("missing visible village")
	}
	if _, err = f.s.MistGuide(testContext, f.world, f.player+1, city.ID); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if len(city.Buildings) != 21 || city.Economy == nil || city.Economy.Population != 4 || city.Economy.Granary != 1200*models.Unit || city.Economy.Warehouse != 1200*models.Unit {
		t.Fatal(city)
	}
	raw, err := json.Marshal(city)
	if err != nil || strings.Contains(string(raw), "crystal") || strings.Contains(string(raw), "stone") || !strings.Contains(string(raw), `"clay":"750000000"`) {
		t.Fatal(string(raw), err)
	}
	if _, err = f.s.Upgrade(testContext, f.world, f.player, f.joined.CityID, city.Buildings[0].ID, "legacy"); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err = f.order(SiteCommand{19, "market", 1}, "early"); !errors.Is(err, ErrPrerequisite) {
		t.Fatal(err)
	}
	if _, err = f.order(SiteCommand{19, "warehouse", 1}, "early-storage"); !errors.Is(err, ErrPrerequisite) {
		t.Fatal(err)
	}
	start := f.clock.Load()
	for i, step := range []struct {
		c               SiteCommand
		time, pop, food int64
		stock           [4]int64
	}{
		{SiteCommand{2, "crop", 1}, 150, 4, 18, [4]int64{680, 660, 680, 730}},
		{SiteCommand{5, "clay", 1}, 370, 6, 16, [4]int64{601, 621, 601, 681}},
		{SiteCommand{1, "wood", 1}, 630, 8, 14, [4]int64{562, 522, 552, 622}},
		{SiteCommand{3, "iron", 1}, 1080, 11, 11, [4]int64{464, 444, 523, 564}},
		{SiteCommand{29, "main", 2}, 3700, 12, 10, [4]int64{385, 406, 460, 547}},
		{SiteCommand{29, "main", 3}, 6920, 13, 9, [4]int64{285, 355, 374, 521}},
		{SiteCommand{19, "market", 1}, 8590, 17, 5, [4]int64{212, 292, 261, 455}},
	} {
		key := step.c.Code + time.Unix(step.time, 0).UTC().Format("150405")
		order, err := f.order(step.c, key)
		if err != nil || order.FinishAt.Unix() != start+step.time {
			t.Fatalf("%d: %+v %v", i, order, err)
		}
		if again, err := f.order(step.c, key); err != nil || again != order {
			t.Fatal("replay", again, err)
		}
		if _, err = f.order(SiteCommand{4, "wood", 1}, "busy"); !errors.Is(err, ErrPending) {
			t.Fatal(err)
		}
		checkStoredCity(t, f, int64(2*i+2))
		f.clock.Store(order.FinishAt.Unix())
		if !f.city(t).PendingEvents {
			t.Fatal("read passed unfinished order")
		}
		if done, err := f.s.ProcessOne(testContext, f.world); !done || err != nil {
			t.Fatal(err)
		}
		checkStoredCity(t, f, int64(2*i+3))
		after := f.city(t).Economy
		if after.Population != step.pop || after.Rate.Crop != step.food*models.Unit {
			t.Fatal(i, *after)
		}
		for j, amount := range after.Balance.Array() {
			if amount/models.Unit != step.stock[j] {
				t.Fatalf("step %d: %v", i, after.Balance)
			}
		}
	}
	if _, err = f.order(SiteCommand{20, "barracks", 1}, "no-rally"); !errors.Is(err, ErrPrerequisite) {
		t.Fatal(err)
	}
	if n := scalar(t, f.s.DB, "SELECT COUNT(*) FROM resource_ledger WHERE city_id=? AND reason=2 AND resource_type=6", city.ID); n != 7 {
		t.Fatal(n)
	}
	embassy, err := f.order(SiteCommand{20, "embassy", 1}, "last-affordable")
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Store(embassy.FinishAt.Unix())
	if _, err = f.order(SiteCommand{40, "wall", 1}, "short"); !errors.Is(err, ErrFunds) {
		t.Fatal(err)
	}
	after := f.city(t)
	checkStoredCity(t, f, 17)
	history, err := f.s.History(t.Context(), f.world, f.player, f.joined.CityID, 0, 20)
	if err != nil || len(history.Items) != 8 || after.ActiveOrder != nil || len(after.Buildings) != 23 {
		t.Fatal("rejected order reserved a plot")
	}
}

func TestMySQLMistRetryAndRollback(t *testing.T) {
	f := mistFixture(t)
	db := f.s.DB
	c := SiteCommand{30, "rally", 1}
	if _, err := f.s.Build(testContext, f.world, f.player+1, f.joined.CityID, c, "other"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	for _, bad := range []SiteCommand{{1, "clay", 1}, {20, "rally", 1}, {30, "market", 1}, {0, "main", 2}, {41, "crop", 1}, {4, "wood", 3}, {19, "main", 1}} {
		if _, err := f.order(bad, "rejected"); err == nil {
			t.Fatal(bad)
		}
	}
	exec(t, db, `CREATE TRIGGER stop_mist BEFORE UPDATE ON city_mist_stock FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='expected failure'`)
	if _, err := f.order(c, "same"); err == nil {
		t.Fatal("failure not injected")
	}
	exec(t, db, "DROP TRIGGER stop_mist")
	checkStoredCity(t, f, 1)
	city := f.city(t)
	if len(city.Buildings) != 21 || city.ActiveOrder != nil || city.Economy.Balance.Wood != 750*models.Unit || scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE city_id=?", city.ID) != 4 {
		t.Fatal(city)
	}
	var wait sync.WaitGroup
	for i := 0; i < 6; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if _, err := f.order(c, "same"); err != nil {
				t.Error(err)
			}
		}()
	}
	wait.Wait()
	if _, err := f.order(SiteCommand{1, "wood", 1}, "same"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	checkStoredCity(t, f, 2)
	city = f.city(t)
	if city.ActiveOrder == nil || len(city.Buildings) != 22 || city.Economy.Balance.Wood != 640*models.Unit {
		t.Fatal(city)
	}
	f.clock.Store(city.ActiveOrder.FinishAt.Unix())
	if _, err := f.order(SiteCommand{4, "wood", 1}, "after"); err != nil {
		t.Fatal(err)
	}
	checkStoredCity(t, f, 4)
	f.clock.Add(3860)
	restarted := &GameService{DB: db, Now: f.s.Now, MaxCatchup: 64}
	if err := restarted.Tick(testContext); err != nil {
		t.Fatal(err)
	}
	city = f.city(t)
	checkStoredCity(t, f, 5)
	if city.Economy.Population != 7 || city.Economy.Rate.Wood != 16*models.Unit || city.Economy.Balance.Wood != 623*models.Unit+533333 {
		t.Fatal(*city.Economy)
	}
}
