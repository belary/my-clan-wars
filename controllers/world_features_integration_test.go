package controllers

import (
	"bytes"
	"context"

	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"my-clan-wars/internal/testdb"
	"my-clan-wars/services"
	"my-clan-wars/settings"
)

func TestMySQLNoticeAPIs(t *testing.T) {
	ctx := t.Context()
	gdb, dsn := testdb.OpenWithDSN(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	game, err := services.New(gdb)
	check(err)
	db := game.DB
	check(settings.MigrateMist(ctx, db, "../migrations"))
	game.Now = func() time.Time { return time.Now().UTC().Add(-time.Second) }
	world, err := game.CreateMistWorld(ctx, "brief", 42, os.DirFS("../docs/design"))
	check(err)
	var faction int64
	check(db.QueryRow("SELECT f.id FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=? AND f.code='obsidian'", world).Scan(&faction))
	update := func(q string, args ...any) { t.Helper(); _, e := db.Exec(q, args...); check(e) }
	players := map[string]int64{}
	join := func(name string) int64 {
		t.Helper()
		p, e := game.CreateDevPlayer(ctx, name)
		check(e)
		j, e := game.JoinMist(ctx, world, p, faction, name)
		check(e)
		players[name] = p
		return j.CityID
	}
	city := join("first")
	bookRouter := gin.New()
	bookRouter.GET("/worlds/:world/cities/:city/encyclopedia", requirePlayer(func(_ context.Context, token string) (int64, error) { return players[token], nil }, false), encyclopediaHandler(game))
	book := func(token, query string, expected int) {
		req := httptest.NewRequest("GET", fmt.Sprintf("/worlds/%d/cities/%d/encyclopedia%s", world, city, query), nil)
		req.Header.Set("Authorization", "Bearer "+token)
		out := httptest.NewRecorder()
		bookRouter.ServeHTTP(out, req)
		if out.Code != expected || out.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("book HTTP %d", out.Code)
		}
		if expected == 200 {
			var res struct{ Data services.Encyclopedia }
			check(json.Unmarshal(out.Body.Bytes(), &res))
			if len(res.Data.Troops) != 1 || res.Data.Troops[0].Code != "obs_shield" || strings.Contains(out.Body.String(), "effects") {
				t.Fatal("book projection")
			}
		}
	}
	book("first", "", 200)
	book("first", "?after=self", 400)
	book("revoked", "", 401)
	// Each HTTP listener has a distinct pool, reader, and authentication middleware.
	api := func(k byte) string {
		pool, e := settings.Open(dsn)
		check(e)
		t.Cleanup(func() { pool.Close() })
		reader, e := services.NewNoticeReader(pool, bytes.Repeat([]byte{k}, 32))
		check(e)
		router := gin.New()
		router.GET("/api/v1/worlds/:world/brief", requirePlayer(func(_ context.Context, token string) (int64, error) {
			return players[token], nil
		}, true), briefHandler(reader))
		server := httptest.NewServer(router)
		t.Cleanup(server.Close)
		return fmt.Sprintf("%s/api/v1/worlds/%d/brief", server.URL, world)
	}
	a, b, bad := api(1), api(1), api(2)
	fetch := func(url, user, cursor string, status int) services.NoticePage {
		t.Helper()
		if cursor != "" {
			url += "?after=" + cursor
		}
		req, e := http.NewRequestWithContext(ctx, "GET", url, nil)
		check(e)
		req.Header.Set("Authorization", "Bearer "+user)
		resp, e := http.DefaultClient.Do(req)
		check(e)
		defer resp.Body.Close()
		raw, e := io.ReadAll(resp.Body)
		check(e)
		if resp.StatusCode != status || resp.Header.Get("Cache-Control") != "private, no-store" {
			t.Fatalf("HTTP %d wanted %d", resp.StatusCode, status)
		}
		var res struct {
			Data  struct{ Notices services.NoticePage }
			Error string `json:"error_code"`
		}
		check(json.Unmarshal(raw, &res))
		if status == 400 && res.Error != "notice_cursor_reset" {
			t.Fatal("wrong cursor error")
		}
		if status == 200 {
			if res.Data.Notices.Cursor == "" {
				t.Fatal("no cursor")
			}
			for _, field := range []string{"player_id", "joined_at", "account", "tile_id", "coordinates", "troops", "stock"} {
				if bytes.Contains(raw, []byte(field)) {
					t.Fatal("private field", field)
				}
			}
		}
		return res.Data.Notices
	}
	empty := fetch(a, "first", "", 200)
	if len(empty.Items) != 0 {
		t.Fatal("self visible")
	}
	join("second")
	join("second")
	update("UPDATE world_player SET joined_at='2026-12-31 15:59:59' WHERE player_id=?", players["second"])
	book("second", "", 403)
	delta := fetch(b, "first", empty.Cursor, 200)
	if len(delta.Items) != 1 || delta.Items[0].Date == nil || *delta.Items[0].Date != "2026-12-31" {
		t.Fatal("duplicate or date")
	}
	fetch(b, "second", delta.Cursor, 400)
	fetch(bad, "first", delta.Cursor, 400)
	fetch(a, "revoked", "", 401)
	// The development clock only supports a single world.
	update("CREATE TABLE dev_play_clock(world_id BIGINT PRIMARY KEY, rate INT, real_at DATETIME(6), game_at DATETIME(6))")
	update("INSERT INTO dev_play_clock VALUES(?,1,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))", world)
	check(game.ConfigurePlayClock(ctx, true))
	target := services.TrainingTarget{World: world, City: city, Player: players["first"]}
	check(game.SetPlaySpeed(ctx, target, 5))
	before := testdb.WorldFeatureState(t, db)
	replay := fetch(a, "first", "self", 200)
	if len(replay.Items) != 1 || replay.Items[0].Key != delta.Items[0].Key || *replay.Items[0].Date != "2026-12-31" {
		t.Fatal("speed changed projection")
	}
	if before != testdb.WorldFeatureState(t, db) {
		t.Fatal("brief mutated business state")
	}
	check(game.SetPlaySpeed(ctx, target, 1))
	update("UPDATE player SET status=2 WHERE id=?", players["second"])
	if len(fetch(b, "first", "", 200).Items) != 0 {
		t.Fatal("disabled account visible")
	}
	fetch(a, "second", "", 403)
	update("UPDATE player SET status=1 WHERE id=?", players["second"])
	if len(fetch(b, "first", delta.Cursor, 200).Items) != 0 {
		t.Fatal("restoration replayed join")
	}
	update("UPDATE city SET status=2 WHERE world_player_id=(SELECT id FROM world_player WHERE player_id=?)", players["second"])
	if len(fetch(a, "first", "", 200).Items) != 0 {
		t.Fatal("invalid capital visible")
	}
	update("UPDATE city SET status=1 WHERE world_player_id=(SELECT id FROM world_player WHERE player_id=?)", players["second"])
	update("UPDATE world_player SET lord_name='   ' WHERE player_id=?", players["second"])
	if len(fetch(a, "first", "", 200).Items) != 0 {
		t.Fatal("empty name visible")
	}
	name := "引号‘新城’<b>甲</b>"
	update("UPDATE world_player SET lord_name=? WHERE player_id=?", name, players["second"])
	history := fetch(b, "first", "", 200)
	if len(history.Items) != 1 || history.Items[0].Name != name || history.Items[0].Key != delta.Items[0].Key {
		t.Fatal("renamed lord lost identity")
	}
	for i := 0; i < 25; i++ {
		join(fmt.Sprintf("extra-%02d", i))
	}
	update("UPDATE world_player SET joined_at='2026-12-31 16:00:00' WHERE lord_name LIKE 'extra-%'")
	edge := strings.Repeat("界", 64)
	update("UPDATE world_player SET lord_name=? WHERE lord_name='extra-00'", edge)
	before = testdb.WorldFeatureState(t, db)
	first := fetch(a, "first", delta.Cursor, 200)
	if len(first.Items) != 20 || !first.More || first.Items[0].Name != edge || *first.Items[0].Date != "2027-01-01" {
		t.Fatal("first page")
	}
	last := fetch(b, "first", first.Cursor, 200)
	if len(last.Items) != 5 || last.More || last.Items[4].Name != "extra-24" {
		t.Fatal("second page")
	}
	if len(fetch(a, "first", last.Cursor, 200).Items) != 0 {
		t.Fatal("unexpected replay")
	}
	if before != testdb.WorldFeatureState(t, db) {
		t.Fatal("pagination wrote state")
	}
	if os.Getenv("SLG_TEST_BROWSER") == "1" {
		browser := exec.CommandContext(ctx, "node", "../scripts/check-notice-api.js", a, b)
		input, e := json.Marshal(empty)
		check(e)
		browser.Stdin = bytes.NewReader(input)
		output, e := browser.CombinedOutput()
		t.Log(string(output))
		check(e)
		if before != testdb.WorldFeatureState(t, db) {
			t.Fatal("browser mutated state")
		}
	}
}
