package baseline

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"my-clan-wars/models"
)

func testCredential(player int64, expires time.Time) (string, string) {
	var key [32]byte
	rand.Read(key[:])
	token := fmt.Sprintf("%x", key)
	return token, fmt.Sprintf("%x %d %d\n", sha256.Sum256([]byte(token)), player, expires.Unix())
}

func (a api) as(token string) api { a.token = token; return a }

func (a api) check(t *testing.T, path, body string, status int, dst any) {
	t.Helper()
	method := "GET"
	if body != "" {
		method = "POST"
	}
	req, err := http.NewRequestWithContext(t.Context(), method, a.url+path, strings.NewReader(body))
	must(t, err)
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := a.client.Do(req)
	must(t, err)
	defer res.Body.Close()
	if res.StatusCode != status || res.Header.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("%s: got %d, want %d", path, res.StatusCode, status)
	}
	if dst != nil {
		out := struct{ Data any }{dst}
		must(t, json.NewDecoder(res.Body).Decode(&out))
	}
}

func TestDeploymentIdentity(t *testing.T) {
	d := newDataset(t, 2, time.Now().UTC().Truncate(time.Second))
	dir := t.TempDir()
	bin := filepath.Join(dir, "game.exe")
	if output, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "../..").CombinedOutput(); err != nil {
		t.Fatal(err, string(output))
	}
	var legacyPlayer, world, city int64
	var raw []byte
	must(t, d.game.DB.QueryRow(`SELECT m.player_id,c.world_id,c.id,r.result FROM command_request r
 JOIN world_player m ON m.id=r.world_player_id JOIN city c ON c.world_player_id=m.id WHERE r.request_id='legacy'`).Scan(&legacyPlayer, &world, &city, &raw))
	var old models.Order
	must(t, json.Unmarshal(raw, &old))
	until := time.Now().Add(time.Hour)
	first, rowA := testCredential(d.cities[0].player, until)
	second, rowB := testCredential(d.cities[1].player, until)
	legacy, rowC := testCredential(legacyPlayer, until)
	expired, rowD := testCredential(d.cities[0].player, time.Now().Add(-time.Minute))
	unknown, rowE := testCredential(9999999, until)
	file := filepath.Join(dir, "identities")
	publish := func(data string) {
		t.Helper()
		must(t, os.WriteFile(file+".new", []byte(data), 0600))
		must(t, os.Rename(file+".new", file))
	}
	publish(rowA + rowB + rowC + rowD + rowE)
	a := startTestAPI(t, bin, d.dsn, 0, file)
	b := startTestAPI(t, bin, d.dsn, 0, file)
	root := fmt.Sprintf("/api/v1/worlds/%d", d.world)
	path := func(i int) string { return fmt.Sprintf("%s/cities/%d", root, d.cities[i].city) }
	tokens := []string{first, second}
	_, err := d.game.DB.Exec("INSERT INTO gold_wallet(world_id,world_player_id,balance) VALUES(?,?,4)", d.world, d.cities[0].member)
	must(t, err)
	for i, s := range d.cities {
		caller := a.as(tokens[i])
		var join models.JoinResult
		caller.check(t, root+"/join", fmt.Sprintf(`{"faction_id":"%d","name":"test","mist_only":true}`, faction(t, d.game, d.world)), 200, &join)
		var gold struct{ Balance string }
		caller.check(t, root+"/gold", "", 200, &gold)
		var read models.City
		caller.check(t, path(i), "", 200, &read)
		if join.CityID != s.city || read.WorldPlayerID != s.member || gold.Balance != []string{"4", "0"}[i] {
			t.Fatal("wrong player", i)
		}
		caller.check(t, path(i)+"/guide", "", 200, nil)
		caller.check(t, path(1-i), "", 403, nil)
		caller.check(t, path(1-i)+"/guide", "", 403, nil)
		caller.check(t, path(1-i)+"/orders?limit=2", "", 403, nil)
		var empty struct{ Items []models.Order }
		caller.check(t, path(i)+"/orders?limit=2&before_id=100", "", 200, &empty)
		if empty.Items == nil || len(empty.Items) != 0 {
			t.Fatal(empty)
		}
		for _, bad := range []string{"limit=101", "limit=1&limit=2", "before_id=0", "before_id=abc", "player_id=2", "limit=-1", "before_id=9999999999999999999999"} {
			caller.check(t, path(i)+"/orders?"+bad, "", 400, nil)
		}
		caller.check(t, path(i)+"?limit=2", "", 400, nil)
	}
	oldPath := fmt.Sprintf("/api/v1/worlds/%d/cities/%d/upgrades", world, city)
	oldBody := fmt.Sprintf(`{"building_id":"%d","request_id":"legacy"}`, old.BuildingID)
	if a.as(legacy).expect(t, oldPath, oldBody, 200, "") != old {
		t.Fatal("legacy replay")
	}
	b.as(first).expect(t, oldPath, oldBody, 403, "forbidden")

	const body = `{"slot":2,"code":"crop","target_level":1,"request_id":"shared-key"}`
	build := func(i int) string { return path(i) + "/buildings" }
	for _, token := range []string{expired, unknown, strings.Repeat("a", 64)} {
		a.as(token).expect(t, build(0), body, 401, "unauthorized")
	}
	b.as(second).expect(t, build(0), body, 403, "forbidden")
	var wg sync.WaitGroup
	var results [40]reply
	for i := range results {
		wg.Go(func() {
			node := []api{a, b}[i/2%2]
			r, err := node.as(tokens[i%2]).post(build(i%2), body)
			if err != nil {
				t.Error(err)
				return
			}
			results[i] = r
		})
	}
	wg.Wait()
	for i, r := range results {
		if r.Code != 200 || r.Data.ID <= 0 || r.Data != results[i%2].Data {
			t.Fatal("unexpected replay", i, r)
		}
	}
	if results[0].Data.ID == results[1].Data.ID {
		t.Fatal("shared order")
	}
	for i := range d.cities {
		d.cities[i].request = "shared-key"
		d.cities[i].order = results[i].Data
	}
	publish(rowB)
	for _, node := range []api{a, b} {
		node.as(first).expect(t, build(0), body, 401, "unauthorized")
		node.as(second).check(t, path(1), "", 200, nil)
	}
	publish(rowB + "broken")
	for _, node := range []api{a, b} {
		r, err := node.as(second).post(build(1), body)
		must(t, err)
		if r.Code != 503 || r.ErrorCode != "identity_unavailable" || !r.Retryable {
			t.Fatal(r)
		}
	}
	rotated, newRow := testCredential(d.cities[0].player, until)
	publish(newRow + rowB)
	if b.as(rotated).expect(t, build(0), body, 200, "") != results[0].Data {
		t.Fatal("rotation changed replay")
	}
	_, err = d.game.DB.Exec("UPDATE player SET status=2 WHERE id=?", d.cities[1].player)
	must(t, err)
	a.as(second).expect(t, build(1), body, 401, "unauthorized")
	_, err = d.game.DB.Exec("UPDATE player SET status=1 WHERE id=?", d.cities[1].player)
	must(t, err)
	// Break only the identity query in this disposable schema. Never authorize
	// from a previous successful request while the source is unavailable.
	_, err = d.game.DB.Exec("RENAME TABLE player TO offline_player")
	must(t, err)
	a.as(rotated).check(t, path(0), "", 503, nil)
	_, err = d.game.DB.Exec("RENAME TABLE offline_player TO player")
	must(t, err)
	a.as(rotated).check(t, path(0), "", 200, nil)
	d.game.Now = func() time.Time { return time.Now().UTC().Add(5 * time.Minute) }
	must(t, d.game.Tick(t.Context()))
	d.reconcile(t)
}
