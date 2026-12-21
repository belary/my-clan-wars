package baseline

import (
	"context"
	"fmt"
	"my-clan-wars/config"
	"my-clan-wars/internal/health"
	"my-clan-wars/settings"
	"my-clan-wars/worker"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHealthDatabase(t *testing.T) {
	d := newDataset(t, 1, time.Now().UTC())
	s := &health.State{Probe: health.Database(d.game.DB)}
	if !s.Ready(t.Context()) {
		t.Fatal("not ready")
	}
	_, err := d.game.DB.Exec("INSERT INTO schema_migration(version,sha256) VALUES(?,REPEAT('0',64))", settings.SchemaVersion+1)
	must(t, err)
	if s.Ready(t.Context()) {
		t.Fatal("future version admitted")
	}
	_, err = d.game.DB.Exec("DELETE FROM schema_migration WHERE version=?", settings.SchemaVersion+1)
	must(t, err)
	if !s.Ready(t.Context()) {
		t.Fatal("not recovered")
	}
}

type drainObserver struct {
	*recorder
	once             sync.Once
	entered, release chan struct{}
}

func (o *drainObserver) Count(name string) {
	o.recorder.Count(name)
	if name == "event_precommit" {
		o.once.Do(func() { close(o.entered); <-o.release })
	}
}
func TestWorkerGracefulDrain(t *testing.T) {
	d := newDataset(t, 2, time.Now().UTC().Add(-5*time.Minute).Truncate(time.Second))
	for i := range d.cities {
		var err error
		d.cities[i].order, err = d.build(t.Context(), i)
		must(t, err)
	}
	d.game.Now = time.Now
	o := &drainObserver{recorder: newRecorder(), entered: make(chan struct{}), release: make(chan struct{})}
	d.game.Observer = o
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx, d.game, config.Config{ScanWorkers: 1, ShutdownTimeout: 2 * time.Second})
	}()
	select {
	case <-o.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("no in-flight transaction")
	}
	cancel()
	select {
	case <-done:
		t.Fatal("did not drain")
	case <-time.After(30 * time.Millisecond):
	}
	close(o.release)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("drain timeout")
	}
	if n := d.completed(t); n != 1 {
		t.Fatal("started new city after stop", n)
	}
	d.game.Observer = nil
	must(t, d.game.Tick(t.Context()))
	d.reconcile(t)
}
func TestAPIGracefulDrain(t *testing.T) {
	d := newDataset(t, 1, time.Now().UTC().Truncate(time.Second))
	bin := filepath.Join(t.TempDir(), "game.exe")
	output, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "../..").CombinedOutput()
	if err != nil {
		t.Fatal(err, string(output))
	}
	control := "test-drain-token-at-least-24-bytes"
	t.Setenv("SLG_CONTROL_TOKEN", control)
	a := startAPI(t, bin, d.dsn, d.cities[0].player)
	s := d.cities[0]
	tx, err := d.game.DB.BeginTx(t.Context(), nil)
	must(t, err)
	defer tx.Rollback()
	var locked int64
	must(t, tx.QueryRow("SELECT id FROM city WHERE id=? FOR UPDATE", s.city).Scan(&locked))
	path := fmt.Sprintf("/api/v1/worlds/%d/cities/%d/buildings", d.world, s.city)
	result := make(chan reply, 1)
	go func() {
		r, e := a.post(path, `{"slot":2,"code":"crop","target_level":1,"request_id":"graceful"}`)
		if e != nil {
			t.Error(e)
		}
		result <- r
	}()
	deadline := time.Now().Add(4 * time.Second)
	for {
		var waiting int
		must(t, d.game.DB.QueryRow(`SELECT COUNT(*) FROM performance_schema.data_lock_waits w JOIN performance_schema.data_locks l ON l.ENGINE_LOCK_ID=w.REQUESTING_ENGINE_LOCK_ID AND l.ENGINE=w.ENGINE WHERE l.OBJECT_SCHEMA=DATABASE() AND l.OBJECT_NAME='city'`).Scan(&waiting))
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("request did not enter transaction")
		}
		time.Sleep(5 * time.Millisecond)
	}
	req, err := http.NewRequest("POST", a.url+"/internal/drain", strings.NewReader(""))
	must(t, err)
	req.Header.Set("Authorization", "Bearer "+control)
	res, err := a.client.Do(req)
	must(t, err)
	res.Body.Close()
	if res.StatusCode != 202 {
		t.Fatal(res.StatusCode)
	}
	select {
	case <-result:
		t.Fatal("in-flight transaction ended early")
	case <-time.After(30 * time.Millisecond):
	}
	must(t, tx.Commit())
	r := <-result
	if r.Code != 200 {
		t.Fatal(r)
	}
	d.cities[0].order = r.Data
	d.cities[0].request = "graceful"
	d.game.Now = func() time.Time { return r.Data.FinishAt.Add(time.Second) }
	must(t, d.game.Tick(t.Context()))
	d.reconcile(t)
	// The port must close after the original request completes.
	for deadline := time.Now().Add(3 * time.Second); ; {
		res, e := a.client.Get(a.url + "/livez")
		if e != nil {
			break
		}
		res.Body.Close()
		if time.Now().After(deadline) {
			t.Fatal("API stayed open")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
