package baseline

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"my-clan-wars/internal/testdb"
	"my-clan-wars/models"
	"my-clan-wars/services"
	"my-clan-wars/settings"
)

type sample struct {
	player, member, city int64
	request              string
	opening              models.Goods
	order                models.Order
}
type dataset struct {
	game   *services.GameService
	dsn    string
	world  int64
	cities []sample
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func faction(t *testing.T, g *services.GameService, world int64) int64 {
	t.Helper()
	var id int64
	must(t, g.DB.QueryRowContext(t.Context(), `SELECT MIN(f.id) FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=?`, world).Scan(&id))
	return id
}

// Keep one completed legacy order in the same database to catch missing world filters.
func legacySample(t *testing.T, g *services.GameService, start time.Time) {
	ctx := t.Context()
	w, err := g.CreateDevWorld(ctx, "legacy", 42)
	must(t, err)
	p, err := g.CreateDevPlayer(ctx, "old-player")
	must(t, err)
	city, err := g.Join(ctx, w, p, faction(t, g, w), "old-capital")
	must(t, err)
	var id int64
	must(t, g.DB.QueryRowContext(ctx, `SELECT c.id FROM city_building c JOIN cfg_building b ON b.id=c.building_type_id WHERE c.city_id=? AND b.code='lumber'`, city.CityID).Scan(&id))
	order, err := g.Upgrade(ctx, w, p, city.CityID, id, "legacy")
	must(t, err)
	g.Now = func() time.Time { return start.Add(5 * time.Second) }
	must(t, g.Tick(ctx))
	replay, err := g.Upgrade(ctx, w, p, city.CityID, id, "legacy")
	must(t, err)
	after, err := g.City(ctx, w, p, city.CityID)
	must(t, err)
	if replay != order || len(after.Orders) != 1 || after.Orders[0].Status != 1 || after.Economy != nil {
		t.Fatal("legacy replay failed")
	}
}

func newDataset(t *testing.T, n int, start time.Time) *dataset {
	t.Helper()
	g, dsn := migratedGame(t)
	return seedDataset(t, g, dsn, n, start)
}

func migratedGame(t *testing.T) (*services.GameService, string) {
	t.Helper()
	ctx := t.Context()
	pool, dsn := testdb.OpenWithDSN(t)
	g, err := services.New(pool)
	must(t, err)
	must(t, settings.MigrateMist(ctx, g.DB, "../../migrations"))
	return g, dsn
}

func seedDataset(t *testing.T, g *services.GameService, dsn string, n int, start time.Time) *dataset {
	t.Helper()
	ctx := t.Context()
	g.Now = func() time.Time { return start.Add(-5 * time.Second) }
	legacySample(t, g, start.Add(-5*time.Second))
	w, err := g.CreateMistWorld(ctx, "mist", 42, os.DirFS("../../docs/design"))
	must(t, err)
	f := faction(t, g, w)
	d := &dataset{game: g, dsn: dsn, world: w, cities: make([]sample, n)}
	for i := range d.cities {
		name := fmt.Sprintf("baseline-%04d", i)
		p, err := g.CreateDevPlayer(ctx, name)
		must(t, err)
		c, err := g.JoinMist(ctx, w, p, f, name)
		must(t, err)
		s := &d.cities[i]
		s.player, s.member, s.city, s.request = p, c.WorldPlayerID, c.CityID, "build-"+name
		b := &s.opening
		must(t, g.DB.QueryRowContext(ctx, "SELECT wood,clay,iron,crop FROM city_mist_stock WHERE city_id=?", s.city).Scan(&b.Wood, &b.Clay, &b.Iron, &b.Crop))
		for _, v := range b.Array() {
			if v != 750*models.Unit {
				t.Fatalf("city=%d unexpected opening %v", s.city, b)
			}
		}
	}
	return d
}
func (d *dataset) build(ctx context.Context, i int) (models.Order, error) {
	s := &d.cities[i]
	return d.game.Build(ctx, d.world, s.player, s.city, services.SiteCommand{Slot: 2, Code: "crop", TargetLevel: 1}, s.request)
}

func TestDataset(t *testing.T) {
	start := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	sizes := []int{2, 32}
	if os.Getenv("SLG_TEST_LARGE_DATASET") == "1" {
		sizes = append(sizes, 1000)
	}
	for _, n := range sizes {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			d := newDataset(t, n, start)
			for i := range d.cities {
				o, err := d.build(t.Context(), i)
				must(t, err)
				if o.TargetLevel != 1 || !o.FinishAt.Equal(start.Add(150*time.Second)) {
					t.Fatal(o)
				}
				again, err := d.build(t.Context(), i)
				must(t, err)
				d.cities[i].order = o
				if again != o {
					t.Fatal("changed order on replay")
				}
			}
			var count int
			must(t, d.game.DB.QueryRow("SELECT COUNT(DISTINCT city_id) FROM world_event WHERE world_id=?", d.world).Scan(&count))
			if count != n {
				t.Fatalf("expected %d cities, got %d", n, count)
			}
			d.game.Now = func() time.Time { return start.Add(150 * time.Second) }
			for page := 0; page < n; page += 64 {
				must(t, d.game.Tick(t.Context()))
			}
			d.reconcile(t)
		})
	}
}
