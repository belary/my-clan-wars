package services

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/internal/health"
	"my-clan-wars/models"
	"my-clan-wars/settings"
)

func TestMySQLTrainingMigration(t *testing.T) {
	// Materialize the v11 schema around a real paid receipt and pending order.
	f := paidFixture(t)
	ctx, db, city := t.Context(), f.s.DB, f.joined.CityID
	paid, err := f.order(SiteCommand{2, "crop", 1}, "v11-build")
	if err != nil {
		t.Fatal(err)
	}
	target := FinishTarget{World: f.world, Player: f.player, City: city, Order: paid.ID}
	quote, err := f.s.FinishQuote(ctx, target)
	if err != nil || !quote.Available {
		t.Fatal(quote, err)
	}
	cmd := FinishCommand{Request: "v11-payment", Version: quote.Version, Price: quote.Price, Balance: quote.Balance}
	before, err := f.s.FinishNow(ctx, target, cmd)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := f.order(SiteCommand{1, "wood", 1}, "v11-pending")
	if err != nil {
		t.Fatal(err)
	}
	// Recreate the v11 table shapes, only within this disposable fixture.
	for _, q := range []string{
		"DELETE FROM cfg_troop",
		"UPDATE cfg_building_level SET effects=JSON_REMOVE(effects,'$.train_permille')",
		"ALTER TABLE cfg_troop DROP CHECK ck_troop_upkeep, DROP COLUMN upkeep_crop_per_hour",
		"ALTER TABLE cfg_troop MODIFY cost JSON NOT NULL COMMENT '单个单位的五类资源成本，微单位整数'",
		"ALTER TABLE game_world DROP CHECK ck_world_training, DROP COLUMN training_enabled",
		"ALTER TABLE game_order DROP CHECK ck_order_training, DROP COLUMN training_snapshot",
		"ALTER TABLE city_mist_stock DROP CHECK ck_city_training, DROP CHECK ck_city_garrison, DROP COLUMN active_training, DROP COLUMN garrison",
		"DELETE FROM schema_migration WHERE version=12",
	} {
		exec(t, db, q)
	}
	if health.Database(db)(ctx) == nil {
		t.Fatal("v11 was marked ready")
	}
	exec(t, db, "INSERT INTO city_troop(city_id,troop_type_id,quantity) VALUES(?,9000,1)", city)
	if err = settings.MigrateMist(ctx, db, "../migrations"); err == nil || !strings.Contains(err.Error(), "empty military state") {
		t.Fatalf("unexpected preflight result: %v", err)
	}
	exec(t, db, "DELETE FROM city_troop WHERE city_id=?", city)
	migration, err := os.ReadFile("../migrations/000012_mist_training.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, strings.SplitN(string(migration), ";", 2)[0]) // DDL committed, version row absent.
	exec(t, db, "ALTER TABLE game_world ADD training_enabled INT")
	if err = settings.MigrateMist(ctx, db, "../migrations"); err == nil || !strings.Contains(err.Error(), "incomplete training schema") {
		t.Fatalf("incompatible partial schema admitted: %v", err)
	}
	exec(t, db, "ALTER TABLE game_world DROP COLUMN training_enabled")
	for range 2 {
		if err = settings.MigrateMist(ctx, db, "../migrations"); err != nil {
			t.Fatal(err)
		}
	}
	if err = health.Database(db)(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := f.s.FinishResult(ctx, target, cmd.Request)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("gold receipt changed", before, after, err)
	}
	if n := scalar(t, db, `SELECT COUNT(*) FROM game_order o JOIN world_event e ON e.subject_id=o.id AND e.event_type=1
 WHERE o.id=? AND o.status=0 AND e.due_at=o.finish_at AND o.training_snapshot IS NULL`, pending.ID); n != 1 {
		t.Fatal("construction changed")
	}
	if _, err = f.s.CreateMistWorld(ctx, "migration-existing", 42, nil); err != nil {
		t.Fatal(err)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM cfg_troop") != 0 ||
		scalar(t, db, "SELECT COUNT(*) FROM information_schema.referential_constraints WHERE constraint_schema=DATABASE()") != 0 ||
		scalar(t, db, "SELECT COUNT(*) FROM game_world WHERE training_enabled<>0") != 0 {
		t.Fatal("migration changed published rules or introduced foreign keys")
	}
	checkStoredCity(t, f, scalar(t, db, "SELECT read_rev FROM city_mist_stock WHERE city_id=?", city))
}

func TestMySQLTrainingPublicationAndRelations(t *testing.T) {
	f := mistFixture(t)
	db, ctx, city := f.s.DB, t.Context(), f.joined.CityID
	if scalar(t, db, `SELECT COUNT(*) FROM cfg_troop t JOIN cfg_faction f ON f.id=t.faction_id AND f.ruleset_id=t.ruleset_id
 JOIN cfg_building b ON b.id=t.training_building_type_id AND b.ruleset_id=t.ruleset_id
 WHERE b.code='barracks' AND t.upkeep_crop_per_hour=1000000 AND t.train_seconds=300
 AND ((t.code='obs_shield' AND f.code='obsidian') OR (t.code='for_spear' AND f.code='forest'))`) != 2 ||
		scalar(t, db, `SELECT COUNT(*) FROM cfg_building_level l WHERE JSON_EXTRACT(l.effects,'$.train_permille')>0`) != 60 {
		t.Fatal("invalid published training configuration")
	}
	if scalar(t, db, "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND column_name IN ('training_enabled','training_snapshot','active_training','garrison','upkeep_crop_per_hour') AND column_comment<>''") != 5 {
		t.Fatal("missing training field comments")
	}
	verifyBroken := func() {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		stock, err := models.LoadMist(ctx, tx, city)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = citystate.Derive(ctx, tx, city, stock); err == nil {
			t.Fatal("invalid military relation admitted")
		}
	}
	exec(t, db, "INSERT INTO city_troop(city_id,troop_type_id,quantity) VALUES(?,9000,1)", city)
	verifyBroken()
	exec(t, db, "DELETE FROM city_troop WHERE city_id=?", city)
	exec(t, db, `INSERT INTO game_order(world_id,city_id,queue_type,order_type,troop_type_id,quantity,cost_snapshot,training_snapshot,start_at,finish_at)
 SELECT w.id,?,2,3,t.id,1,JSON_OBJECT(),JSON_OBJECT(),?,TIMESTAMPADD(SECOND,300,?)
 FROM game_world w JOIN cfg_troop t ON t.ruleset_id=w.ruleset_id AND t.faction_id=? AND t.unit_class=1 WHERE w.id=?`, city, f.s.now(), f.s.now(), f.faction, f.world)
	verifyBroken() // A pending training order needs its matching durable event.
}
