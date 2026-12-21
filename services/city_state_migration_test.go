package services

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/internal/health"
	"my-clan-wars/internal/testdb"
	"my-clan-wars/models"
	"my-clan-wars/settings"
)

// Create a real pre-v9 shape without running the new writer on a legacy schema.
func seedHistoricMist(t *testing.T, g *GameService, w, p int64) int64 {
	t.Helper()
	db, ctx := g.DB, t.Context()
	rule := scalar(t, db, "SELECT ruleset_id FROM game_world WHERE id=?", w)
	faction := scalar(t, db, "SELECT MIN(id) FROM cfg_faction WHERE ruleset_id=?", rule)
	exec(t, db, `INSERT INTO world_player(world_id,ruleset_id,player_id,faction_id,lord_name) VALUES(?,?,?,?,'original')`, w, rule, p, faction)
	exec(t, db, `INSERT INTO city(world_id,world_player_id,tile_id,name,is_capital)
 SELECT wp.world_id,wp.id,t.id,wp.lord_name,1 FROM world_player wp JOIN map_tile t ON t.world_id=wp.world_id
 WHERE wp.world_id=? AND wp.player_id=? AND t.x=61 AND t.y=63`, w, p)
	city := scalar(t, db, "SELECT id FROM city WHERE world_id=?", w)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = initMistBuildings(ctx, tx, rule, city); err != nil {
		t.Fatal(err)
	}
	at := g.now()
	stock := models.Goods{Wood: 680000000, Clay: 660000000, Iron: 680000000, Crop: 730000000}
	if err = models.MistLedger(ctx, tx, w, city, 3, city, 1, 5, models.Goods{}, stock, at); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	exec(t, db, `INSERT INTO city_mist_stock(city_id,wood,clay,iron,crop,crop_carry,settled_at) VALUES(?,680000000,660000000,680000000,730000000,1200,?)`, city, at)
	exec(t, db, `INSERT INTO game_order(world_id,city_id,queue_type,order_type,building_id,expected_level,target_level,cost_snapshot,start_at,finish_at)
 SELECT ?,city_id,1,1,id,0,1,JSON_OBJECT(),?,TIMESTAMPADD(SECOND,150,?) FROM city_building WHERE city_id=? AND slot_no=2`, w, at, at, city)
	exec(t, db, `INSERT INTO world_event(world_id,city_id,event_type,subject_type,subject_id,due_at,priority)
 SELECT world_id,city_id,1,1,id,finish_at,10 FROM game_order WHERE city_id=?`, city)
	return city
}

func TestCityStateEmpty(t *testing.T) {
	db, err := testdb.Open(t).DB()
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = settings.MigrateMist(t.Context(), db, "../migrations"); err != nil {
			t.Fatal(err)
		}
	}
	if health.Database(db)(t.Context()) != nil || scalar(t, db, "SELECT COUNT(*) FROM city_mist_stock") != 0 {
		t.Fatal("empty migration failed")
	}
}

func TestCityStateMigration(t *testing.T) {
	f := setupBaseline(t)
	g, ctx := f.s, t.Context()
	db := g.DB
	dir := t.TempDir()
	files, err := filepath.Glob("../migrations/00000[1-8]_*.up.sql")
	if err != nil || len(files) != 8 {
		t.Fatal(files, err)
	}
	for _, name := range files {
		data, e := os.ReadFile(name)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, filepath.Base(name)), data, 0600); e != nil {
			t.Fatal(e)
		}
	}
	if err = settings.MigrateMist(ctx, db, dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	w, err := g.CreateMistWorld(ctx, "migration", 42, os.DirFS("../docs/design"))
	if err != nil {
		t.Fatal(err)
	}
	city := seedHistoricMist(t, g, w, f.player)
	if health.Database(db)(ctx) == nil {
		t.Fatal("v8 admitted")
	}
	before := scalar(t, db, "SELECT UNIX_TIMESTAMP(settled_at) FROM city_mist_stock")
	order := scalar(t, db, "SELECT id FROM game_order WHERE city_id=?", city)
	exec(t, db, `INSERT INTO game_order(world_id,city_id,queue_type,order_type,building_id,expected_level,target_level,cost_snapshot,start_at,finish_at)
 SELECT world_id,city_id,queue_type,order_type,building_id,expected_level,target_level,cost_snapshot,start_at,finish_at FROM game_order WHERE id=?`, order)
	fail := func() {
		t.Helper()
		if e := settings.MigrateMist(ctx, db, "../migrations"); e == nil || scalar(t, db, "SELECT MAX(version) FROM schema_migration") != 9 || health.Database(db)(ctx) == nil {
			t.Fatal("broken backfill admitted", e)
		}
	}
	fail()
	exec(t, db, "DELETE FROM game_order WHERE city_id=? AND id<>?", city, order)
	exec(t, db, "UPDATE city SET world_player_id=0 WHERE id=?", city)
	fail()
	exec(t, db, "UPDATE city SET world_player_id=(SELECT id FROM world_player WHERE world_id=?) WHERE id=?", w, city)
	exec(t, db, "UPDATE city_building SET slot_no=45,instance_no=45 WHERE city_id=? AND slot_no=2", city)
	fail()
	exec(t, db, "UPDATE city_building SET slot_no=2,instance_no=2 WHERE city_id=? AND slot_no=45", city)
	exec(t, db, "UPDATE cfg_ruleset SET status=0 WHERE id=(SELECT ruleset_id FROM game_world WHERE id=?)", w)
	fail()
	exec(t, db, "UPDATE cfg_ruleset SET status=1 WHERE id=(SELECT ruleset_id FROM game_world WHERE id=?)", w)
	// Simulate a stop after backfill but before enforcing the final constraints.
	conn, e := db.Conn(ctx)
	if e != nil {
		t.Fatal(e)
	}
	e = citystate.Backfill(ctx, conn)
	conn.Close()
	if e != nil {
		t.Fatal(e)
	}
	exec(t, db, "UPDATE city_mist_stock SET population=999")
	fail()
	exec(t, db, "UPDATE city_mist_stock SET population=4")
	for range 2 {
		if err = settings.MigrateMist(ctx, db, "../migrations"); err != nil {
			t.Fatal(err)
		}
	}
	if err = health.Database(db)(ctx); err != nil {
		t.Fatal(err)
	}
	if scalar(t, db, `SELECT COUNT(*) FROM city_mist_stock s JOIN game_order o ON o.city_id=s.city_id JOIN world_event e ON e.subject_id=o.id AND e.world_id=s.world_id
 WHERE s.read_rev=1 AND s.world_id=? AND JSON_LENGTH(s.buildings)=21 AND s.active_order->>'$.id'=CAST(o.id AS CHAR)
 AND s.next_event_at=e.due_at AND o.id=? AND o.status=0 AND e.status=0 AND s.crop_rate=14000000 AND s.population=4
 AND s.wood=680000000 AND s.clay=660000000 AND s.iron=680000000 AND s.crop=730000000 AND s.crop_carry=1200 AND UNIX_TIMESTAMP(s.settled_at)=?`, w, order, before) != 1 ||
		scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE city_id=?", city) != 4 || scalar(t, db, "SELECT COUNT(*) FROM command_request WHERE world_id=?", w) != 0 {
		t.Fatal("migration changed business data")
	}
}
