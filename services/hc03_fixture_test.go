//go:build hc03

package services

import (
	"fmt"
	"github.com/go-sql-driver/mysql"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

func hcMust(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type arena struct {
	window  int
	yieldMS int
	scan    *hoScan
	legal   []HCAction
	extra   []MarchTarget
	*fixture
	home, target, cold, train MarchTarget
	due                       time.Time
	initial                   map[int64]int64
	count                     int
	ref                       [3]hcSnapshot
	dsn                       string
}

func newArena(t *testing.T, n int, layout string, controls bool) *arena {
	t.Helper()
	f, first := trainingFixture(t)
	db := f.s.DB
	var uuid, schema string
	hcMust(t, db.QueryRow("SELECT @@server_uuid,DATABASE()").Scan(&uuid, &schema))
	if uuid != os.Getenv("HC03_UUID") || !strings.HasPrefix(schema, "slg_test_") {
		t.Fatal("unexpected instance")
	}
	cfg, err := mysql.ParseDSN(os.Getenv("SLG_TEST_DSN"))
	hcMust(t, err)
	cfg.DBName = schema
	a := &arena{fixture: f, count: n, dsn: cfg.FormatDSN(), initial: map[int64]int64{}}
	exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", f.world)
	if n > 1000 {
		// Keep the 128x128 distance rules. Supplement only unoccupied,
		// buildable tiles in this disposable world if meadows run out.
		const free = " FROM map_tile t WHERE t.world_id=? AND t.can_found_city=1 AND NOT EXISTS (SELECT 1 FROM city c WHERE c.tile_id=t.id) AND t.resource_bonus->>'$.kind'"
		available := scalar(t, db, "SELECT COUNT(*)"+free+"='meadow'", f.world)
		missing := max(0, n-int(available))
		t.Log("free meadows", available, "supplement", missing)
		if missing > 0 {
			exec(t, db, "UPDATE map_tile t SET terrain_type=1,resource_bonus=JSON_OBJECT('kind','meadow') WHERE world_id=? AND can_found_city=1 AND NOT EXISTS (SELECT 1 FROM city c WHERE c.tile_id=t.id) AND resource_bonus->>'$.kind'<>'meadow' ORDER BY y DESC,x DESC LIMIT ?", f.world, missing)
			if scalar(t, db, "SELECT COUNT(*)"+free+"='meadow'", f.world) < int64(n) {
				t.Fatal("insufficient free meadows")
			}
		}
	}
	actors := []MarchTarget{MarchTarget(first)}
	add := func() MarchTarget {
		c := MarchTarget(addMarchCity(t, f, fmt.Sprintf("arena-%03d", len(actors))))
		actors = append(actors, c)
		return c
	}
	targets := 1
	if layout == "spread" {
		targets = n
	}
	for len(actors) < max(1, n)+targets {
		add()
		if len(actors)%300 == 0 {
			t.Log("cities", len(actors), time.Now().UTC())
		}
	}
	src, dst := actors[:n], actors[n:]
	if layout == "low" || layout == "legal" {
		src, dst = actors[1:], actors[:1]
	}
	a.home, a.target = src[0], dst[0]
	for _, s := range src {
		seedMarchAttacker(t, f, s.City, 4)
		a.initial[s.City] = 4
	}
	for _, d := range dst {
		seedMarchAttacker(t, f, d.City, 1)
		a.initial[d.City] = 1
	}
	a.due = time.Unix(f.clock.Load(), 0).UTC().Add(3 * 24 * time.Hour)
	if layout == "legal" {
		a.prepareLegal(t, add)
	}
	if controls {
		// Place the unrelated building in the same default shard, and the
		// unrelated training order in another one. Their work is independent.
		var same, diff MarchTarget
		for i := 0; i < 200 && (same.City == 0 || diff.City == 0); i++ {
			c := add()
			if HCShard(c) == HCShard(a.target) {
				same = c
			} else if diff.City == 0 {
				diff = c
			}
		}
		if same.City == 0 || diff.City == 0 {
			t.Fatal("no control cities")
		}
		if layout == "swap" {
			same, diff = diff, same
		}
		a.cold = same
		a.train = diff
		a.initial[same.City] = 0
		a.initial[diff.City] = 0
		order := trainingBarracks(t, f, TrainingTarget(diff))
		f.clock.Store(order.FinishAt.Unix())
		hcMust(t, f.s.Tick(t.Context()))
		guide, err := f.s.MistGuide(t.Context(), f.world, same.Player, same.City)
		hcMust(t, err)
		seconds := guide.Catalog["crop"].Levels[0].Seconds[0]
		f.clock.Store(a.due.Unix() - seconds)
		build := trainingBuild(t, f, TrainingTarget(same), SiteCommand{2, "crop", 1})
		if !build.FinishAt.Equal(a.due) {
			t.Fatal("build deadline", build, seconds)
		}
		q, err := f.s.TrainingPreview(t.Context(), TrainingTarget(diff), "obs_shield", 1)
		hcMust(t, err)
		f.clock.Store(a.due.Unix() - q.UnitSeconds)
		_, tr := orderTroops(t, f, TrainingTarget(diff), "obs_shield", "independent", 1)
		if !tr.Order.Finish.Equal(a.due) {
			t.Fatal("training deadline")
		}
	}
	type route struct {
		source                 MarchTarget
		target, depart, arrive int64
	}
	var routes []route
	speed := scalar(t, db, "SELECT CAST(speed_tiles_per_hour*1000 AS UNSIGNED) FROM cfg_troop WHERE code='obs_shield' LIMIT 1")
	for i, c := range src[:n] {
		d := dst[i%len(dst)]
		p, q := marchSelectionFor(t, f, c.City, 1), marchSelectionFor(t, f, d.City, 1)
		seconds, err := mistMarchSeconds(p.X, p.Y, q.X, q.Y, speed)
		hcMust(t, err)
		due := a.due.Unix()
		if layout == "stream50" {
			due += int64(i / 50)
		}
		if layout == "stream" {
			due += int64(i / 20)
		}
		a.window = max(a.window, int(due-a.due.Unix())+1)
		routes = append(routes, route{c, d.City, due - seconds, due})
	}
	sort.SliceStable(routes, func(i, j int) bool { return routes[i].depart < routes[j].depart })
	began := time.Now()
	for i, r := range routes {
		f.clock.Store(r.depart)
		receipt, _ := hcSend(t, f, r.source, r.target, 4, fmt.Sprintf("attack-%d", i))
		if receipt.Preview.Arrival.Unix() != r.arrive {
			t.Fatal("wrong arrival", i)
		}
	}
	if a.window > 5 {
		elapsed := time.Since(began)
		accepted := scalar(t, db, "SELECT COUNT(DISTINCT m.source_city_id) FROM army_march m JOIN command_request c ON c.id=m.command_request_id")
		t.Logf("staged=%d accepted=%d seconds=%.6f", n, accepted, elapsed.Seconds())
		if accepted != int64(n) {
			t.Fatal("independent arrivals")
		}
	}
	if scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE event_type=3 AND status=0") != int64(n) {
		t.Fatal("missing arrivals")
	}
	a.save(t)
	t.Log("fixture ready", layout, n, time.Now().UTC())
	a.ref[0] = a.snapshot(t, 0)
	f.clock.Store(a.due.Unix() + int64(max(10, a.window-1)))
	for {
		ok, err := f.s.ProcessOne(t.Context(), f.world)
		hcMust(t, err)
		if !ok {
			break
		}
	}
	a.ref[1] = a.snapshot(t, 0)
	if len(a.ref[1].Rows["reports"]) != n {
		t.Fatal("serial reference", len(a.ref[1].Rows["reports"]))
	}
	a.returns(t, a.due)
	a.ref[2] = a.snapshot(t, 0)
	t.Log("serial verified", layout, n, time.Now().UTC())
	return a
}

var hcTables = []string{"army_march", "march_troop", "city_troop", "battle_report", "world_event", "game_order", "city_building", "command_request", "resource_ledger", "city_mist_stock"}

// These tables exist only in the disposable schema. Reuse the same primary
// keys and order in every trial. Generated columns are derived by MySQL.
func (a *arena) save(t *testing.T) {
	for _, name := range hcTables {
		exec(t, a.s.DB, "CREATE TABLE hc_"+name+" AS SELECT * FROM "+name)
	}
}
func (a *arena) restore(t *testing.T) {
	tx, err := a.s.DB.BeginTx(t.Context(), nil)
	hcMust(t, err)
	defer tx.Rollback()
	for _, table := range hcTables {
		var cols string
		hcMust(t, tx.QueryRow("SELECT GROUP_CONCAT(CONCAT(CHAR(96),column_name,CHAR(96)) ORDER BY ordinal_position) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name=? AND generation_expression=''", table).Scan(&cols))
		_, err = tx.Exec("DELETE FROM " + table)
		hcMust(t, err)
		_, err = tx.Exec("INSERT INTO " + table + " (" + cols + ") SELECT " + cols + " FROM hc_" + table)
		hcMust(t, err)
	}
	hcMust(t, tx.Commit())
	hcCompare(t, a.ref[0], a.snapshot(t, 0))
}

// Translate the historical fixture to a future UTC second before allowing
// any intake. Preserve all elapsed times, including production remainders.
func (a *arena) shift(t *testing.T, due time.Time) {
	delta := due.Unix() - a.due.Unix()
	tx, err := a.s.DB.BeginTx(t.Context(), nil)
	hcMust(t, err)
	defer tx.Rollback()
	for _, row := range []struct {
		table, cols string
		paths       map[string][]string
	}{
		{"city_mist_stock", "settled_at next_event_at", map[string][]string{"active_order": {"start_at", "finish_at"}, "active_training": {"start_at", "finish_at"}, "active_march": {"due_at"}}},
		{"army_march", "departure_at arrival_at", nil},
		{"game_order", "start_at finish_at completed_at", nil},
		{"command_request", "effective_at", map[string][]string{"result": {"departure_at", "terms.arrival_at", "terms.expected_return_at", "start_at", "finish_at", "order.start_at", "order.finish_at"}}},
		{"world_event", "due_at processed_at", nil},
		{"resource_ledger", "effective_at", nil},
	} {
		var sets []string
		for _, col := range strings.Fields(row.cols) {
			sets = append(sets, fmt.Sprintf("%s=TIMESTAMPADD(SECOND,%d,%s)", col, delta, col))
		}
		for col, paths := range row.paths {
			var terms []string
			for _, path := range paths {
				terms = append(terms, fmt.Sprintf("'$.%[1]s',DATE_FORMAT(TIMESTAMPADD(SECOND,%[2]d,STR_TO_DATE(%[3]s->>'$.%[1]s','%%Y-%%m-%%dT%%H:%%i:%%sZ')),'%%Y-%%m-%%dT%%H:%%i:%%sZ')", path, delta, col))
			}
			sets = append(sets, col+"=JSON_REPLACE("+col+","+strings.Join(terms, ",")+")")
		}
		_, err = tx.Exec("UPDATE " + row.table + " SET " + strings.Join(sets, ","))
		hcMust(t, err)
	}
	hcMust(t, tx.Commit())
	if scalar(t, a.s.DB, "SELECT COUNT(*) FROM world_event e JOIN army_march m ON m.id=e.subject_id AND e.due_at=m.arrival_at JOIN command_request c ON c.id=m.command_request_id AND c.effective_at=m.departure_at WHERE e.event_type=3 AND e.status=0 AND e.due_at BETWEEN ? AND TIMESTAMPADD(SECOND,?,?)", due, max(4, a.window-1), due) != int64(a.count) {
		t.Fatal("shifted arrival mismatch")
	}
}

var hcStamp = regexp.MustCompile(`[0-9]{4}-[0-9]{2}-[0-9]{2}[T ][0-9]{2}:[0-9]{2}:[0-9]{2}`)

func (a *arena) snapshot(t *testing.T, delta time.Duration) hcSnapshot {
	v := hcRead(t, a.fixture, a.initial)
	if delta == 0 {
		return v
	}
	for id, c := range v.Cities {
		c.Economy.SettledAt = c.Economy.SettledAt.Add(-delta)
		if c.Due.Valid {
			c.Due.Time = c.Due.Time.Add(-delta)
		}
		if c.March != nil {
			c.March.Due = c.March.Due.Add(-delta)
		}
		if c.Active != nil {
			c.Active.StartAt = c.Active.StartAt.Add(-delta)
			c.Active.FinishAt = c.Active.FinishAt.Add(-delta)
		}
		if c.Training != nil {
			c.Training.Start = c.Training.Start.Add(-delta)
			c.Training.Finish = c.Training.Finish.Add(-delta)
		}
		v.Cities[id] = c
	}
	for _, rows := range v.Rows {
		for i, row := range rows {
			rows[i] = hcStamp.ReplaceAllStringFunc(row, func(x string) string {
				format := "2006-01-02" + x[10:11] + "15:04:05"
				at, err := time.Parse(format, x)
				hcMust(t, err)
				return at.Add(-delta).Format(format)
			})
		}
	}
	return v
}

func (a *arena) returns(t *testing.T, due time.Time) {
	a.clock.Store(due.Add(3 * 24 * time.Hour).Unix())
	for i := 0; i < 8+a.count/64; i++ {
		if scalar(t, a.s.DB, "SELECT COUNT(*) FROM world_event WHERE status<>1") == 0 {
			return
		}
		hcMust(t, a.s.Tick(t.Context()))
	}
	t.Fatal("unfinished returns")
}
