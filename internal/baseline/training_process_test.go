package baseline

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"my-clan-wars/config"
	"my-clan-wars/models"
	"my-clan-wars/services"
)

func trainingDataset(t *testing.T, n int) *dataset {
	t.Helper()
	return trainingDatasetAt(t, n, time.Now().UTC().Truncate(time.Second).Add(-3*time.Hour))
}

func trainingDatasetAt(t *testing.T, n int, start time.Time) *dataset {
	t.Helper()
	d := newDataset(t, n, start)
	ctx, opening := t.Context(), d.game.Now
	_, err := d.game.DB.Exec("UPDATE game_world SET training_enabled=1 WHERE id=?", d.world)
	must(t, err)
	for _, actor := range d.cities {
		d.game.Now = opening
		for i, c := range []services.SiteCommand{{Slot: 29, Code: "main", TargetLevel: 2}, {Slot: 29, Code: "main", TargetLevel: 3},
			{Slot: 30, Code: "rally", TargetLevel: 1}, {Slot: 19, Code: "barracks", TargetLevel: 1}} {
			o, err := d.game.Build(ctx, d.world, actor.player, actor.city, c, fmt.Sprintf("train-open-%d", i))
			must(t, err)
			d.game.Now = func() time.Time { return o.FinishAt }
			must(t, d.game.Tick(ctx))
		}
	}
	d.game.Now = time.Now
	// Accelerated definitions belong only to this disposable test ruleset.
	_, err = d.game.DB.Exec("UPDATE cfg_troop SET train_seconds=1 WHERE ruleset_id=(SELECT ruleset_id FROM game_world WHERE id=?)", d.world)
	must(t, err)
	return d
}

func nodeTrainingBody(t *testing.T, d *dataset, i int, request string, quantity int64) string {
	t.Helper()
	actor := d.cities[i]
	q, err := d.game.TrainingPreview(t.Context(), services.TrainingTarget{World: d.world, Player: actor.player, City: actor.city}, "obs_shield", quantity)
	must(t, err)
	if q.Max < quantity {
		t.Fatal(q)
	}
	return fmt.Sprintf(`{"request_id":%q,"troop_code":"obs_shield","quantity":%d,"quote_version":%q}`, request, quantity, q.Version)
}

func trainingNode(t *testing.T, d *dataset, bin, role string) *cacheNode {
	return startMarchNode(t, d, bin, role, config.Config{})
}

func startMarchNode(t *testing.T, d *dataset, bin, role string, broker config.Config) *cacheNode {
	t.Helper()
	addr, control := freeAddress(t), freeAddress(t)
	dir := t.TempDir()
	cfg := filepath.Join(dir, "node.yaml")
	content := readReleaseFile(t, "../../deploy", role+".yaml")
	content = strings.ReplaceAll(strings.ReplaceAll(content, "127.0.0.1:18081", addr), "127.0.0.1:18082", addr)
	if os.Getenv("HC_CITY_ACTORS") == "1" {
		content = strings.Replace(content, "city_actors: false", "city_actors: true", 1)
	}
	if os.Getenv("HC_ACTOR_FENCING") == "1" {
		content = strings.Replace(content, "actor_fencing: false", "actor_fencing: true", 1)
	}
	if role == "worker" {
		if os.Getenv("HC_SCAN_BURST") == "1" {
			content = strings.Replace(content, "scan_burst: false", "scan_burst: true", 1)
		}
		if os.Getenv("HC_SCAN_DYNAMIC") == "1" {
			content = strings.Replace(content, "scan_dynamic: false", "scan_dynamic: true", 1)
		}
	}
	if role == "worker" && broker.Redis.ScanEnabled {
		r := broker.Redis
		if !strings.HasPrefix(r.Addr, "127.0.0.1:") || r.Addr == "127.0.0.1:6379" || !strings.HasPrefix(r.Environment, "ho04-") {
			t.Fatal("invalid isolated scan configuration")
		}
		content = strings.Replace(content, "  enabled: false", "  enabled: true", 1)
		content = strings.Replace(content, "  scan_enabled: false", "  scan_enabled: true\n  environment: "+r.Environment, 1)
	}
	must(t, os.WriteFile(cfg, []byte(content), 0600))
	key := rand.Text() + rand.Text()
	keyPath := filepath.Join(dir, "key")
	must(t, os.WriteFile(keyPath, []byte(key), 0600))
	token, row := testCredential(d.cities[0].player, time.Now().Add(time.Hour))
	identityPath := filepath.Join(dir, "identities")
	must(t, os.WriteFile(identityPath, []byte(row), 0600))
	cmd := exec.CommandContext(t.Context(), bin, "-action", role, "-config", cfg)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "SLG_DSN="+d.dsn, "SLG_DEV_TOKEN=", "SLG_CITY_CACHE_FILE=",
		"SLG_REDIS_ADDR=", "SLG_PULSAR_URL=", "SLG_TEST_IDENTITIES_FILE="+identityPath, "GIN_MODE=release",
		"SLG_D6_FAULT_ENABLE=1", "SLG_D6_FAULT_ADDR="+control, "SLG_D6_FAULT_TOKEN_FILE="+keyPath)
	if role == "worker" && broker.Redis.ScanEnabled {
		cmd.Env = append(cmd.Env, "SLG_REDIS_ADDR="+broker.Redis.Addr, "SLG_REDIS_USERNAME="+broker.Redis.Username, "SLG_REDIS_PASSWORD="+broker.Redis.Password)
	}
	if broker.PulsarURL != "" {
		cmd.Env = append(cmd.Env, "SLG_PULSAR_URL="+broker.PulsarURL, "SLG_PULSAR_TOPIC="+broker.PulsarTopic,
			"SLG_PULSAR_SUBSCRIPTION="+broker.PulsarSubscription, "SLG_PULSAR_TOKEN=")
	}
	logFile, err := os.Create(filepath.Join(dir, "node.log"))
	must(t, err)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	t.Cleanup(func() {
		logFile.Close()
		if t.Failed() {
			content, _ := os.ReadFile(filepath.Join(dir, "node.log"))
			t.Log(string(content))
		}
	})
	must(t, cmd.Start())
	n := &cacheNode{api{url: "http://" + addr, token: token, client: &http.Client{Timeout: 6 * time.Second}}, cmd, "http://" + control, key}
	t.Cleanup(n.kill)
	eventually(t, 8*time.Second, func() bool {
		res, err := n.client.Get(n.url + "/readyz")
		if err != nil {
			return false
		}
		defer res.Body.Close()
		return res.StatusCode == 200
	})
	if role == "worker" && broker.PulsarURL == "" {
		n.set(t, "scan", `{"disabled":true}`)
	}
	return n
}

func buildTrainingBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "training-fault.exe")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-tags", "d6fault", "-o", bin, "../..").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	return bin
}

func TestTrainingProcessCrashes(t *testing.T) {
	bin := buildTrainingBinary(t)
	for _, point := range []string{"training_garrison_written", "training_order_closed", "event_precommit", "event_committed"} {
		t.Run(point, func(t *testing.T) {
			d := trainingDataset(t, 1)
			actor := d.cities[0]
			body := nodeTrainingBody(t, d, 0, "crash-order", 3)
			a := trainingNode(t, d, bin, "api")
			path := fmt.Sprintf("/api/v1/worlds/%d/cities/%d/training", d.world, actor.city)
			reply := trainingHTTP(t, a.api, "POST", path, body)
			if reply.Code != 200 {
				t.Fatal(reply)
			}
			var event int64
			must(t, d.game.DB.QueryRow("SELECT id FROM world_event WHERE event_type=2 AND subject_id=?", reply.Data.Order.ID).Scan(&event))
			raw, err := json.Marshal(services.Wake{World: d.world, City: actor.city, Event: event})
			must(t, err)
			worker := trainingNode(t, d, bin, "worker")
			eventually(t, 5*time.Second, func() bool { return !time.Now().Before(reply.Data.Order.Finish) })
			worker.arm(t, point)
			done := make(chan struct{})
			go func() { worker.fault("wake-probe", string(raw)); close(done) }()
			worker.entered(t)
			worker.kill()
			select {
			case <-done:
			case <-time.After(7 * time.Second):
				t.Fatal("wake did not end after crash")
			}
			var soldiers int64
			must(t, d.game.DB.QueryRow("SELECT COALESCE(SUM(quantity),0) FROM city_troop WHERE city_id=?", actor.city).Scan(&soldiers))
			want := int64(0)
			if point == "event_committed" {
				want = 3
			}
			if soldiers != want {
				t.Fatal("unexpected crash state", soldiers, want)
			}
			restarted := trainingNode(t, d, bin, "worker")
			restarted.set(t, "wake-probe", string(raw))
			restarted.set(t, "wake-probe", string(raw))
			must(t, d.game.DB.QueryRow("SELECT SUM(quantity) FROM city_troop WHERE city_id=?", actor.city).Scan(&soldiers))
			if soldiers != 3 {
				t.Fatal("restart issued wrong quantity", soldiers)
			}
			got := trainingHTTP(t, a.api, "GET", path+"/result?request_id=crash-order", "")
			if got.Code != 200 || got.Data != reply.Data {
				t.Fatal(got, reply)
			}
			d.game.Now = func() time.Time { return reply.Data.Order.Finish }
			var city models.City
			city, err = d.game.City(t.Context(), d.world, actor.player, actor.city)
			must(t, err)
			if city.ActiveTraining != nil || city.Garrison[0].Quantity != 3 {
				t.Fatal(city)
			}
		})
	}
}
