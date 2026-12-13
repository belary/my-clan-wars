package services

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"my-clan-wars/internal/testdb"
	"my-clan-wars/settings"
)

func TestMySQLGoldMigration(t *testing.T) {
	ctx := t.Context()
	for _, historical := range []bool{false, true} {
		db, err := testdb.Open(t).DB()
		if err != nil {
			t.Fatal(err)
		}
		if historical {
			dir := t.TempDir()
			files, err := filepath.Glob("../migrations/00000[1-6]_*.up.sql")
			if err != nil || len(files) != 6 {
				t.Fatal(files, err)
			}
			for _, file := range files {
				data, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(dir, filepath.Base(file)), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err = settings.MigrateMist(ctx, db, dir); !errors.Is(err, os.ErrNotExist) || scalar(t, db, "SELECT MAX(version) FROM schema_migration") != 6 {
				t.Fatal(err)
			}
			g := &GameService{DB: db, Now: time.Now, MaxCatchup: 64}
			w, err := g.CreateMistWorld(ctx, "before-wallet", 42, os.DirFS("../docs/design"))
			if err != nil {
				t.Fatal(err)
			}
			p, err := g.CreateDevPlayer(ctx, "old")
			if err != nil {
				t.Fatal(err)
			}
			faction := scalar(t, db, "SELECT MIN(f.id) FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=?", w)
			c, err := g.JoinMist(ctx, w, p, faction, "old")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = g.Build(ctx, w, p, c.CityID, SiteCommand{Slot: 2, Code: "crop", TargetLevel: 1}, "old"); err != nil {
				t.Fatal(err)
			}
			// Simulate a stop after the first implicit DDL commit. Never
			// silently accept an existing table with an unverified shape.
			data, err := os.ReadFile("../migrations/000007_gold_wallet.up.sql")
			if err != nil {
				t.Fatal(err)
			}
			exec(t, db, strings.SplitN(string(data), ";", 2)[0])
			if err = settings.MigrateMist(ctx, db, "../migrations"); err == nil || scalar(t, db, "SELECT MAX(version) FROM schema_migration") != 6 {
				t.Fatal("partial DDL accepted")
			}
			if scalar(t, db, "SELECT COUNT(*) FROM gold_wallet") != 0 {
				t.Fatal("unexpected wallet data")
			}
			exec(t, db, "RENAME TABLE gold_wallet TO interrupted_empty_wallet")
		}
		for range 2 {
			if err = settings.MigrateMist(ctx, db, "../migrations"); err != nil {
				t.Fatal(err)
			}
		}
		if scalar(t, db, "SELECT COUNT(*) FROM schema_migration WHERE version BETWEEN 1 AND 7") != 7 ||
			scalar(t, db, "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name IN ('gold_wallet','gold_ledger','gold_backfill') AND column_comment<>''") != 19 ||
			scalar(t, db, "SELECT (SELECT COUNT(*) FROM gold_wallet)+(SELECT COUNT(*) FROM gold_ledger)+(SELECT COUNT(*) FROM gold_backfill)") != 0 {
			t.Fatal("incomplete or nonempty migration")
		}
		if historical && scalar(t, db, "SELECT COUNT(*) FROM game_order o JOIN world_event e ON e.subject_id=o.id AND e.world_id=o.world_id WHERE o.status=0 AND e.status=0 AND o.finish_at=e.due_at") != 1 {
			t.Fatal("pending order changed")
		}
	}
}
