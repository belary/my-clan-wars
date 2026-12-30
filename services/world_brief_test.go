package services

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"my-clan-wars/internal/testdb"
)

func TestNoticeContract(t *testing.T) {
	raw, err := os.ReadFile("../web/play/world-features/contract.test.json")
	if err != nil {
		t.Fatal(err)
	}
	var data struct{ Dates [][2]*string }
	if err = json.Unmarshal(raw, &data); err != nil || len(data.Dates) != 4 {
		t.Fatal(err)
	}
	for _, sample := range data.Dates {
		var at time.Time
		if sample[0] != nil {
			at, err = time.Parse(time.RFC3339, *sample[0])
			if err != nil {
				t.Fatal(err)
			}
		}
		d := joinedDate(at)
		if (d == nil) != (sample[1] == nil) || d != nil && *d != *sample[1] {
			t.Fatal("date mismatch", at)
		}
	}
	if _, err := NewNoticeReader(nil, nil); err == nil {
		t.Fatal("missing key")
	}
	reader := func(v byte) *NoticeReader {
		r, e := NewNoticeReader(nil, bytes.Repeat([]byte{v}, 32))
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	a, b, c := reader(1), reader(1), reader(2)
	pos := noticePosition{1, 101, 11, 14, 80, 86400}
	token := a.encode(pos)
	if token == a.encode(pos) {
		t.Fatal("repeated ciphertext")
	}
	got, err := b.position(token, 101, 11, 1)
	if err != nil || got.After != 14 || got.High != 80 {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		r         *NoticeReader
		w, m, now int64
	}{{b, 102, 11, 1}, {b, 101, 12, 1}, {b, 101, 11, 86400}, {c, 101, 11, 1}} {
		if _, err := tc.r.position(token, tc.w, tc.m, tc.now); !errors.Is(err, ErrNoticeCursor) {
			t.Fatal("cursor accepted", err)
		}
	}
	key := a.displayKey(101, 11, 14)
	if key != b.displayKey(101, 11, 14) || key == b.displayKey(101, 12, 14) || key == b.displayKey(102, 11, 14) {
		t.Fatal("display key scope")
	}
}

func TestMySQLWorldBrief(t *testing.T) {
	f := mistFixture(t)
	ctx, db := testContext, f.s.DB
	key := bytes.Repeat([]byte{4}, 32)
	a, err := NewNoticeReader(db, key)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewNoticeReader(db, key)
	if err != nil {
		t.Fatal(err)
	}
	read := func(r *NoticeReader, after string, n int, more bool) NoticePage {
		t.Helper()
		page, e := r.Brief(ctx, f.world, f.player, after)
		if e != nil || len(page.Items) != n || page.More != more || page.Cursor == "" {
			t.Fatalf("items=%d more=%v err=%v", len(page.Items), page.More, e)
		}
		return page
	}
	initial := read(a, "", 1, false)
	// A real but uncommitted capital is invisible, including after rollback.
	pending, err := f.s.CreateDevPlayer(ctx, "pending-capital")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	result, err := tx.Exec("INSERT INTO world_player(world_id,ruleset_id,player_id,faction_id,lord_name) SELECT id,ruleset_id,?,?,'pending' FROM game_world WHERE id=?", pending, f.faction, f.world)
	if err != nil {
		t.Fatal(err)
	}
	member, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	result, err = tx.Exec("INSERT INTO city(world_id,world_player_id,tile_id,name,is_capital) SELECT t.world_id,?,t.id,'pending',1 FROM map_tile t LEFT JOIN city c ON c.tile_id=t.id WHERE t.world_id=? AND t.can_found_city=1 AND c.id IS NULL LIMIT 1", member, f.world)
	if err != nil {
		t.Fatal(err)
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		t.Fatal("missing capital fixture", e)
	}
	read(b, initial.Cursor, 0, false)
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	read(a, initial.Cursor, 0, false)
	if initial.Items[0].Name != "邻村" {
		t.Fatal("unexpected initial history")
	}
	other, err := f.s.CreateMistWorld(ctx, "brief-other", 43, os.DirFS("../docs/design"))
	if err != nil {
		t.Fatal(err)
	}
	add := func(world int64, i int) int64 {
		name := fmt.Sprintf("lord-%03d", i)
		id, e := f.s.CreateDevPlayer(ctx, name)
		if e != nil {
			t.Fatal(e)
		}
		j, e := f.s.JoinMist(ctx, world, id, f.faction, name)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = db.Exec("UPDATE world_player SET joined_at='2026-12-31 16:00:00' WHERE id=?", j.WorldPlayerID); e != nil {
			t.Fatal(e)
		}
		return id
	}
	add(f.world, 1)
	outsider := add(other, 99)
	exec(t, db, "UPDATE game_world SET start_at=DATE_SUB(start_at,INTERVAL 1 DAY) WHERE id=?", other)
	add(other, 100)
	cross, e := b.Brief(ctx, other, outsider, "")
	if e != nil || len(cross.Items) != 1 || cross.Items[0].Date == nil || *cross.Items[0].Date != "2027-01-01" {
		t.Fatal("date varied by world", e)
	}
	if _, err = a.Brief(ctx, f.world, outsider, ""); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	for i := 2; i <= 65; i++ {
		add(other, 100+2*i)
		add(other, 101+2*i)
		add(f.world, i)
	}
	cursor := initial.Cursor
	seen := map[string]bool{}
	for i, n := range []int{20, 20, 20, 5, 2} {
		page := read([]*NoticeReader{b, a}[i%2], cursor, n, i < 3)
		for _, item := range page.Items {
			if seen[item.Key] || item.Name != fmt.Sprintf("lord-%03d", len(seen)+1) || item.Date == nil || *item.Date != "2027-01-01" {
				t.Fatal("order or projection mismatch", len(seen))
			}
			seen[item.Key] = true
		}
		if i == 0 {
			replay := read(a, cursor, 20, true)
			if replay.Items[0].Key != page.Items[0].Key {
				t.Fatal("replay")
			}
			add(f.world, 66)
			add(f.world, 67)
		}
		cursor = page.Cursor
	}
	read(a, cursor, 0, false)
	rule := scalar(t, db, "SELECT ruleset_id FROM game_world WHERE id=?", f.world)
	high := scalar(t, db, "SELECT MAX(id) FROM world_player WHERE world_id=?", f.world)
	for _, suffix := range []string{" ASC LIMIT 21", " DESC LIMIT 20"} {
		var plan string
		if err := db.QueryRow("EXPLAIN ANALYZE "+noticeRange+suffix, f.world, rule, f.joined.WorldPlayerID, high).Scan(&plan); err != nil {
			t.Fatal(err)
		}
		t.Log(plan)
	}
	latest := read(b, "", 20, false)
	if latest.Items[0].Name != "lord-067" || latest.Items[19].Name != "lord-048" {
		t.Fatal("history order")
	}
}

func TestMySQLWorldBriefActiveMarch(t *testing.T) {
	f, from, _, _, _, _ := marchBattleFixture(t)
	db := f.s.DB
	r, err := NewNoticeReader(db, bytes.Repeat([]byte{8}, 32))
	if err != nil {
		t.Fatal(err)
	}
	before := testdb.WorldFeatureState(t, db)
	for _, cursor := range []string{"", "self"} {
		if _, err = r.Brief(t.Context(), from.World, from.Player, cursor); err != nil {
			t.Fatal(err)
		}
	}
	if before != testdb.WorldFeatureState(t, db) {
		t.Fatal("brief modified active march or economy")
	}
}
