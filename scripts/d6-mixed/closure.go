package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"my-clan-wars/internal/entry"
	"my-clan-wars/models"
	"my-clan-wars/services"
	"my-clan-wars/settings"
)

type closurePlan struct{ OriginalManifest, FaultManifest, FirstOrder string }

func closureRead(path string, target any) error {
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	return json.Unmarshal(bytes.TrimPrefix(b, []byte{239, 187, 191}), target)
}

func closureOwned(root, path string) (string, error) {
	abs, e := filepath.Abs(path)
	if e != nil || !strings.HasPrefix(abs, root+string(os.PathSeparator)) {
		return "", fmt.Errorf("closure input outside owned directory")
	}
	return abs, nil
}

func executeClosure(config, planPath string) (ret error) {
	r, e := open(config)
	if e != nil {
		return e
	}
	defer r.db.Close()
	defer r.client.CloseIdleConnections()
	defer r.control.CloseIdleConnections()
	work := filepath.Dir(r.c.Prefix)
	planPath, e = closureOwned(work, planPath)
	if e != nil {
		return e
	}
	var plan closurePlan
	if e = closureRead(planPath, &plan); e != nil {
		return e
	}
	for _, path := range []string{plan.OriginalManifest, plan.FaultManifest} {
		if _, e = closureOwned(r.c.Prefix, path); e != nil || filepath.Base(path) != "manifest.json" {
			return fmt.Errorf("closure requires owned manifests")
		}
	}
	if _, e = closureOwned(work, plan.FirstOrder); e != nil {
		return e
	}
	run := fmt.Sprintf("d65-%d", time.Now().UnixNano())
	out := filepath.Join(filepath.Dir(planPath), run)
	if e = os.Mkdir(out, 0700); e != nil {
		return e
	}
	r.m.Run = run
	result := map[string]any{"run": run, "started": time.Now().UTC(), "state": "running", "scope": "existing owned D6 database; read-only, no cleanup"}
	checks := map[string]any{}
	result["checks"] = checks
	defer func() {
		result["finished"] = time.Now().UTC()
		result["state"] = "passed_with_limits"
		if ret != nil {
			result["state"], result["error"] = "failed", ret.Error()
		}
		_ = save(filepath.Join(out, "result.json"), result)
		fmt.Println("Closure evidence", out)
	}()
	var original, fault manifest
	if e = closureRead(plan.OriginalManifest, &original); e != nil {
		return e
	}
	if e = closureRead(plan.FaultManifest, &fault); e != nil {
		return e
	}
	faultConfig, e := entry.Load(filepath.Join(work, "fault-entry.json"))
	if e != nil {
		return e
	}
	var faultFixture fixture
	if e = closureRead(faultConfig.Fixture, &faultFixture); e != nil {
		return e
	}
	if original.World != r.f.World || original.Legacy != r.f.Legacy || original.InitialCounts != [3]int64{1, 1, 1} || len(original.Commands) != 22 || fault.World != faultFixture.World || fault.Legacy != original.Legacy || fault.InitialCounts != [3]int64{} || len(faultFixture.Players) != 32 || fault.Signature != original.Signature {
		return fmt.Errorf("closure manifest or fixture ownership mismatch")
	}
	fixtures := []fixture{r.f, faultFixture}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	tx, e := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = closureMigrations(ctx, tx); e != nil {
		return e
	}
	checks["migration_checksums"] = settings.SchemaVersion
	beforeDigests, e := closureDigests(ctx, tx)
	if e != nil {
		return e
	}
	beforeWatermarks, e := closureWatermarks(ctx, tx)
	if e != nil {
		return e
	}
	first, e := closureFirst(ctx, tx, r.f, original.Commands[0].Before.Economy, plan.FirstOrder)
	if e != nil {
		return e
	}
	original.Mode, original.InitialCounts = "d6-fault", [3]int64{}
	original.Commands = append([]expected{first}, original.Commands...)
	manifests := []manifest{original, fault}
	for _, m := range manifests {
		r.m = m
		if e = r.auditSnapshot(ctx, tx); e != nil {
			return e
		}
		checks[fmt.Sprintf("world_%d_manifest", m.World)] = r.r.Audit
	}
	requests, e := closureRequests(ctx, tx, r.c.Prefix, fixtures, manifests)
	if e != nil {
		return e
	}
	checks["request_resolution"] = requests
	if e = save(filepath.Join(out, "request-resolution.json"), requests); e != nil {
		return e
	}
	cities, e := closureCities(ctx, tx, fixtures, manifests)
	if e != nil {
		return e
	}
	checks["cities_and_full_ledgers"] = cities
	events, e := closureEvents(ctx, tx)
	if e != nil {
		return e
	}
	checks["events"] = events
	var legacyCities, wallets, goldRows, policies int
	if e = tx.QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM city WHERE world_id=?),(SELECT COUNT(*) FROM gold_wallet),(SELECT COUNT(*) FROM gold_ledger),(SELECT COUNT(*) FROM world_gold_policy)", original.Legacy).Scan(&legacyCities, &wallets, &goldRows, &policies); e != nil {
		return e
	}
	checks["legacy_and_gold_samples"] = map[string]any{"legacy_cities": legacyCities, "wallets": wallets, "gold_ledger_rows": goldRows, "policy_revisions": policies}
	if e = tx.Rollback(); e != nil {
		return e
	}
	// Existing service audit is also read-only; immutable fingerprints bracket it.
	game := &services.GameService{DB: r.db}
	for _, f := range fixtures {
		gold, err := game.AuditGold(ctx, f.World)
		if err != nil {
			return err
		}
		if gold.Mismatches != 0 || gold.OrderMismatches != 0 || gold.Grant || gold.Spend {
			return fmt.Errorf("closure gold policy, member or order mismatch")
		}
		checks[fmt.Sprintf("world_%d_gold", f.World)] = gold
	}
	projections, e := r.closureLiveReads(ctx, fixtures, cities.Economies)
	if e != nil {
		return e
	}
	checks["https_read_projections"] = projections
	afterTx, e := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return e
	}
	defer afterTx.Rollback()
	afterDigests, e := closureDigests(ctx, afterTx)
	if e != nil {
		return e
	}
	afterWatermarks, e := closureWatermarks(ctx, afterTx)
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(beforeDigests, afterDigests) {
		return fmt.Errorf("closure observed business rows changed across read-only checks")
	}
	for world, before := range beforeWatermarks {
		if afterWatermarks[world].Before(before) {
			return fmt.Errorf("closure world watermark regressed")
		}
	}
	checks["unchanged_table_digests"] = len(beforeDigests)
	checks["watermarks_monotonic"] = true
	if e = save(filepath.Join(out, "table-digests.json"), beforeDigests); e != nil {
		return e
	}
	limits := []string{"independent physical hosts and host power failure unverified", "original memory broker messages were not recovered", "persistent broker backlog recovery and long-term NTP unverified", "historical exact duplicate-wakeup counts unavailable; current broker rates are not cumulative counts", "cleanup and cleanup verification not executed by explicit user instruction"}
	if legacyCities == 0 {
		limits = append(limits, "legacy world has no city/business sample; legacy operating regression unverified")
	}
	if wallets == 0 && goldRows == 0 {
		limits = append(limits, "gold tables empty and policies disabled; nonzero wallet credit/debit regression unverified")
	}
	result["limitations"] = limits
	result["d6_complete"] = false
	if e = save(filepath.Join(out, "world-watermarks.json"), map[string]any{"before": beforeWatermarks, "after": afterWatermarks}); e != nil {
		return e
	}
	fmt.Printf("PASS D6.5 read-only checks: %d worlds, %d cities, %d full ledger rows; explicit sample/cleanup limits retained\n", len(fixtures), cities.Cities, cities.LedgerRows)
	return nil
}

func closureFirst(ctx context.Context, tx *sql.Tx, f fixture, template models.MistEconomy, path string) (expected, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return expected{}, e
	}
	o, e := order(bytes.TrimPrefix(b, []byte{239, 187, 191}))
	if e != nil {
		return expected{}, e
	}
	a := f.Players[0]
	c := expected{Player: a.Player, City: a.City, Request: "d6-vm-first", Phase: "original-first-order", Order: o}
	var player int64
	if e = tx.QueryRowContext(ctx, "SELECT c.world_player_id,wp.player_id FROM city c JOIN world_player wp ON wp.world_id=c.world_id AND wp.id=c.world_player_id WHERE c.world_id=? AND c.id=?", f.World, a.City).Scan(&c.Before.Member, &player); e != nil || player != a.Player {
		return c, fmt.Errorf("original first city owner mismatch")
	}
	var at, last time.Time
	var rows int
	if e = tx.QueryRowContext(ctx, "SELECT MIN(effective_at),MAX(effective_at),MAX(id),COUNT(*) FROM resource_ledger WHERE world_id=? AND city_id=? AND source_type=3", f.World, a.City).Scan(&at, &last, &c.Before.Ledger, &rows); e != nil {
		return c, e
	}
	if rows != 4 || !at.Equal(last) {
		return c, fmt.Errorf("original first city initialization mismatch")
	}
	template.SettledAt, template.Carry = at, [4]int64{}
	c.Before.Economy, c.Before.Carry = template, [4]int64{}
	return c, nil
}

func closureWatermarks(ctx context.Context, tx *sql.Tx) (map[int64]time.Time, error) {
	rows, e := tx.QueryContext(ctx, "SELECT id,processed_through_at FROM game_world ORDER BY id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := map[int64]time.Time{}
	for rows.Next() {
		var id int64
		var at sql.NullTime
		if e = rows.Scan(&id, &at); e != nil {
			return nil, e
		}
		out[id] = at.Time
	}
	return out, rows.Err()
}
