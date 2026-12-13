package services

import (
	"errors"
	"strings"
	"testing"
	"time"

	"my-clan-wars/models"
	"my-clan-wars/settings"
)

func TestBuildKeyContract(t *testing.T) {
	for _, id := range []string{"", " a", "a ", "x y", "\t", "a\x00b", "\x7f", "城", strings.Repeat("x", 65)} {
		if _, err := newBuildKey(id, 1, 1, 2, nil); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted %q", id)
		}
	}
	for _, id := range []string{"!", strings.Repeat("~", 64), "Ab-c"} {
		old, err := newBuildKey(id, 1, 1, 2, nil)
		if err != nil || old.id != id || old.hash != "660aa253ee01a15e39acaa8be48a1be656038a6b5e6e4833a0293f89b15d2ca6" {
			t.Fatal(old, err)
		}
		mist, err := newBuildKey(id, 2, 3, 0, &SiteCommand{2, "crop", 1})
		if err != nil || mist.hash != "1198876c01c26a4082a59825d1c47f6a72dccdce784dd04230069a637371efb4" {
			t.Fatal(mist, err)
		}
	}
}

func TestMySQLHistoricalBuildReplay(t *testing.T) {
	f := setup(t)
	// Frozen v1 order JSON from the original encoding, independent of the current encoder.
	const snapshot = `{"id":"9007199254740993","building_id":"2","target_level":1,"status":0,"start_at":"2026-12-11T00:00:00Z","finish_at":"2026-12-11T00:00:05Z"}`
	exec(t, f.s.DB, `INSERT INTO command_request(world_id,world_player_id,request_id,command_type,payload_hash,effective_at,result)
       VALUES(?,?,'Old-Key',1,?, ?,?)`, f.world, f.joined.WorldPlayerID, "660aa253ee01a15e39acaa8be48a1be656038a6b5e6e4833a0293f89b15d2ca6", f.s.Now(), snapshot)
	o, err := f.s.Upgrade(testContext, f.world, f.player, f.joined.CityID, 2, "Old-Key")
	want := models.Order{ID: 9007199254740993, BuildingID: 2, TargetLevel: 1, StartAt: f.s.Now(), FinishAt: f.s.Now().Add(5 * time.Second)}
	if err != nil || o != want {
		t.Fatal(o, err)
	}
	if _, err = f.s.Upgrade(testContext, f.world, f.player+1, f.joined.CityID, 2, "Old-Key"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM game_order") != 0 {
		t.Fatal("replay created an order")
	}
	f.upgrade(t, "lumber", "old-key")
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM command_request") != 2 {
		t.Fatal("case folded key")
	}
}

func TestMySQLCommandInsertRace(t *testing.T) {
	f := mistFixture(t)
	cmd := SiteCommand{2, "crop", 1}
	// Install a winner on another connection immediately after the initial
	// lookup miss. A second city of this player could win the same key.
	clock := f.s.Now
	for _, conflict := range []bool{false, true} {
		id := "same"
		target := cmd
		if conflict {
			id = "changed"
			target.Slot = 3
		}
		k, err := newBuildKey(id, f.world, f.joined.CityID, 0, &target)
		if err != nil {
			t.Fatal(err)
		}
		f.s.Now = func() time.Time {
			f.s.Now = clock
			exec(t, f.s.DB, `INSERT INTO command_request(world_id,world_player_id,request_id,command_type,payload_hash,effective_at,result)
                VALUES(?,?,?,1,?,?,?)`, f.world, f.joined.WorldPlayerID, id, k.hash, clock(),
				`{"id":"99","building_id":"2","target_level":1,"status":0,"start_at":"2026-12-11T00:00:00Z","finish_at":"2026-12-11T00:02:30Z"}`)
			return clock()
		}
		got, err := f.order(cmd, id)
		if conflict {
			if !errors.Is(err, ErrConflict) || got.ID != 0 {
				t.Fatal(got, err)
			}
		} else if err != nil || got.ID != 99 {
			t.Fatal(got, err)
		}
	}
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM game_order WHERE world_id=?", f.world) != 0 ||
		scalar(t, f.s.DB, "SELECT COUNT(*) FROM resource_ledger WHERE world_id=? AND reason=2", f.world) != 0 {
		t.Fatal("loser committed changes")
	}
}

func TestMySQLLegacyReplayAcrossMigration(t *testing.T) {
	f := setupBaseline(t)
	first := f.upgrade(t, "lumber", "before-v4")
	if f.upgrade(t, "lumber", "before-v4") != first {
		t.Fatal("original schema replay changed")
	}
	if err := settings.MigrateMist(testContext, f.s.DB, "../migrations"); err != nil {
		t.Fatal(err)
	}
	f.clock.Store(first.FinishAt.Unix())
	if err := f.s.Tick(testContext); err != nil {
		t.Fatal(err)
	}
	if f.upgrade(t, "lumber", "before-v4") != first {
		t.Fatal("snapshot changed across migration")
	}
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM game_order") != 1 || scalar(t, f.s.DB, "SELECT COUNT(*) FROM world_event WHERE status=1 AND city_id=0") != 1 {
		t.Fatal("legacy queue or order changed")
	}
}
