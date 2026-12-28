package baseline

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"my-clan-wars/internal/testdb"
	"my-clan-wars/services"
)

func TestWorldFeaturesRollback(t *testing.T) {
	if os.Getenv("SLG_W09") != "1" || os.Getenv("SLG_TEST_BROWSER") != "1" {
		t.Skip("set SLG_W09=1 and SLG_TEST_BROWSER=1 with independent MySQL and Chrome")
	}
	cfg, err := mysql.ParseDSN(os.Getenv("SLG_TEST_DSN"))
	must(t, err)
	if strings.HasSuffix(cfg.Addr, ":3308") {
		t.Fatal("W09 requires an independent MySQL instance")
	}
	original := os.Getenv("SLG_W09_ORIGINAL_BIN")
	originalRoot := os.Getenv("SLG_W09_ORIGINAL_ROOT")
	for _, path := range []string{original, filepath.Join(originalRoot, "web", "play", "island.html")} {
		if !filepath.IsAbs(path) {
			t.Fatal("set absolute paths for the original c5fd184 binary and source snapshot")
		}
	}
	out, err := exec.CommandContext(t.Context(), original, "-version").CombinedOutput()
	must(t, err)
	if !strings.Contains(string(out), "my-clan-wars c5fd184 ") {
		t.Fatalf("unexpected original version: %s", out)
	}
	root, err := filepath.Abs("../..")
	must(t, err)
	current := filepath.Join(t.TempDir(), "integrated.exe")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", current, ".")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build integrated API: %v\n%s", err, out)
	}

	d := trainingDatasetAt(t, 2, time.Now().UTC().Truncate(time.Second).Add(-24*time.Hour))
	db, ctx := d.game.DB, t.Context()
	source, target := d.cities[0], d.cities[1]
	// Stage real commands before the rehearsal. The fixed test clock puts
	// these deadlines in the past so the original worker can handle them
	// using its normal real clock after the API rollback.
	var opening time.Time
	must(t, db.QueryRowContext(ctx, "SELECT MAX(settled_at) FROM city_mist_stock WHERE world_id=?", d.world).Scan(&opening))
	opening = opening.Add(time.Second)
	d.game.Now = func() time.Time { return opening }
	_, err = db.ExecContext(ctx, `UPDATE city_mist_stock SET wood=warehouse_capacity, clay=warehouse_capacity,
 iron=warehouse_capacity, crop=granary_capacity WHERE city_id=?`, source.city)
	must(t, err)
	train := services.TrainingTarget{World: d.world, Player: source.player, City: source.city}
	quote, err := d.game.TrainingPreview(ctx, train, "obs_shield", 6)
	must(t, err)
	batch, err := d.game.Train(ctx, train, services.TrainingCommand{
		Request: "w09-opening-garrison", Code: "obs_shield", Quantity: 6, Version: quote.Version,
	})
	must(t, err)
	d.game.Now = func() time.Time { return batch.Order.Finish }
	must(t, d.game.Tick(ctx))

	var tile int64
	var x, y int
	must(t, db.QueryRowContext(ctx, `SELECT t.id,t.x,t.y FROM map_tile t JOIN city c ON c.id=?
 JOIN map_tile a ON a.id=c.tile_id WHERE t.world_id=c.world_id AND t.can_found_city=1
 AND POW(CAST(t.x AS SIGNED)-a.x*1.0,2)+POW(CAST(t.y AS SIGNED)-a.y*1.0,2)=25
 AND NOT EXISTS(SELECT 1 FROM city other WHERE other.tile_id=t.id)
 ORDER BY t.id LIMIT 1`, source.city).Scan(&tile, &x, &y))
	_, err = db.ExecContext(ctx, "UPDATE city SET tile_id=? WHERE id=?", tile, target.city)
	must(t, err)
	_, err = db.ExecContext(ctx, "UPDATE game_world SET march_enabled=1 WHERE id=?", d.world)
	must(t, err)
	march := services.MarchTarget(train)
	selection := services.MarchSelection{X: x, Y: y, Code: "obs_shield", Quantity: 4}
	plan, err := d.game.MarchPreview(ctx, march, selection)
	must(t, err)
	const requestID = "00000000-0000-4000-8000-000000000009"
	receipt, err := d.game.March(ctx, march, services.MarchCommand{MarchSelection: selection, Target: target.city, Request: requestID, Version: plan.Version})
	must(t, err)
	order, err := d.build(ctx, 0)
	must(t, err)
	if !receipt.Preview.ExpectedReturn.Before(time.Now()) || !order.FinishAt.Before(time.Now()) {
		t.Fatal("the original worker must be able to fulfil both staged commands immediately")
	}

	evidence := os.Getenv("SLG_W09_EVIDENCE")
	if evidence == "" {
		evidence = t.TempDir()
	}
	evidence, err = filepath.Abs(evidence)
	must(t, err)
	must(t, os.MkdirAll(evidence, 0700))
	input, err := json.Marshal(map[string]any{
		"addr": freeAddress(t), "root": root, "originalRoot": originalRoot, "current": current, "original": original,
		"work": t.TempDir(), "evidence": evidence, "world": fmt.Sprint(d.world), "city": fmt.Sprint(source.city),
		"player": fmt.Sprint(source.player), "member": fmt.Sprint(source.member), "token": rand.Text(),
		"x": x, "y": y, "historyName": "baseline-0001", "buildReceipt": order, "marchReceipt": receipt,
		"buildPending": map[string]any{"slot": 2, "code": "crop", "target_level": 1, "request_id": source.request},
		"marchPending": map[string]any{"x": x, "y": y, "troop_code": "obs_shield", "quantity": "4",
			"target_city_id": fmt.Sprint(target.city), "request_id": requestID, "quote_version": plan.Version},
	})
	must(t, err)
	browser := func(phase string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, "node", "scripts/check-world-features-rollback.js", phase)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "SLG_DSN="+d.dsn, "GIN_MODE=release")
		cmd.Stdin = strings.NewReader(string(input))
		out, err := cmd.CombinedOutput()
		t.Log(string(out))
		must(t, err)
	}
	tables := []string{"schema_migration", "resource_ledger", "city_building", "city_troop", "march_troop", "battle_report", "player", "cfg_ruleset"}
	before := testdb.WorldFeatureState(t, db, tables...)
	browser("switches")
	if after := testdb.WorldFeatureState(t, db, tables...); before != after {
		t.Fatal("switching binaries and replaying receipts changed the save")
	}
	browser("fulfil")
	var built, reported, activeMarch, staged, newBuilds, version, migrations int
	must(t, db.QueryRowContext(ctx, `SELECT
 (SELECT COUNT(*) FROM game_order WHERE id=? AND status=1 AND completed_at=finish_at),
 (SELECT COUNT(*) FROM battle_report WHERE march_id=?),
 (SELECT COUNT(*) FROM army_march WHERE id=? AND active_source_city_id IS NOT NULL),
 (SELECT COUNT(*) FROM command_request WHERE world_id=? AND request_id IN (?,?)),
 (SELECT COUNT(*) FROM game_order WHERE city_id=? AND queue_type=1 AND status=0),
 (SELECT MAX(version) FROM schema_migration),(SELECT COUNT(*) FROM schema_migration)`,
		order.ID, receipt.MarchID, receipt.MarchID, d.world, source.request, requestID, source.city).
		Scan(&built, &reported, &activeMarch, &staged, &newBuilds, &version, &migrations))
	if built != 1 || reported != 1 || activeMarch != 0 || staged != 2 || newBuilds != 1 || version != 16 || migrations != 16 {
		t.Fatalf("unexpected final save: completed=%d reports=%d active marches=%d staged receipts=%d fresh orders=%d schema=%d migrations=%d",
			built, reported, activeMarch, staged, newBuilds, version, migrations)
	}
	t.Log("same v16 save preserved across the switch matrix; original worker settled one build and one march; one new order survived re-enable")
}
