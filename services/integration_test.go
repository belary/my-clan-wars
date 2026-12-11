package services

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-sql-driver/mysql"
	"my-clan-wars/models"
	"my-clan-wars/settings"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fixture struct {
	s                      *GameService
	world, player, faction int64
	joined                 models.JoinResult
	clock                  *atomic.Int64
}

var testContext = context.Background()

func setup(t *testing.T) *fixture {
	t.Helper()
	dsn := os.Getenv("SLG_TEST_DSN")
	if dsn == "" {
		t.Skip("SLG_TEST_DSN unset: real MySQL integration test skipped")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	host, _, err := net.SplitHostPort(cfg.Addr)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() || cfg.DBName != "" {
		t.Fatal("SLG_TEST_DSN must target loopback TCP with no database; tests create isolated slg_test_* databases")
	}
	admin, err := settings.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	var random [8]byte
	if _, err = rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	database := fmt.Sprintf("slg_test_%x", random)
	if _, err = admin.Exec("CREATE DATABASE " + database + " CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP DATABASE " + database); err != nil {
			t.Error(err)
		}
	})
	cfg.DBName = database
	gdb, err := settings.InitDb(cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(gdb)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.DB.Close() })
	if err = settings.Migrate(testContext, s.DB, "../migrations/000001_init.up.sql"); err != nil {
		t.Fatal(err)
	}
	clock := new(atomic.Int64)
	clock.Store(time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC).Unix())
	s.Now = func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	world, err := s.CreateDevWorld(testContext, "test-world", 42)
	if err != nil {
		t.Fatal(err)
	}
	player, err := s.CreateDevPlayer(testContext, "test-player")
	if err != nil {
		t.Fatal(err)
	}
	var faction int64
	err = s.DB.QueryRow("SELECT MIN(id) FROM cfg_faction").Scan(&faction)
	if err != nil {
		t.Fatal(err)
	}
	joined, err := s.Join(testContext, world, player, faction, "test-lord")
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{s, world, player, faction, joined, clock}
}
func (f *fixture) building(t *testing.T, code string) int64 {
	t.Helper()
	var id int64
	if err := f.s.DB.QueryRow(`SELECT cb.id FROM city_building cb JOIN cfg_building b ON b.id=cb.building_type_id WHERE cb.city_id=? AND b.code=?`, f.joined.CityID, code).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
func (f *fixture) upgrade(t *testing.T, code, key string) models.Order {
	t.Helper()
	out, err := f.s.Upgrade(testContext, f.world, f.player, f.joined.CityID, f.building(t, code), key)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func (f *fixture) city(t *testing.T) models.City {
	t.Helper()
	out, err := f.s.City(testContext, f.world, f.player, f.joined.CityID)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func scalar(t *testing.T, db *sql.DB, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
func exec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func TestMySQLSchema(t *testing.T) {
	f := setup(t)
	db := f.s.DB
	var zone, mode string
	if err := db.QueryRow("SELECT @@session.time_zone,@@session.sql_mode").Scan(&zone, &mode); err != nil {
		t.Fatal(err)
	}
	if zone != "+00:00" || !strings.Contains(mode, "STRICT_TRANS_TABLES") {
		t.Fatal("unexpected connection session", zone, mode)
	}
	for typ, want := range map[string]int64{"FOREIGN KEY": 38, "CHECK": 25} {
		if got := scalar(t, db, "SELECT COUNT(*) FROM information_schema.table_constraints WHERE constraint_schema=DATABASE() AND constraint_type=?", typ); got != want {
			t.Fatalf("%s count %d", typ, got)
		}
	}
	if got := scalar(t, db, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name<>'schema_migration'"); got != 22 {
		t.Fatal(got)
	}
	if err := settings.Migrate(testContext, db, "../migrations/000001_init.up.sql"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../migrations/000001_init.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	changed := filepath.Join(t.TempDir(), "changed.sql")
	if err = os.WriteFile(changed, append(data, []byte("\n-- changed\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	if err = settings.Migrate(testContext, db, changed); err == nil {
		t.Fatal("migration checksum drift accepted")
	}
	for _, query := range []string{`UPDATE city_resource SET wood=warehouse_capacity+1`, `UPDATE world_event SET priority=99`, `INSERT INTO cfg_faction(ruleset_id,code,name) VALUES(9999,'bad','bad')`, `UPDATE game_world SET map_width=0`} {
		if strings.HasPrefix(query, "UPDATE world_event") {
			f.upgrade(t, "lumber", "constraint-order")
		}
		if _, err := db.Exec(query); err == nil {
			t.Fatalf("constraint accepted %s", query)
		}
	}
	if _, err := db.Exec(`INSERT INTO city(world_id,world_player_id,tile_id,name,is_capital) SELECT c.world_id,c.world_player_id,(SELECT MAX(id) FROM map_tile WHERE world_id=c.world_id),'second-capital',1 FROM city c LIMIT 1`); err == nil {
		t.Fatal("duplicate capital accepted")
	}
}

func TestMySQLWorldAndConcurrentJoin(t *testing.T) {
	f := setup(t)
	id, err := f.s.CreateDevWorld(testContext, "test-world", 42)
	if err != nil || id != f.world {
		t.Fatalf("bootstrap %d %v", id, err)
	}
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM map_tile WHERE world_id=?", f.world) != 16384 {
		t.Fatal("wrong map size")
	}
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM map_tile WHERE world_id=? AND (x>127 OR y>127)", f.world) != 0 {
		t.Fatal("map bounds")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, e := f.s.Join(testContext, f.world, f.player, f.faction, "test-lord")
			if e != nil || got != f.joined {
				t.Errorf("join %v %v", got, e)
			}
		}()
	}
	wg.Wait()
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM city") != 1 {
		t.Fatal("duplicate city")
	}
	player, err := f.s.CreateDevPlayer(testContext, "other-player")
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.s.Join(testContext, f.world, player, 99999, "invalid-lord")
	if !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM world_player") != 1 {
		t.Fatal("failed join left membership")
	}
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM resource_ledger WHERE reason=5") != 5 {
		t.Fatal("initial ledger missing")
	}
}

func TestMySQLEconomyLoopRestartAndSegments(t *testing.T) {
	f := setup(t)
	initial := f.clock.Load()
	first := f.upgrade(t, "lumber", "build-lumber")
	if first.StartAt.Unix() != initial || first.FinishAt.Unix() != initial+5 {
		t.Fatal(first)
	}
	f.clock.Add(65)
	before := f.city(t)
	if !before.PendingEvents || before.EstimatedAt.Unix() != initial+5 || before.Resources.Rate.Wood != 0 {
		t.Fatal("read passed pending event", before)
	}
	// New service, same authoritative database: no memory queue survives or is required.
	restarted := &GameService{DB: f.s.DB, Now: f.s.Now, MaxCatchup: 64}
	f.s = restarted
	second := f.upgrade(t, "lumber", "upgrade-lumber") // Drains first event before charging.
	if second.TargetLevel != 2 {
		t.Fatal(second)
	}
	f.clock.Store(initial + 100)
	if done, err := f.s.ProcessOne(testContext, f.world); !done || err != nil {
		t.Fatalf("worker %v %v", done, err)
	}
	city := f.city(t)
	// 200-10 + 60*.01 -20 + 10*.01 +25*.02 = 171.2 units.
	if city.Resources.Balance.Wood != 171200000 || city.Resources.Rate.Wood != 20000 {
		t.Fatalf("segmented balance %v", city.Resources)
	}
	stored := scalar(t, f.s.DB, "SELECT wood FROM city_resource WHERE city_id=?", f.joined.CityID)
	if stored != 170700000 {
		t.Fatalf("read wrote projected resources %d", stored)
	}
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM game_order WHERE status=1 AND completed_at=finish_at") != 2 {
		t.Fatal("logical completion time")
	}
	done, err := f.s.ProcessOne(testContext, f.world)
	if done || err != nil {
		t.Fatal("duplicate event", done, err)
	}
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM resource_ledger WHERE source_type=2") != 1 {
		t.Fatal("unexpected event ledger duplicates")
	}
}

func TestMySQLIdempotencyConcurrentAndQueue(t *testing.T) {
	f := setup(t)
	lumber := f.building(t, "lumber")
	var wg sync.WaitGroup
	ids := make(chan int64, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			o, e := f.s.Upgrade(testContext, f.world, f.player, f.joined.CityID, lumber, "same-id")
			if e != nil {
				t.Error(e)
				return
			}
			ids <- o.ID
		}()
	}
	wg.Wait()
	close(ids)
	var first int64
	for v := range ids {
		if first == 0 {
			first = v
		}
		if first != v {
			t.Fatal("different replay")
		}
	}
	if scalar(t, f.s.DB, "SELECT wood FROM city_resource") != 190*models.Unit || scalar(t, f.s.DB, "SELECT COUNT(*) FROM command_request") != 1 {
		t.Fatal("duplicate charge")
	}
	_, err := f.s.Upgrade(testContext, f.world, f.player, f.joined.CityID, f.building(t, "quarry"), "same-id")
	if !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	_, err = f.s.Upgrade(testContext, f.world, f.player, f.joined.CityID, lumber, "different-id")
	if !errors.Is(err, ErrPending) {
		t.Fatal(err)
	}
	queued := f.upgrade(t, "quarry", "quarry-order")
	if queued.StartAt.Unix() != f.clock.Load()+5 || queued.FinishAt.Unix() != f.clock.Load()+10 {
		t.Fatal("build queue not serial", queued)
	}
	payload, err := json.Marshal(queued)
	if err != nil || !strings.Contains(string(payload), `"id":"`) {
		t.Fatal("unsafe JSON integer", string(payload), err)
	}
}

func TestMySQLRollbackAndRetry(t *testing.T) {
	f := setup(t)
	db := f.s.DB
	// Fail after order/event/ledger writes, before balances and idempotent result commit.
	exec(t, db, `CREATE TRIGGER fail_resource BEFORE UPDATE ON city_resource FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='test transaction failure'`)
	_, err := f.s.Upgrade(testContext, f.world, f.player, f.joined.CityID, f.building(t, "lumber"), "retry-me")
	if err == nil {
		t.Fatal("injected failure missing")
	}
	for _, table := range []string{"game_order", "world_event", "command_request"} {
		if scalar(t, db, "SELECT COUNT(*) FROM "+table) != 0 {
			t.Fatal("partial commit", table)
		}
	}
	if scalar(t, db, "SELECT COUNT(*) FROM resource_ledger") != 5 || scalar(t, db, "SELECT wood FROM city_resource") != 200*models.Unit {
		t.Fatal("partial ledger/balance")
	}
	exec(t, db, "DROP TRIGGER fail_resource")
	f.upgrade(t, "lumber", "retry-me")
	// Fail late in event processing: effective level and resource changes must roll back.
	exec(t, db, `CREATE TRIGGER fail_event BEFORE UPDATE ON world_event FOR EACH ROW BEGIN IF NEW.status=1 THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='test completion failure'; END IF; END`)
	f.clock.Add(10)
	done, err := f.s.ProcessOne(testContext, f.world)
	if done || err == nil {
		t.Fatal("event injection missing")
	}
	if scalar(t, db, "SELECT level FROM city_building WHERE id=?", f.building(t, "lumber")) != 0 || scalar(t, db, "SELECT COUNT(*) FROM game_order WHERE status=1") != 0 {
		t.Fatal("partial event commit")
	}
	if scalar(t, db, "SELECT retry_count FROM world_event") != 1 {
		t.Fatal("retry not durable")
	}
	exec(t, db, "DROP TRIGGER fail_event")
	f.clock.Add(2)
	done, err = f.s.ProcessOne(testContext, f.world)
	if !done || err != nil {
		t.Fatal(done, err)
	}
	replay := f.upgrade(t, "lumber", "retry-me")
	if replay.TargetLevel != 1 {
		t.Fatal("commit replay mutated order", replay)
	}
}

func TestMySQLHeadFailureAndBackoff(t *testing.T) {
	f := setup(t)
	first := f.upgrade(t, "lumber", "bad-head")
	f.upgrade(t, "quarry", "later")
	exec(t, f.s.DB, "UPDATE city_building SET level=2 WHERE id=?", first.BuildingID)
	f.clock.Add(30)
	_, err := f.s.ProcessOne(testContext, f.world)
	if err == nil {
		t.Fatal("bad event executed")
	}
	if _, err = f.s.ProcessOne(testContext, f.world); !errors.Is(err, ErrBlocked) {
		t.Fatal("backoff skipped", err)
	}
	_, err = f.s.Upgrade(testContext, f.world, f.player, f.joined.CityID, f.building(t, "farm"), "after-failure")
	if !errors.Is(err, ErrBlocked) {
		t.Fatal("command passed head", err)
	}
	for i := 0; i < 2; i++ {
		f.clock.Add(2)
		f.s.ProcessOne(testContext, f.world)
	}
	if scalar(t, f.s.DB, "SELECT status FROM world_event ORDER BY due_at LIMIT 1") != 2 {
		t.Fatal("not terminal after retries")
	}
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM game_order WHERE status=1") != 0 {
		t.Fatal("later event ran")
	}
	f.clock.Add(2)
	if err = f.s.Tick(testContext); err == nil {
		t.Fatal("terminal head skipped by Tick")
	}
}

func TestMySQLIsolationPauseAndTime(t *testing.T) {
	f := setup(t)
	if _, err := f.s.City(testContext, f.world, f.player+999, f.joined.CityID); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	other, err := f.s.CreateDevWorld(testContext, "other-world", 43)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.Upgrade(testContext, other, f.player, f.joined.CityID, f.building(t, "lumber"), "cross-world"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	f.upgrade(t, "lumber", "before-pause")
	exec(t, f.s.DB, "UPDATE game_world SET status=2 WHERE id=?", f.world)
	f.clock.Add(10)
	if _, err = f.s.ProcessOne(testContext, f.world); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	exec(t, f.s.DB, "UPDATE game_world SET status=1 WHERE id=?", f.world)
	if _, err = f.s.ProcessOne(testContext, f.world); err != nil {
		t.Fatal(err)
	}
	f.clock.Add(-6)
	if _, err = f.s.Upgrade(testContext, f.world, f.player, f.joined.CityID, f.building(t, "quarry"), "backwards"); !errors.Is(err, ErrTime) {
		t.Fatal(err)
	}
	f.clock.Add(30)
	exec(t, f.s.DB, "UPDATE game_world SET end_at=? WHERE id=?", f.s.now(), f.world)
	if _, err = f.s.Upgrade(testContext, f.world, f.player, f.joined.CityID, f.building(t, "quarry"), "ended"); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestMySQLConcurrentWorkersAndCommand(t *testing.T) {
	f := setup(t)
	f.upgrade(t, "lumber", "first")
	f.clock.Add(5)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.s.ProcessOne(testContext, f.world); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, err := f.s.Upgrade(testContext, f.world, f.player, f.joined.CityID, f.building(t, "quarry"), "at-same-second"); err != nil {
			t.Error(err)
		}
	}()
	wg.Wait()
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM game_order WHERE status=1") != 1 || scalar(t, f.s.DB, "SELECT COUNT(*) FROM world_event WHERE status=1") != 1 {
		t.Fatal("duplicate worker completion")
	}
	if scalar(t, f.s.DB, "SELECT level FROM city_building WHERE id=?", f.building(t, "lumber")) != 1 {
		t.Fatal("event lost")
	}
}

func TestMySQLSaturationCapacityAndFunds(t *testing.T) {
	f := setup(t)
	f.upgrade(t, "lumber", "lumber-first")
	f.clock.Add(5)
	if _, err := f.s.ProcessOne(testContext, f.world); err != nil {
		t.Fatal(err)
	}
	f.clock.Add(1_000_000)
	if city := f.city(t); city.Resources.Balance.Wood != 1000*models.Unit {
		t.Fatal("preview not capped", city.Resources)
	}
	// A capacity increase at a later logical time cannot recover production discarded at the old cap.
	warehouse := f.upgrade(t, "warehouse", "warehouse-first")
	if got := scalar(t, f.s.DB, "SELECT wood FROM city_resource"); got != 990*models.Unit {
		t.Fatal("capped settlement", got)
	}
	if got := scalar(t, f.s.DB, "SELECT delta FROM resource_ledger WHERE reason=1 AND source_type=1 AND resource_type=1"); got != 810*models.Unit {
		t.Fatal("overflow included in ledger", got)
	}
	f.clock.Add(5)
	if _, err := f.s.ProcessOne(testContext, f.world); err != nil {
		t.Fatal(err)
	}
	f.clock.Add(10)
	if city := f.city(t); city.Resources.Warehouse != 1500*models.Unit || city.Resources.Balance.Wood != 990150000 {
		t.Fatal("capacity segmented wrong", warehouse, city.Resources)
	}
	exec(t, f.s.DB, "UPDATE city_resource SET wood=0,stone=0,iron=0,food=0,crystal=0,settled_at=?", f.s.now())
	_, err := f.s.Upgrade(testContext, f.world, f.player, f.joined.CityID, f.building(t, "quarry"), "no-funds")
	if !errors.Is(err, ErrFunds) {
		t.Fatal(err)
	}
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM command_request WHERE request_id='no-funds'") != 0 {
		t.Fatal("rejection left partial idempotency row")
	}
}

func TestMySQLEventPriorityTieAndBacklog(t *testing.T) {
	f := setup(t)
	// A future unsupported training event deliberately precedes the building event by id.
	exec(t, f.s.DB, `INSERT INTO world_event(world_id,event_type,subject_type,subject_id,due_at,priority) VALUES(?,2,1,99999,?,20)`, f.world, f.s.now().Add(5*time.Second))
	first := f.upgrade(t, "lumber", "priority-building")
	f.clock.Add(5)
	f.s.MaxCatchup = 0
	_, err := f.s.Upgrade(testContext, f.world, f.player, f.joined.CityID, f.building(t, "quarry"), "backlog")
	if !errors.Is(err, ErrBacklog) {
		t.Fatal(err)
	}
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM command_request") != 1 {
		t.Fatal("backlogged command committed")
	}
	f.s.MaxCatchup = 64
	done, err := f.s.ProcessOne(testContext, f.world)
	if !done || err != nil {
		t.Fatal(done, err)
	}
	if scalar(t, f.s.DB, "SELECT status FROM game_order WHERE id=?", first.ID) != 1 {
		t.Fatal("priority 10 not selected before priority 20")
	}
	if _, err = f.s.ProcessOne(testContext, f.world); err == nil {
		t.Fatal("unsupported training event silently completed")
	}
	// Failed queue head still blocks a later command even at the same second.
	if _, err = f.s.Upgrade(testContext, f.world, f.player, f.joined.CityID, f.building(t, "quarry"), "blocked"); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
}

func TestMySQLCrossWorldEventAndIDTie(t *testing.T) {
	f := setup(t)
	first := f.upgrade(t, "lumber", "id-first")
	second := f.upgrade(t, "quarry", "id-second")
	// Arrange two valid completions in one second and ensure the id tiebreaker is used.
	exec(t, f.s.DB, "UPDATE game_order SET start_at=?,finish_at=? WHERE id=?", first.StartAt, first.FinishAt, second.ID)
	exec(t, f.s.DB, "UPDATE world_event SET due_at=? WHERE subject_id=?", first.FinishAt, second.ID)
	f.clock.Add(5)
	if _, err := f.s.ProcessOne(testContext, f.world); err != nil {
		t.Fatal(err)
	}
	if scalar(t, f.s.DB, "SELECT status FROM game_order WHERE id=?", first.ID) != 1 || scalar(t, f.s.DB, "SELECT status FROM game_order WHERE id=?", second.ID) != 0 {
		t.Fatal("id tiebreak failed")
	}
	other, err := f.s.CreateDevWorld(testContext, "other-world", 42)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, f.s.DB, "UPDATE world_event SET world_id=? WHERE subject_id=?", other, second.ID)
	if _, err = f.s.ProcessOne(testContext, other); err == nil {
		t.Fatal("cross-world subject accepted")
	}
	if scalar(t, f.s.DB, "SELECT status FROM game_order WHERE id=?", second.ID) != 0 {
		t.Fatal("cross-world order changed")
	}
}
