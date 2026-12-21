package baseline

import (
	"encoding/json"
	"my-clan-wars/settings"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWorkerHealthControl(t *testing.T) {
	dir := os.Getenv("SLG_TEST_RELEASE_DIR")
	if dir == "" {
		t.Skip("set SLG_TEST_RELEASE_DIR")
	}
	data := readReleaseFile(t, dir, "worker.yaml")
	if !strings.Contains(data, "health_addr:") {
		t.Skip("requires D4 package")
	}
	d := newDataset(t, 1, time.Now().UTC().Add(-5*time.Minute).Truncate(time.Second))
	var err error
	d.cities[0].order, err = d.build(t.Context(), 0)
	must(t, err)
	addr := freeAddress(t)
	data = strings.Replace(data, "127.0.0.1:18082", addr, 1)
	path := filepath.Join(t.TempDir(), "worker.yaml")
	must(t, os.WriteFile(path, []byte(data), 0600))
	token := "test-worker-control-token-at-least-24"
	cmd := exec.CommandContext(t.Context(), filepath.Join(dir, "slg.exe"), "-config", path, "-action", "worker")
	cmd.Env = append(os.Environ(), "SLG_DSN="+d.dsn, "SLG_INSTANCE_ID=health-worker", "SLG_DEV_TOKEN=", "SLG_CONTROL_TOKEN="+token, "SLG_PULSAR_URL=pulsar://"+freeAddress(t))
	must(t, cmd.Start())
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	client := &http.Client{Timeout: time.Second}
	defer client.CloseIdleConnections()
	get := func(path string) (int, string) {
		res, e := client.Get("http://" + addr + path)
		if e != nil {
			return 0, ""
		}
		defer res.Body.Close()
		var body struct{ State string }
		_ = json.NewDecoder(res.Body).Decode(&body)
		return res.StatusCode, body.State
	}
	eventually(t, 5*time.Second, func() bool { code, state := get("/status"); return code == 200 && state == "degraded" })
	eventually(t, 3*time.Second, func() bool { return d.completed(t) == 1 })
	_, err = d.game.DB.Exec("INSERT INTO schema_migration(version,sha256) VALUES(?,REPEAT('0',64))", settings.SchemaVersion+1)
	must(t, err)
	code, _ := get("/readyz")
	if code != 503 {
		t.Fatal(code)
	}
	code, _ = get("/livez")
	if code != 200 {
		t.Fatal(code)
	}
	_, err = d.game.DB.Exec("DELETE FROM schema_migration WHERE version=?", settings.SchemaVersion+1)
	must(t, err)
	code, _ = get("/readyz")
	if code != 200 {
		t.Fatal(code)
	}
	req, err := http.NewRequest("POST", "http://"+addr+"/internal/drain", nil)
	must(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := client.Do(req)
	must(t, err)
	res.Body.Close()
	if res.StatusCode != 202 {
		t.Fatal(res.StatusCode)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(12 * time.Second):
		t.Fatal("worker failed graceful exit")
	}
	d.reconcile(t)
}
