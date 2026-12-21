package baseline

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"my-clan-wars/internal/testdb"
	"my-clan-wars/services"
	"my-clan-wars/settings"
)

func freeAddress(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer l.Close()
	return l.Addr().String()
}

func readReleaseFile(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	must(t, err)
	return string(data)
}

func startChild(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	must(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
}

// Exercise the extracted binary, with no repository-relative files in its cwd.
func TestReleaseRoles(t *testing.T) {
	dir := os.Getenv("SLG_TEST_RELEASE_DIR")
	if dir == "" {
		t.Skip("set SLG_TEST_RELEASE_DIR to an extracted local build")
	}
	bin := filepath.Join(dir, "slg.exe")
	work := t.TempDir()
	pool, dsn := testdb.OpenWithDSN(t)
	g, err := services.New(pool)
	must(t, err)
	file := filepath.Join(work, "identities")
	command := func(ctx context.Context, role, id, cfg string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, bin, "-action", role, "-config", cfg)
		cmd.Dir = work
		cmd.Env = append(os.Environ(), "SLG_INSTANCE_ID="+id, "SLG_DSN="+dsn, "SLG_DEV_TOKEN=", "GIN_MODE=release", "SLG_PULSAR_URL=", "SLG_TEST_IDENTITIES_FILE=")
		if role == "api" {
			cmd.Env = append(cmd.Env, "SLG_TEST_IDENTITIES_FILE="+file)
		}
		return cmd
	}
	once := func(role, cfg, expected string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		output, err := command(ctx, role, "job-1", filepath.Join(dir, cfg+".yaml")).CombinedOutput()
		if ctx.Err() != nil || (err != nil) != (expected != "") || !strings.Contains(string(output), expected) || strings.Contains(string(output), dsn) {
			t.Fatalf("unexpected %s result, expected %q, error %v", role, expected, err)
		}
		if expected == "" && !strings.Contains(string(output), "role=migrate instance=job-1 max_procs=1 memory_bytes=134217728") {
			t.Fatal("migration log missing instance or limits")
		}
	}
	for _, role := range []string{"api", "worker"} {
		once(role, role, fmt.Sprintf("require migration %d", settings.SchemaVersion))
	}
	budgetConfig := strings.Replace(readReleaseFile(t, dir, "worker.yaml"), "limit: 80", "limit: 10000", 1)
	if budgetConfig != readReleaseFile(t, dir, "worker.yaml") {
		budgetPath := filepath.Join(work, "over-budget.yaml")
		must(t, os.WriteFile(budgetPath, []byte(budgetConfig), 0600))
		output, err := command(t.Context(), "worker", "budget-check", budgetPath).CombinedOutput()
		if err == nil || !strings.Contains(string(output), "exceeds MySQL max_connections") {
			t.Fatal("server budget not enforced")
		}
	}
	once("api", "worker", "match -action")
	once("init", "migrate", "match -action")
	once("serve", "api", "match -action")
	once("migrate", "migrate", "")
	once("migrate", "migrate", "")
	var versions, worlds, players int
	must(t, g.DB.QueryRow("SELECT (SELECT COUNT(*) FROM schema_migration),(SELECT COUNT(*) FROM game_world),(SELECT COUNT(*) FROM player)").Scan(&versions, &worlds, &players))
	if versions != settings.SchemaVersion || worlds != 0 || players != 0 {
		t.Fatal("unexpected schema or seeded data", versions, worlds, players)
	}
	// Validate the stored digests against the original SQL on disk.
	must(t, settings.MigrateMist(t.Context(), g.DB, "../../migrations"))

	d := seedDataset(t, g, dsn, 1, time.Now().UTC().Add(-5*time.Minute).Truncate(time.Second))
	s := &d.cities[0]
	s.order, err = d.build(t.Context(), 0)
	must(t, err)
	if !s.order.FinishAt.Before(time.Now()) {
		t.Fatal("fixture not overdue")
	}
	token, row := testCredential(s.player, time.Now().Add(time.Hour))
	must(t, os.WriteFile(file, []byte(row), 0600))
	path := fmt.Sprintf("/api/v1/worlds/%d/cities/%d", d.world, s.city)
	start := func(id string) api {
		t.Helper()
		addr := freeAddress(t)
		data := readReleaseFile(t, dir, "api.yaml")
		data = strings.Replace(data, "127.0.0.1:18081", addr, 1)
		// Deliberately set the development combined-server switch.
		data = strings.Replace(data, "worker: false", "worker: true", 1)
		cfg := filepath.Join(work, id+".yaml")
		must(t, os.WriteFile(cfg, []byte(data), 0600))
		startChild(t, command(t.Context(), "api", id, cfg))
		a := api{"http://" + addr, token, &http.Client{Timeout: 3 * time.Second}}
		t.Cleanup(a.client.CloseIdleConnections)
		for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); {
			res, err := a.client.Get(a.url + "/healthCheck")
			if err == nil {
				res.Body.Close()
				if res.StatusCode == 200 {
					a.check(t, path, "", 200, nil)
					play, err := a.client.Get(a.url + "/play/")
					must(t, err)
					play.Body.Close()
					if play.StatusCode != 404 {
						t.Fatal("play route enabled")
					}
					return a
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("API not ready", id)
		return api{}
	}
	a, b := start("api-a"), start("api-b")
	status := func() int {
		var value int
		must(t, g.DB.QueryRow("SELECT status FROM game_order WHERE id=?", s.order.ID).Scan(&value))
		return value
	}
	time.Sleep(2500 * time.Millisecond)
	a.check(t, path, "", 200, nil)
	b.check(t, path, "", 200, nil)
	if status() != 0 {
		t.Fatal("API processed overdue order")
	}
	t.Log("two APIs left overdue order pending across two scan periods")
	startChild(t, command(t.Context(), "worker", "worker-1", filepath.Join(dir, "worker.yaml")))
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && status() == 0; {
		time.Sleep(50 * time.Millisecond)
	}
	d.reconcile(t)
	t.Log("standalone worker completed order and reconciliation passed")
	t.Run("https", func(t *testing.T) {
		checkEntry(t, dir, a, path)
	})
}
