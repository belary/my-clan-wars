package baseline

import (
	"encoding/json"
	"errors"
	"my-clan-wars/internal/citystate"
	"reflect"
	"strconv"
	"testing"
	"time"

	"my-clan-wars/internal/sqlstats"
	"my-clan-wars/models"
	"my-clan-wars/services"
)

// The fixed timeline keeps the pre/post comparisons independent of wall time.
// The extra history rows are presentation fixtures, not simulated game events.
func TestCityStateCost(t *testing.T) {
	t.Setenv("SLG_SQL_STATS", "1")
	now := time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC)
	d := newDataset(t, 2, now)
	g, a := d.game, d.cities[0]
	r := newRecorder()
	g.Observer = r
	g.Now = func() time.Time { return now }
	read := func() models.City {
		t.Helper()
		c, err := g.City(t.Context(), d.world, a.player, a.city)
		must(t, err)
		repeat, err := g.City(t.Context(), d.world, a.player, a.city)
		must(t, err)
		if !reflect.DeepEqual(c, repeat) {
			t.Fatal("different snapshot at same UTC second")
		}
		return c
	}
	if read().Economy.Balance.Wood != 750*models.Unit {
		t.Fatal("opening")
	}
	for _, ids := range [][2]int64{{d.world, d.cities[1].player}, {d.world + 1, a.player}} {
		if _, err := g.City(t.Context(), ids[0], ids[1], a.city); !errors.Is(err, services.ErrForbidden) {
			t.Fatal(err)
		}
	}
	now = now.Add(10 * time.Second)
	ctx, st := sqlstats.Start(t.Context())
	o, err := d.build(ctx, 0)
	must(t, err)
	t.Logf("build SELECT=%d total=%d calls=%v", st.Selects, len(st.Calls), st.Calls)
	if st.Selects > 9 || len(st.Calls) > 16 || read().ActiveOrder == nil {
		t.Fatal("missing build")
	}
	var row citystate.Record
	must(t, g.DB.QueryRow("SELECT "+citystate.Columns+" FROM city_mist_stock s WHERE city_id=?", a.city).Scan(row.Dest()...))
	must(t, row.Decode())
	var siteSize, orderSize int
	must(t, g.DB.QueryRow("SELECT JSON_STORAGE_SIZE(buildings),JSON_STORAGE_SIZE(active_order) FROM city_mist_stock WHERE city_id=?", a.city).Scan(&siteSize, &orderSize))
	begin := time.Now()
	for range 1000 {
		_, e := json.Marshal(row.Buildings)
		must(t, e)
		_, e = json.Marshal(row.Active)
		must(t, e)
	}
	t.Logf("city JSON: sites=%d order=%d bytes, encode pair mean=%s", siteSize, orderSize, time.Since(begin)/1000)
	now = o.FinishAt
	ctx, st = sqlstats.Start(t.Context())
	ok, err := g.ProcessOne(ctx, d.world)
	must(t, err)
	t.Logf("complete SELECT=%d total=%d calls=%v locks=%v", st.Selects, len(st.Calls), st.Calls, r.times["lock_queries"])
	if !ok || st.Selects == 0 || st.Selects > 8 || len(st.Calls) > 13 {
		t.Fatal("missing completion")
	}
	done := read()
	if done.PendingEvents || done.Economy.Rate.Crop != 18*models.Unit {
		t.Fatal(done)
	}
	for i := 1; i < 128; i++ {
		_, err = g.DB.Exec(`INSERT INTO game_order(world_id,city_id,queue_type,order_type,building_id,expected_level,target_level,cost_snapshot,start_at,finish_at,status,completed_at)
   SELECT world_id,city_id,queue_type,order_type,building_id,expected_level,target_level,cost_snapshot,start_at,finish_at,status,completed_at FROM game_order WHERE id=?`, o.ID)
		must(t, err)
	}
	long := read()
	if !reflect.DeepEqual(done, long) {
		t.Fatal("long history")
	}
	var before int64
	seen := map[int64]bool{}
	for {
		page, err := g.History(t.Context(), d.world, a.player, a.city, before, 17)
		must(t, err)
		for _, item := range page.Items {
			if seen[item.ID] || (before != 0 && item.ID >= before) || item.Status != 1 {
				t.Fatal("invalid history", item)
			}
			seen[item.ID] = true
			before = item.ID
		}
		if page.Next == nil {
			break
		}
		if len(page.Items) != 17 || *page.Next != strconv.FormatInt(before, 10) {
			t.Fatal("invalid cursor")
		}
	}
	if len(seen) != 128 {
		t.Fatal(len(seen))
	}
}
