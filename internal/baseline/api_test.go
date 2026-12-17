package baseline

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"my-clan-wars/models"
	"my-clan-wars/services"
)

type api struct {
	url, token string
	client     *http.Client
}

func startAPI(t *testing.T, binary, dsn string, player int64) api {
	t.Helper()
	return startTestAPI(t, binary, dsn, player, "")
}

func startTestAPI(t *testing.T, binary, dsn string, player int64, identities string) api {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	addr := listener.Addr().String()
	cfg := filepath.Join(t.TempDir(), "test.yaml")
	yaml := "addr: " + addr + "\nworker: false\n"
	a := api{"http://" + addr, "", &http.Client{Timeout: 10 * time.Second}}
	args := []string{"-config", cfg, "-action", "api"}
	if identities == "" {
		a.token = rand.Text()
		args = append(args, "-player-id", fmt.Sprint(player))
	} else {
		yaml += "auth_mode: deployment\n"
	}
	must(t, os.WriteFile(cfg, []byte(yaml), 0600))
	cmd := exec.CommandContext(t.Context(), binary, args...)
	cmd.Dir = "../.."
	cmd.Env = append(os.Environ(), "SLG_DSN="+dsn, "SLG_DEV_TOKEN="+a.token, "SLG_TEST_IDENTITIES_FILE="+identities, "GIN_MODE=release")
	must(t, listener.Close())
	must(t, cmd.Start())
	t.Cleanup(func() {
		a.client.CloseIdleConnections()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	for deadline := time.Now().Add(12 * time.Second); time.Now().Before(deadline); {
		res, err := a.client.Get(a.url + "/healthCheck")
		if err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				return a
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("test API did not become ready")
	return api{}
}

type reply struct {
	Code      int
	ErrorCode string `json:"error_code"`
	Retryable bool
	Data      models.Order
}

func (a api) post(path, body string) (reply, error) {
	req, err := http.NewRequest(http.MethodPost, a.url+path, strings.NewReader(body))
	if err != nil {
		return reply{}, err
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return reply{}, err
	}
	defer resp.Body.Close()
	var result reply
	if err = json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return reply{}, err
	}
	if resp.StatusCode != result.Code {
		return reply{}, fmt.Errorf("HTTP %d body %d", resp.StatusCode, result.Code)
	}
	return result, nil
}

func (a api) expect(t *testing.T, path, body string, status int, code string) models.Order {
	t.Helper()
	r, err := a.post(path, body)
	must(t, err)
	if r.Code != status || r.ErrorCode != code || r.Retryable || (status != 200 && r.Data.ID != 0) {
		t.Fatalf("expected %d %q, got %+v", status, code, r)
	}
	return r.Data
}

// Consume a committed 200 at the transport boundary but return EOF to the caller.
type loseSuccess struct{}

func (loseSuccess) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil || resp.StatusCode != 200 {
		return resp, err
	}
	defer resp.Body.Close()
	if _, err = io.Copy(io.Discard, resp.Body); err != nil {
		return nil, err
	}
	return nil, io.ErrUnexpectedEOF
}

func TestDualAPI(t *testing.T) {
	d := newDataset(t, 2, time.Now().UTC().Truncate(time.Second))
	bin := filepath.Join(t.TempDir(), "game.exe")
	if output, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "../..").CombinedOutput(); err != nil {
		t.Fatal(err, string(output))
	}
	const body = `{"slot":2,"code":"crop","target_level":1,"request_id":"same-key"}`
	path := func(i int) string {
		return fmt.Sprintf("/api/v1/worlds/%d/cities/%d/buildings", d.world, d.cities[i].city)
	}
	for i := range d.cities {
		d.cities[i].request = "same-key"
	}
	a := startAPI(t, bin, d.dsn, d.cities[0].player)
	b := startAPI(t, bin, d.dsn, d.cities[0].player)

	_, err := d.game.DB.Exec(`CREATE TRIGGER abort_command BEFORE UPDATE ON command_request FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='before commit'`)
	must(t, err)
	failed, err := a.post(path(0), body)
	must(t, err)
	if failed.Code != 500 || !failed.Retryable || failed.Data.ID != 0 {
		t.Fatal(failed)
	}
	_, err = d.game.DB.Exec("DROP TRIGGER abort_command")
	must(t, err)
	for _, table := range []string{"command_request", "game_order", "world_event", "resource_ledger"} {
		var n int
		q := "SELECT COUNT(*) FROM " + table + " WHERE world_id=?"
		if table == "resource_ledger" {
			q += " AND source_type<>3"
		}
		must(t, d.game.DB.QueryRow(q, d.world).Scan(&n))
		if n != 0 {
			t.Fatal("partial commit", table)
		}
	}

	// Race the first successful insertion; do not warm the replay cache.
	var wg sync.WaitGroup
	results := make([]reply, 100)
	start := make(chan struct{})
	for i := range results {
		wg.Go(func() {
			<-start
			node := b
			if i%2 == 1 {
				node = a
			}
			got, err := node.post(path(0), body)
			if err != nil {
				t.Error(err)
				return
			}
			results[i] = got
		})
	}
	close(start)
	wg.Wait()
	first := results[0].Data
	for i, r := range results {
		if r.Code != 200 || r.Data != first || r.Data.ID <= 0 {
			t.Fatalf("request %d: %+v", i, r)
		}
	}
	d.cities[0].order = first
	t.Logf("100/100 responses returned order %d on two API processes", first.ID)
	for _, different := range []string{strings.Replace(body, "2", "7", 1), strings.Replace(body, "level\":1", "level\":2", 1)} {
		b.expect(t, path(0), different, 409, "request_id_conflict")
	}
	a.expect(t, strings.TrimSuffix(path(0), "buildings")+"upgrades", `{"building_id":"2","request_id":"same-key"}`, 409, "request_id_conflict")
	b.expect(t, path(0), strings.Replace(body, "same-key", "other-tab", 1), 409, "order_pending")
	a.expect(t, path(1), body, 403, "forbidden")

	t.Run("lost_response", func(t *testing.T) {
		c := startAPI(t, bin, d.dsn, d.cities[1].player)
		e := startAPI(t, bin, d.dsn, d.cities[1].player)
		c.client.Transport = loseSuccess{}
		if _, err := c.post(path(1), body); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("expected lost 200: %v", err)
		}
		var raw []byte
		must(t, d.game.DB.QueryRow("SELECT result FROM command_request WHERE world_player_id=? AND request_id=?", d.cities[1].member, "same-key").Scan(&raw))
		var committed models.Order
		must(t, json.Unmarshal(raw, &committed))
		got := e.expect(t, path(1), body, 200, "")
		if got != committed || got.ID == first.ID {
			t.Fatal(got, committed)
		}
		d.cities[1].order = got
		e.expect(t, path(0), body, 403, "forbidden")
	})
	if t.Failed() {
		t.FailNow()
	}
	d.game.Now = func() time.Time { return d.cities[1].order.FinishAt.Add(time.Second) }
	must(t, d.game.Tick(t.Context()))
	reordered := `{"request_id":"same-key","target_level":1,"code":"crop","slot":2}`
	if b.expect(t, path(0), reordered, 200, "") != first {
		t.Fatal("completed replay changed")
	}
	// With the worker's clock after completion, another tab must still
	// present the current level, even when using a brand new key.
	if _, err := d.game.Build(t.Context(), d.world, d.cities[0].player, d.cities[0].city, services.SiteCommand{Slot: 2, Code: "crop", TargetLevel: 1}, "stale-tab"); !errors.Is(err, services.ErrSite) {
		t.Fatalf("stale target after completion: %v", err)
	}
	d.reconcile(t)

	t.Run("legacy", func(t *testing.T) {
		var player, world, city int64
		var raw []byte
		must(t, d.game.DB.QueryRow(`SELECT m.player_id,c.world_id,c.id,r.result FROM command_request r
           JOIN world_player m ON m.id=r.world_player_id JOIN city c ON c.world_player_id=m.id WHERE r.request_id='legacy'`).Scan(&player, &world, &city, &raw))
		var old models.Order
		must(t, json.Unmarshal(raw, &old))
		url := fmt.Sprintf("/api/v1/worlds/%d/cities/%d/upgrades", world, city)
		data := fmt.Sprintf(`{"building_id":"%d","request_id":"legacy"}`, old.BuildingID)
		for range 2 {
			node := startAPI(t, bin, d.dsn, player)
			if got := node.expect(t, url, data, 200, ""); got != old {
				t.Fatal(got)
			}
		}
	})
}
