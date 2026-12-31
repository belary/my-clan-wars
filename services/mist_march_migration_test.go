package services

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"my-clan-wars/settings"
)

// Only used on the disposable fixture. Remove exactly the latest ALTERs
// to exercise the real v12 upgrade path around unchanged gameplay rows.
func restoreMistV12(t *testing.T, f *fixture) {
	t.Helper()
	restoreMistV18(t, f)
	for _, q := range []string{
		"ALTER TABLE city_mist_stock DROP CHECK ck_city_march, DROP COLUMN active_march",
		"ALTER TABLE world_event DROP CHECK ck_event_peer, DROP INDEX idx_peer_city_head, DROP COLUMN peer_city_id",
		"ALTER TABLE army_march DROP CHECK ck_march_terms, DROP INDEX uk_march_request, DROP INDEX uk_march_active_city, DROP INDEX idx_march_target_city, DROP COLUMN command_request_id, DROP COLUMN terms_snapshot, DROP COLUMN return_result, DROP COLUMN loot_clay, DROP COLUMN loot_crop, DROP COLUMN active_source_city_id",
		"ALTER TABLE game_world DROP CHECK ck_world_march, DROP COLUMN march_enabled",
		"UPDATE cfg_ruleset SET combat_formula_version='not-implemented'",
		"UPDATE cfg_building_level SET effects=JSON_REMOVE(effects,'$.wall_defense_permille','$.wall_flat_defense','$.hide_per_resource_micro')",
		"DELETE FROM schema_migration WHERE version=13",
	} {
		exec(t, f.s.DB, q)
	}
}

func TestMySQLMarchMigration(t *testing.T) {
	f := paidFixture(t)
	ctx, db, city := t.Context(), f.s.DB, f.joined.CityID
	order, err := f.order(SiteCommand{2, "crop", 1}, "v12-march-build")
	if err != nil {
		t.Fatal(err)
	}
	target := FinishTarget{World: f.world, Player: f.player, City: city, Order: order.ID}
	q, err := f.s.FinishQuote(ctx, target)
	if err != nil || !q.Available {
		t.Fatal(q, err)
	}
	payment, err := f.s.FinishNow(ctx, target, FinishCommand{Request: "v12-march-gold", Version: q.Version, Price: q.Price, Balance: q.Balance})
	if err != nil {
		t.Fatal(err)
	}
	trainee := addMarchCity(t, f, "v12-trainee")
	exec(t, db, "UPDATE game_world SET training_enabled=1 WHERE id=?", f.world)
	barracks := trainingBarracks(t, f, trainee)
	f.clock.Store(barracks.FinishAt.Unix())
	if err := f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	_, training := orderTroops(t, f, trainee, "obs_shield", "v12-active-training", 2)
	if _, err = f.order(SiteCommand{1, "wood", 1}, "v12-march-pending"); err != nil {
		t.Fatal(err)
	}
	before := f.city(t)
	restoreMistV12(t, f)
	exec(t, db, "INSERT INTO march_troop(march_id,troop_type_id,initial_quantity,quantity) VALUES(9000,9000,1,1)")
	if err = settings.MigrateMist(ctx, db, "../migrations"); err == nil || !strings.Contains(err.Error(), "empty march") {
		t.Fatal("orphan march allowed", err)
	}
	exec(t, db, "DELETE FROM march_troop WHERE march_id=9000")
	raw, err := os.ReadFile("../migrations/000013_mist_march.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	steps := strings.Split(string(raw), ";")
	for _, step := range steps[:3] {
		exec(t, db, step)
	}
	exec(t, db, "ALTER TABLE city_mist_stock ADD active_march INT")
	if err = settings.MigrateMist(ctx, db, "../migrations"); err == nil || !strings.Contains(err.Error(), "incompatible march schema on city_mist_stock") {
		t.Fatal("incorrect intermediate DDL permitted", err)
	}
	exec(t, db, "ALTER TABLE city_mist_stock DROP COLUMN active_march")
	for i := range 3 {
		if i == 1 {
			// v19 replaces the unique key checked during interrupted v13 recovery.
			restoreMistV18(t, f)
			exec(t, db, `ALTER TABLE world_event DROP CHECK ck_event_peer,
 ADD CONSTRAINT ck_event_peer CHECK ((event_type=3 AND city_id>0 AND peer_city_id>0 AND city_id<>peer_city_id) OR (event_type<>3 AND peer_city_id=0))`)
			exec(t, db, "DELETE FROM schema_migration WHERE version=13") // All ALTERs applied before the version was recorded.
		}
		if err = settings.MigrateMist(ctx, db, "../migrations"); err != nil {
			t.Fatal(err)
		}
	}
	after, err := f.s.FinishResult(ctx, target, "v12-march-gold")
	if err != nil || !reflect.DeepEqual(payment, after) || !reflect.DeepEqual(before, f.city(t)) {
		t.Fatal("upgrade changed saved city or paid receipt", err)
	}
	replayed, err := f.s.TrainingResult(ctx, trainee, "v12-active-training")
	if err != nil || training != replayed ||
		scalar(t, db, "SELECT COUNT(*) FROM city_mist_stock WHERE city_id=? AND active_training IS NOT NULL AND active_march IS NULL", trainee.City) != 1 {
		t.Fatal("upgrade changed active training", training, replayed, err)
	}
	if _, err = f.s.CreateMistWorld(ctx, "v12-march-created-later", 42, nil); err != nil {
		t.Fatal(err)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM game_world WHERE march_enabled<>0") != 0 ||
		scalar(t, db, "SELECT COUNT(*) FROM cfg_ruleset WHERE combat_formula_version=?", mistBattleVersion) != 0 {
		t.Fatal("existing published rules or switches changed")
	}
}

func TestMySQLMarchPublication(t *testing.T) {
	f := mistFixture(t)
	db := f.s.DB
	if scalar(t, db, "SELECT COUNT(*) FROM schema_migration") != settings.SchemaVersion ||
		scalar(t, db, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name<>'schema_migration'") != 34 ||
		scalar(t, db, "SELECT COUNT(*) FROM information_schema.referential_constraints WHERE constraint_schema=DATABASE()") != 0 ||
		scalar(t, db, "SELECT COUNT(*) FROM game_world WHERE march_enabled<>0") != 0 ||
		scalar(t, db, "SELECT COUNT(*) FROM cfg_ruleset WHERE combat_formula_version=?", mistBattleVersion) != 1 ||
		scalar(t, db, `SELECT COUNT(*) FROM cfg_building_level l JOIN cfg_building b ON b.id=l.building_type_id
 WHERE b.code='wall' AND l.effects->>'$.wall_flat_defense'=l.level*10 AND l.effects->>'$.wall_defense_permille'>0`) != 20 ||
		scalar(t, db, `SELECT COUNT(*) FROM cfg_building_level l JOIN cfg_building b ON b.id=l.building_type_id
 WHERE b.code='hide' AND l.effects->>'$.hide_per_resource_micro'>0`) != 10 {
		t.Fatal("bad schema or rules publication",
			scalar(t, db, "SELECT COUNT(*) FROM schema_migration"),
			scalar(t, db, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name<>'schema_migration'"),
			scalar(t, db, "SELECT COUNT(*) FROM cfg_ruleset WHERE combat_formula_version=?", mistBattleVersion),
			scalar(t, db, "SELECT COUNT(*) FROM cfg_building_level WHERE effects->>'$.wall_flat_defense'>0"),
			scalar(t, db, "SELECT COUNT(*) FROM cfg_building_level WHERE effects->>'$.hide_per_resource_micro'>0"))
	}
	if _, err := db.Exec("UPDATE game_world SET march_enabled=2 WHERE id=?", f.world); err == nil {
		t.Fatal("accepted invalid switch")
	}
	if _, err := db.Exec(`INSERT INTO world_event(world_id,city_id,peer_city_id,event_type,subject_type,subject_id,due_at,priority)
 VALUES(?,?,?,3,2,9000,UTC_TIMESTAMP(),40)`, f.world, f.joined.CityID, f.joined.CityID); err == nil {
		t.Fatal("accepted self-paired event")
	}
	if scalar(t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND column_comment<>''
 AND column_name IN ('march_enabled','command_request_id','terms_snapshot','return_result','loot_clay','loot_crop','active_source_city_id','peer_city_id','active_march')`) < 9 {
		t.Fatal("missing marching column comments")
	}
}

// Recreate v18 only on the disposable test database. Keep all command,
// inventory, event and active march rows in place.
func restoreMistV18(t *testing.T, f *fixture) {
	t.Helper()
	restoreMistV23(t, f)
	for _, q := range []string{
		`ALTER TABLE army_march DROP INDEX uk_march_active_slot,DROP INDEX uk_outbound_attack,
 DROP CHECK ck_march_slot,DROP CHECK ck_march_target_type,
 DROP COLUMN march_slot,DROP COLUMN is_scout,DROP COLUMN outbound_attack_tile,
 ADD UNIQUE KEY uk_march_active_city (world_id,active_source_city_id),
 ADD CONSTRAINT ck_march_target_type CHECK ((march_type IN (4,5) AND target_city_id IS NULL) OR (march_type IN (1,2,3) AND target_city_id IS NOT NULL))`,
		`ALTER TABLE battle_report DROP CHECK ck_report_defender,
 ADD CONSTRAINT ck_report_defender CHECK ((report_type=4 AND defender_id IS NULL AND defender_city_id IS NULL) OR (report_type<>4 AND defender_id IS NOT NULL AND defender_city_id IS NOT NULL))`,
		"ALTER TABLE game_world DROP CHECK ck_march_limits,DROP COLUMN scout_limit,DROP COLUMN attack_limit",
		"DELETE FROM schema_migration WHERE version=19",
	} {
		exec(t, f.s.DB, q)
	}
}

func TestMySQLScoutMigration(t *testing.T) {
	f, base := trainingFixture(t)
	home := MarchTarget(base)
	s, ctx := f.s, t.Context()
	exec(t, s.DB, "UPDATE game_world SET march_enabled=1 WHERE id=?", home.World)
	seedMarchAttacker(t, f, home.City, 6)
	var target MarchSelection
	for _, camp := range scoutCamps(t, f, home) {
		if camp.CampCode == "goblin" {
			target = camp
			break
		}
	}
	target.Scout = false
	cmd := scoutOrder(t, f, home, 0, target, "before-upgrade")
	old, err := s.March(ctx, home, cmd)
	hcPrivateOK(t, err)
	restoreMistV18(t, f)
	exec(t, s.DB, "UPDATE command_request SET result=JSON_REMOVE(result,'$.terms.used','$.terms.limit','$.terms.mode') WHERE id=(SELECT command_request_id FROM army_march WHERE id=?)", old.MarchID)
	for range 2 {
		hcPrivateOK(t, settings.MigrateMist(ctx, s.DB, "../migrations"))
	}
	cmd.Mode = modeAttack // An explicit attack replays the original pre-mode command.
	if got, err := s.March(ctx, home, cmd); err != nil || got.MarchID != old.MarchID {
		t.Fatal(got, err)
	}
	if n := scalar(t, s.DB, "SELECT COUNT(*) FROM game_world WHERE id=? AND scout_limit=3 AND attack_limit=5", home.World); n != 1 {
		t.Fatal("world limits")
	}
	scoutAdvance(t, f, old.Preview.ExpectedReturn)
	if c := f.city(t); c.ActiveMarch != nil || c.Garrison[0].Quantity != 6 {
		t.Fatal(c.ActiveMarch, c.Garrison)
	}
}
