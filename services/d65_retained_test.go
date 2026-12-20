package services

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"my-clan-wars/models"
	"my-clan-wars/settings"
)

// Explicit opt-in retained fixture. Does not use testdb.Open or its DROP cleanup.
func TestD65RetainedCompatibility(t *testing.T) {
	path := os.Getenv("SLG_D65_RETAIN_RECEIPT")
	if path == "" {
		t.Skip("requires script-created retained D6.5 database")
	}
	work, err := filepath.Abs("../.local/d6-vm")
	if err != nil {
		t.Fatal(err)
	}
	path, err = filepath.Abs(path)
	if err != nil || !strings.HasPrefix(path, work+string(os.PathSeparator)) {
		t.Fatal("retained receipt outside owned D6 root")
	}
	var owner struct {
		Run, Database, OriginalDatabase, ServerUUID, Output, Stage string
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(bytes.TrimPrefix(data, []byte{239, 187, 191}), &owner) != nil || !regexp.MustCompile(`^[a-f0-9]{32}$`).MatchString(owner.Run) || owner.Database != "slg_test_"+owner.Run[:16] || owner.Database == owner.OriginalDatabase || owner.Stage != "created-empty" || filepath.Dir(owner.Output) != filepath.Dir(path) {
		t.Fatal("invalid retained fixture receipt")
	}
	var original struct{ Database string }
	data, err = os.ReadFile(filepath.Join(work, "database.json"))
	if err != nil || json.Unmarshal(bytes.TrimPrefix(data, []byte{239, 187, 191}), &original) != nil || owner.OriginalDatabase != original.Database || owner.Database == original.Database {
		t.Fatal("retained fixture must not reuse the original D6 database")
	}
	cfg, err := mysql.ParseDSN(os.Getenv("SLG_D65_RETAIN_DSN"))
	if err != nil {
		t.Fatal("invalid retained fixture DSN")
	}
	host, port, err := net.SplitHostPort(cfg.Addr)
	if err != nil || cfg.Net != "tcp" || host != "127.0.0.1" || port != "13326" || cfg.DBName != owner.Database {
		t.Fatal("retained fixture target mismatch")
	}
	gdb, err := settings.InitDb(cfg.FormatDSN())
	if err != nil {
		t.Fatal("retained fixture connection failed")
	}
	s, err := New(gdb)
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	var server string
	if err = s.DB.QueryRow("SELECT @@server_uuid").Scan(&server); err != nil || server != owner.ServerUUID || scalar(t, s.DB, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE()") != 0 {
		t.Fatal("retained database is not the fresh owned schema; do not reinitialize")
	}
	checks := map[string]bool{}
	result := map[string]any{"scope": "retained single-host service-level regression; virtual logical time; no application deployment", "database": owner.Database, "retained": true, "cleanup": "not performed", "state": "failed", "checks": checks}
	t.Cleanup(func() {
		result["finished"] = time.Now().UTC()
		if t.Failed() {
			result["state"] = "failed"
		}
		b, e := json.MarshalIndent(result, "", "  ")
		if e == nil {
			_ = os.WriteFile(owner.Output, b, 0600)
		}
	})
	ctx := t.Context()
	if err = settings.MigrateMist(ctx, s.DB, "../migrations"); err != nil {
		t.Fatal(err)
	}
	checks["migration_8"] = true
	clock := new(atomic.Int64)
	clock.Store(time.Now().UTC().Add(-time.Hour).Truncate(time.Second).Unix())
	s.Now = func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	w, err := s.CreateDevWorld(ctx, "d65-retained-legacy", 42)
	if err != nil {
		t.Fatal(err)
	}
	player, err := s.CreateDevPlayer(ctx, "d65-retained-a")
	if err != nil {
		t.Fatal(err)
	}
	faction := scalar(t, s.DB, "SELECT MIN(f.id) FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=?", w)
	joined, err := s.Join(ctx, w, player, faction, "retained-legacy")
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{s: s, world: w, player: player, faction: faction, joined: joined, clock: clock}
	before := f.city(t)
	order := f.upgrade(t, "lumber", "d65-legacy-first")
	if again := f.upgrade(t, "lumber", "d65-legacy-first"); again != order {
		t.Fatal("legacy original retry changed result")
	}
	if _, err = s.Upgrade(ctx, w, player, joined.CityID, f.building(t, "quarry"), "d65-legacy-first"); !errors.Is(err, ErrConflict) {
		t.Fatal("legacy altered payload was not rejected", err)
	}
	clock.Store(order.FinishAt.Unix())
	if err = s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if err = s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	after := f.city(t)
	var raw []byte
	if err = s.DB.QueryRow("SELECT cost_snapshot FROM game_order WHERE id=?", order.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var cost models.Values
	if json.Unmarshal(raw, &cost) != nil {
		t.Fatal("legacy cost snapshot invalid")
	}
	want := before.Resources.Balance.Array()
	for i, fee := range cost.Array() {
		want[i] -= fee
	}
	if after.Resources.Balance.Array() != want || after.Resources.Rate.Wood != 10000 || scalar(t, s.DB, "SELECT COUNT(*) FROM game_order WHERE world_id=? AND status=1", w) != 1 || scalar(t, s.DB, "SELECT COUNT(*) FROM world_event WHERE world_id=? AND status=1", w) != 1 {
		t.Fatal("legacy fee, rate or completion mismatch")
	}
	clock.Add(10)
	preview := f.city(t)
	if preview.Resources.Balance.Wood != after.Resources.Balance.Wood+100000 {
		t.Fatal("legacy new rate was not effective after completion")
	}
	checks["legacy_upgrade_replay_conflict_and_segmented_production"] = true
	legacyCity, legacyWorld := joined.CityID, w
	loadLegacy := func() models.Resources {
		tx, e := s.DB.BeginTx(ctx, nil)
		if e != nil {
			t.Fatal(e)
		}
		defer tx.Rollback()
		state, e := models.LoadResources(ctx, tx, legacyCity)
		if e != nil {
			t.Fatal(e)
		}
		return state
	}
	legacyState := loadLegacy()
	w, err = s.CreateMistWorld(ctx, "d65-retained-gold", 42, os.DirFS("../docs/design"))
	if err != nil {
		t.Fatal(err)
	}
	faction = scalar(t, s.DB, "SELECT MIN(f.id) FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=?", w)
	joined, err = s.JoinMist(ctx, w, player, faction, "retained-gold-a")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateDevPlayer(ctx, "d65-retained-b")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.JoinMist(ctx, w, other, faction, "retained-gold-b"); err != nil {
		t.Fatal(err)
	}
	f.world, f.faction, f.joined = w, faction, joined
	if _, err = s.SetGoldGrants(ctx, w, 0, true); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err = s.BackfillGoldPage(ctx, w, 1, 50); err != nil {
			t.Fatal(err)
		}
	}
	gold, err := s.AuditGold(ctx, w)
	if err != nil || gold.Wallets != 2 || gold.Credits != 8 || gold.Balance != 8 || gold.Mismatches != 0 {
		t.Fatal("retained gold grant audit mismatch", err)
	}
	checks["two_wallet_grants_and_idempotent_backfill"] = true
	if _, err = s.changeGoldPolicy(ctx, w, 1, true, true); err != nil {
		t.Fatal(err)
	}
	paid, err := f.order(SiteCommand{Slot: 2, Code: "crop", TargetLevel: 1}, "d65-paid-order")
	if err != nil {
		t.Fatal(err)
	}
	clock.Add(1)
	tx, payment := f.stagedDebit(t, paid)
	if err = s.commitPaidCompletion(ctx, tx, payment); err != nil {
		t.Fatal(err)
	}
	clock.Store(paid.FinishAt.Unix() + 1)
	if err = s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if again, e := f.order(SiteCommand{Slot: 2, Code: "crop", TargetLevel: 1}, "d65-paid-order"); e != nil || again != paid {
		t.Fatal("paid original build replay changed result")
	}
	gold, err = s.AuditGold(ctx, w)
	if err != nil || gold.Wallets != 2 || gold.Credits != 8 || gold.Debits != 2 || gold.Balance != 6 || gold.Mismatches != 0 || gold.OrderMismatches != 0 {
		t.Fatal("retained gold debit/order audit mismatch", err)
	}
	result["positive_gold"] = gold
	checks["internal_paid_completion_late_wakeup_and_build_replay"] = true
	// Retain a separately named negative world; never repair or hide its test corruption.
	negative, err := s.CreateMistWorld(ctx, "d65-negative-wallet-audit", 43, os.DirFS("../docs/design"))
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range []int64{player, other} {
		if _, err = s.JoinMist(ctx, negative, p, faction, fmt.Sprintf("negative-wallet-%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.SetGoldGrants(ctx, negative, 0, true); err != nil {
		t.Fatal(err)
	}
	if _, err = s.BackfillGoldPage(ctx, negative, 1, 50); err != nil {
		t.Fatal(err)
	}
	exec(t, s.DB, "UPDATE gold_wallet SET balance=IF(world_player_id=(SELECT MIN(wp.id) FROM world_player wp WHERE wp.world_id=?),3,5) WHERE world_id=?", negative, negative)
	bad, err := s.AuditGold(ctx, negative)
	if err != nil || bad.Balance != 8 || bad.Mismatches != 2 {
		t.Fatal("opposite wallet errors escaped member-by-member audit", err)
	}
	result["intentional_negative_gold"] = bad
	checks["opposite_wallet_errors_detected_without_total_balance_difference"] = true
	if loadLegacy() != legacyState || scalar(t, s.DB, "SELECT COUNT(*) FROM game_order WHERE world_id=?", legacyWorld) != 1 {
		t.Fatal("legacy persisted state changed during mist/gold regression")
	}
	checks["legacy_persisted_state_unchanged_by_gold_worlds"] = true
	result["state"] = "passed"
	result["limits"] = []string{"service-level fixture only; no API/Worker deployment or Broker", "virtual logical clock, not physical timing", "paid completion uses test-only staged debit; no public spend endpoint tested", "negative world deliberately retains two mismatched wallets; not current D6 worlds"}
}
