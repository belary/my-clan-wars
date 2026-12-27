package baseline

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"my-clan-wars/config"
	"my-clan-wars/internal/citycache"
	"my-clan-wars/models"
)

// Test-only, loopback relay. An armed relay drops a single acknowledgement
// after the upstream has executed the command. No traffic is logged.
type cacheRelay struct {
	net.Listener
	cut, loseRedis, loseCommit atomic.Bool
	live                       sync.Map
	holdOpen                   atomic.Bool
	entered, release           chan struct{}
}

func relay(t *testing.T, upstream string) *cacheRelay {
	t.Helper()
	host, port, e := net.SplitHostPort(upstream)
	if e != nil || host != "127.0.0.1" || port == "3308" || port == "6379" {
		t.Fatal("non-test relay")
	}
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	must(t, e)
	p := &cacheRelay{Listener: l, entered: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(func() { p.disconnect(); l.Close() })
	go func() {
		for {
			left, e := l.Accept()
			if e != nil {
				return
			}
			go func() {
				defer left.Close()
				p.live.Store(left, true)
				defer p.live.Delete(left)
				if p.cut.Load() {
					return
				}
				right, e := net.DialTimeout("tcp", upstream, time.Second)
				if e != nil {
					return
				}
				defer right.Close()
				var commit atomic.Bool
				go func() {
					defer right.Close()
					buf := make([]byte, 65536)
					for {
						n, e := left.Read(buf)
						if e != nil {
							return
						}
						if bytes.HasSuffix(buf[:n], []byte("\x03COMMIT")) && p.loseCommit.CompareAndSwap(true, false) {
							commit.Store(true)
						}
						if bytes.HasSuffix(buf[:n], []byte("\r\nopen\r\n")) && p.holdOpen.CompareAndSwap(true, false) {
							close(p.entered)
							select {
							case <-p.release:
							case <-time.After(3 * time.Second):
								return
							}
						}
						if _, e = right.Write(buf[:n]); e != nil {
							return
						}
					}
				}()
				buf := make([]byte, 65536)
				for {
					n, e := right.Read(buf)
					if e != nil {
						return
					}
					if commit.Load() || bytes.Contains(buf[:n], []byte("$2\r\nok\r\n")) && p.loseRedis.CompareAndSwap(true, false) {
						return
					}
					if _, e = left.Write(buf[:n]); e != nil {
						return
					}
				}
			}()
		}
	}()
	return p
}

func (p *cacheRelay) disconnect() {
	p.cut.Store(true)
	p.live.Range(func(k, v any) bool { k.(net.Conn).Close(); return true })
}

type cacheNode struct {
	api
	cmd          *exec.Cmd
	control, key string
}

func (n *cacheNode) kill() {
	if n.cmd.ProcessState == nil {
		n.cmd.Process.Kill()
		n.cmd.Wait()
	}
	n.client.CloseIdleConnections()
}

// A successful GET can use MySQL without rebuilding when CityClock.Window
// straddles a second. Before injecting a fault, require a real cached fixture.
// Only an absent key may retry. HTTP, Redis and revision failures remain fatal.
func (d *cacheTrial) warmSource(t *testing.T, n *cacheNode, out *models.City) ([]byte, int64) {
	t.Helper()
	actor := d.cities[0]
	var body []byte
	var rev int64
	eventually(t, 2*time.Second, func() bool {
		n.check(t, d.path(0), "", 200, out)
		var err error
		body, rev, err = d.game.CityCache.Read(t.Context(), actor.city, actor.player)
		must(t, err)
		if len(body) == 0 {
			return false
		}
		if out.ID != actor.city || rev != out.ReadRevision {
			t.Fatal("cached source identity or revision mismatch")
		}
		return true
	})
	return body, rev
}

func (d *cacheTrial) node(t *testing.T, bin, role string, r, m *cacheRelay) *cacheNode {
	t.Helper()
	return d.nodeWithBroker(t, bin, role, r, m, config.Config{})
}

func (d *cacheTrial) nodeWithBroker(t *testing.T, bin, role string, r, m *cacheRelay, broker config.Config) *cacheNode {
	t.Helper()
	addr, control := freeAddress(t), freeAddress(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "config.yaml")
	cfg := readReleaseFile(t, "../../deploy", role+".yaml")
	cfg = strings.ReplaceAll(strings.ReplaceAll(cfg, "127.0.0.1:18081", addr), "127.0.0.1:18082", addr)
	must(t, os.WriteFile(file, []byte(cfg), 0600))
	key := rand.Text() + rand.Text()
	keyFile := filepath.Join(dir, "control")
	must(t, os.WriteFile(keyFile, []byte(key), 0600))
	cache, dsn := d.cfg, d.dsn
	if r != nil {
		cache.Address = r.Addr().String()
	}
	if m != nil {
		v, e := mysql.ParseDSN(dsn)
		must(t, e)
		v.Addr = m.Addr().String()
		dsn = v.FormatDSN()
	}
	cmd := exec.CommandContext(t.Context(), bin, "-action", role, "-config", file)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "SLG_DSN="+dsn, "SLG_CITY_CACHE_FILE="+d.config(t, cache), "SLG_CITY_PASSWORD="+d.server.Password,
		"SLG_DEV_TOKEN=", "SLG_REDIS_ADDR=", "SLG_PULSAR_URL=", "GIN_MODE=release", "SLG_TEST_IDENTITIES_FILE="+d.file,
		"SLG_D6_FAULT_ENABLE=1", "SLG_D6_FAULT_ADDR="+control, "SLG_D6_FAULT_TOKEN_FILE="+keyFile)
	if role == "worker" && broker.PulsarURL != "" {
		cmd.Env = append(cmd.Env, "SLG_PULSAR_URL="+broker.PulsarURL, "SLG_PULSAR_TOPIC="+broker.PulsarTopic, "SLG_PULSAR_SUBSCRIPTION="+broker.PulsarSubscription, "SLG_PULSAR_TOKEN=")
	}
	must(t, cmd.Start())
	n := &cacheNode{api{"http://" + addr, d.token, &http.Client{Timeout: 6 * time.Second}}, cmd, "http://" + control, key}
	t.Cleanup(n.kill)
	eventually(t, 8*time.Second, func() bool {
		res, e := n.client.Get(n.url + "/readyz")
		if e != nil {
			return false
		}
		res.Body.Close()
		return res.StatusCode == 200
	})
	return n
}

func (n *cacheNode) fault(path, body string) (bool, error) {
	req, _ := http.NewRequest("POST", n.control+"/"+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+n.key)
	res, e := n.client.Do(req)
	if e != nil {
		return false, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return false, fmt.Errorf("fault %s status %d", path, res.StatusCode)
	}
	var result struct{ Entered bool }
	e = json.NewDecoder(res.Body).Decode(&result)
	return result.Entered, e
}

func (n *cacheNode) set(t *testing.T, path, body string) {
	t.Helper()
	_, e := n.fault(path, body)
	must(t, e)
}
func (n *cacheNode) arm(t *testing.T, point string) {
	n.set(t, "arm", fmt.Sprintf(`{"point":%q}`, point))
}
func (n *cacheNode) entered(t *testing.T) {
	t.Helper()
	eventually(t, 4*time.Second, func() bool { yes, e := n.fault("state", ""); must(t, e); return yes })
}

func (d *cacheTrial) body(i int) string {
	return fmt.Sprintf(`{"slot":2,"code":"crop","target_level":1,"request_id":%q}`, d.cities[i].request)
}
func (d *cacheTrial) verify(t *testing.T, a api, i int, rev int64) {
	t.Helper()
	var city models.City
	if i == 1 {
		a = a.as(d.other)
	}
	a.check(t, d.path(i), "", 200, &city)
	if city.ReadRevision != rev || (rev == 2) != (city.ActiveOrder != nil) {
		t.Fatalf("city %d got V%d want V%d", i, city.ReadRevision, rev)
	}
}

func (d *cacheTrial) finish(t *testing.T) {
	d.game.Now = func() time.Time { return time.Now().UTC().Add(5 * time.Minute) }
	must(t, d.game.Tick(t.Context()))
	d.reconcile(t)
}

func TestCityCacheNodes(t *testing.T) {
	if os.Getenv("SLG_CITY_TEST_SERVER") == "" {
		t.Skip("needs isolated Redis")
	}
	bin := filepath.Join(t.TempDir(), "trial.exe")
	if output, e := exec.CommandContext(t.Context(), "go", "build", "-tags", "d6fault", "-o", bin, "../..").CombinedOutput(); e != nil {
		t.Fatal(e, string(output))
	}
	t.Run("concurrent-requests", func(t *testing.T) {
		d := newTrial(t, 2)
		a, b := d.node(t, bin, "api", nil, nil), d.node(t, bin, "api", nil, nil)
		for i := range 2 {
			d.verify(t, b.api, i, 1)
			path, body := d.path(i)+"/buildings", d.body(i)
			left, right := a.api, b.api
			second := body
			if i == 1 {
				left, right = a.as(d.other), b.as(d.other)
				second = strings.Replace(body, d.cities[i].request, "competing", 1)
			}
			start := make(chan struct{})
			results := make(chan reply, 2)
			send := func(x api, msg string) { <-start; r, _ := x.post(path, msg); results <- r }
			go send(left, body)
			go send(right, second)
			close(start)
			x, y := <-results, <-results
			if i == 0 && (x.Code != 200 || y.Code != 200 || x.Data != y.Data) {
				t.Fatal("non-idempotent", x.Code, y.Code)
			}
			if i == 1 && !((x.Code == 200 && y.Code == 409) || (x.Code == 409 && y.Code == 200)) {
				t.Fatal("conflict", x.Code, y.Code)
			}
			if x.Code != 200 {
				x = y
			}
			d.cities[i].order = x.Data
			must(t, d.game.DB.QueryRow("SELECT request_id FROM command_request WHERE world_id=? AND world_player_id=?", d.world, d.cities[i].member).Scan(&d.cities[i].request))
			d.verify(t, b.api, i, 2)
		}
		d.finish(t)
	})
	t.Run("lost-publish-reply", func(t *testing.T) {
		d := newTrial(t, 2)
		p := relay(t, d.server.Address)
		a, b := d.node(t, bin, "api", p, nil), d.node(t, bin, "api", nil, nil)
		p.loseRedis.Store(true)
		eventually(t, 2*time.Second, func() bool { d.verify(t, a.api, 0, 1); return !p.loseRedis.Load() })
		raw, rev, e := d.game.CityCache.Read(t.Context(), d.cities[0].city, d.cities[0].player)
		must(t, e)
		if len(raw) == 0 || rev != 1 {
			t.Fatal("READY overwritten after unknown publish")
		}
		d.verify(t, b.api, 0, 1)
	})
	t.Run("controller-crash", func(t *testing.T) {
		d := newTrial(t, 2)
		ctx, db := t.Context(), d.game.DB
		must(t, d.admin.Disable(ctx, db))
		controller := filepath.Join(t.TempDir(), "controller.exe")
		if out, e := exec.CommandContext(ctx, "go", "build", "-o", controller, "../../cmd/city-cache").CombinedOutput(); e != nil {
			t.Fatal(e, string(out))
		}
		before := d.cfg.Generation
		for round := range 2 {
			p := relay(t, d.server.Address)
			p.holdOpen.Store(true)
			cfg := d.cfg
			cfg.Generation = fmt.Sprintf("%032x", round+1)
			cfg.Address = p.Addr().String()
			child := exec.CommandContext(ctx, controller, "-action", "enable", "-previous", before)
			child.Env = append(os.Environ(), "SLG_TEST_DSN="+d.dsn, "SLG_CITY_ADMIN_PASSWORD="+d.server.Admin, "SLG_CITY_CACHE_FILE="+d.config(t, cfg))
			must(t, child.Start())
			select {
			case <-p.entered:
			case <-time.After(3 * time.Second):
				t.Fatal("did not reach OPEN")
			}
			if round == 0 {
				must(t, child.Process.Kill())
				child.Wait()
			}
			var guarded int
			must(t, db.QueryRow("SELECT COUNT(*) FROM game_world WHERE id=? AND cache_mode='GUARDED' AND cache_gen=?", d.world, cfg.Generation).Scan(&guarded))
			if guarded != 1 {
				t.Fatal("world not guarded")
			}
			admin, e := citycache.New(cfg.Binding, d.server.Address, d.server.Admin, true)
			must(t, e)
			must(t, admin.Disable(ctx, db))
			close(p.release)
			if round == 1 && child.Wait() == nil {
				t.Fatal("late OPEN succeeded")
			}
			must(t, admin.Disable(ctx, db))
			admin.Close()
			if _, e = d.game.CityCache.Claim(ctx, d.cities[0].city); e == nil {
				t.Fatal("old connection allowed")
			}
			before = cfg.Generation
		}
	})
	t.Run("clock-failure-after-invalidation", func(t *testing.T) {
		d := newTrial(t, 2)
		a, b := d.node(t, bin, "api", nil, nil), d.node(t, bin, "api", nil, nil)
		d.verify(t, b.api, 0, 1)
		a.arm(t, "city_invalidated")
		result := make(chan reply, 1)
		go func() { r, _ := a.post(d.path(0)+"/buildings", d.body(0)); result <- r }()
		a.entered(t)
		a.set(t, "clock", `{"OffsetMS":8000}`)
		a.set(t, "release", "")
		if got := <-result; got.Code != 503 || !got.Retryable {
			t.Fatal("clock jump accepted", got.Code)
		}
		d.verify(t, b.api, 0, 1)
		b.check(t, d.path(0)+"/buildings", d.body(0), 200, &d.cities[0].order)
		b.as(d.other).check(t, d.path(1)+"/buildings", d.body(1), 200, &d.cities[1].order)
		d.finish(t)
	})
	t.Run("mysql-recovery", func(t *testing.T) {
		d := newTrial(t, 2)
		v, e := mysql.ParseDSN(d.dsn)
		must(t, e)
		m := relay(t, v.Addr)
		a := d.node(t, bin, "api", nil, m)
		d.verify(t, a.api, 0, 1)
		d.verify(t, a.api, 0, 1)
		m.disconnect()
		status := func() int {
			req, _ := http.NewRequest("GET", a.url+d.path(0), nil)
			req.Header.Set("Authorization", "Bearer "+d.token)
			res, e := a.client.Do(req)
			if e != nil {
				return 0
			}
			defer res.Body.Close()
			return res.StatusCode
		}
		eventually(t, 3*time.Second, func() bool { return status() == 503 })
		time.Sleep(300 * time.Millisecond)
		if status() != 503 {
			t.Fatal("served stale health sample")
		}
		m.cut.Store(false)
		eventually(t, 5*time.Second, func() bool { return status() == 200 })
		d.verify(t, a.api, 0, 1)
	})
	t.Run("both-directions", func(t *testing.T) {
		d := newTrial(t, 2)
		a, b := d.node(t, bin, "api", nil, nil), d.node(t, bin, "api", nil, nil)
		for i, pair := range [][2]api{{a.api, b.api}, {b.as(d.other), a.as(d.other)}} {
			d.verify(t, pair[1], i, 1)
			pair[0].check(t, d.path(i)+"/buildings", d.body(i), 200, &d.cities[i].order)
			d.verify(t, pair[1], i, 2)
			d.verify(t, pair[0], i, 2)
		}
		d.finish(t)
	})
	t.Run("workers-and-redelivery", func(t *testing.T) {
		d := newTrial(t, 2)
		a, b := d.node(t, bin, "api", nil, nil), d.node(t, bin, "api", nil, nil)
		w1, w2 := d.node(t, bin, "worker", nil, nil), d.node(t, bin, "worker", nil, nil)
		for _, w := range []*cacheNode{w1, w2} {
			w.set(t, "scan", `{"disabled":true}`)
		}
		for i := range 2 {
			o, e := d.build(t.Context(), i)
			must(t, e)
			d.cities[i].order = o
			d.verify(t, a.api, i, 2)
			d.verify(t, b.api, i, 2)
		}
		wake, e := json.Marshal(d.wake(t, 0))
		must(t, e)
		w1.arm(t, "event_tx")
		done := make(chan error, 1)
		go func() { _, e := w1.fault("wake-probe", string(wake)); done <- e }()
		w1.entered(t)
		w1.kill()
		if <-done == nil {
			t.Fatal("unexpected acknowledgement")
		}
		w2.set(t, "wake-probe", string(wake))
		d.verify(t, b.api, 0, 3)
		w2.set(t, "scan", `{"disabled":false}`)
		eventually(t, 6*time.Second, func() bool { return d.completed(t) == 2 })
		d.verify(t, a.api, 1, 3)
		d.reconcile(t)
	})
	t.Run("write-crashes", func(t *testing.T) {
		d := newTrial(t, 2)
		b := d.node(t, bin, "api", nil, nil)
		path := d.path(0) + "/buildings"
		for _, point := range []string{"city_before_invalidate", "city_invalidated", "command_tx"} {
			a := d.node(t, bin, "api", nil, nil)
			d.verify(t, b.api, 0, 1)
			a.arm(t, point)
			done := make(chan error, 1)
			go func() { _, e := a.post(path, d.body(0)); done <- e }()
			a.entered(t)
			a.kill()
			if <-done == nil {
				t.Fatal("unexpected response")
			}
			rev := int64(1)
			if point == "command_tx" {
				rev = 2
			}
			d.verify(t, b.api, 0, rev)
		}
		b.check(t, path, d.body(0), 200, &d.cities[0].order)
		b.as(d.other).check(t, d.path(1)+"/buildings", d.body(1), 200, &d.cities[1].order)
		d.finish(t)
	})
	t.Run("redis-partition-and-lost-replies", func(t *testing.T) {
		d := newTrial(t, 2)
		r := relay(t, d.server.Address)
		v, e := mysql.ParseDSN(d.dsn)
		must(t, e)
		m := relay(t, v.Addr)
		a, b := d.node(t, bin, "api", r, m), d.node(t, bin, "api", nil, nil)
		d.verify(t, b.api, 0, 1)
		path := d.path(0) + "/buildings"
		r.loseRedis.Store(true)
		a.check(t, path, d.body(0), 503, nil)
		if r.loseRedis.Load() {
			t.Fatal("invalidation acknowledgement not lost")
		}
		d.verify(t, b.api, 0, 1)
		m.loseCommit.Store(true)
		got, e := a.post(path, d.body(0))
		must(t, e)
		if m.loseCommit.Load() || got.Code == 200 {
			t.Fatal("COMMIT ambiguity not exercised")
		}
		d.verify(t, b.api, 0, 2)
		b.check(t, path, d.body(0), 200, &d.cities[0].order)
		r.disconnect()
		a.as(d.other).check(t, d.path(1)+"/buildings", d.body(1), 503, nil)
		d.verify(t, b.api, 1, 1)
		b.as(d.other).check(t, d.path(1)+"/buildings", d.body(1), 200, &d.cities[1].order)
		d.verify(t, a.api, 1, 2)
		d.finish(t)
	})
	t.Run("lost-builder-and-late-publish", func(t *testing.T) {
		d := newTrial(t, 2)
		b := d.node(t, bin, "api", nil, nil)
		for i, point := range []string{"city_claimed", "city_before_publish"} {
			a := d.node(t, bin, "api", nil, nil)
			a.arm(t, point)
			// Allow the first health sample and avoid intentionally crossing a UTC second.
			time.Sleep(80 * time.Millisecond)
			if time.Now().Nanosecond() > 850000000 {
				time.Sleep(170 * time.Millisecond)
			}
			done := make(chan error, 1)
			go func() {
				req, _ := http.NewRequest("GET", a.url+d.path(i), nil)
				token := d.token
				if i == 1 {
					token = d.other
				}
				req.Header.Set("Authorization", "Bearer "+token)
				res, e := a.client.Do(req)
				if e == nil {
					_, e = io.Copy(io.Discard, res.Body)
					res.Body.Close()
				}
				done <- e
			}()
			a.entered(t)
			if i == 0 {
				a.kill()
				<-done
				d.verify(t, b.api, i, 1)
				time.Sleep(1050 * time.Millisecond)
				d.verify(t, b.api, i, 1)
				b.check(t, d.path(i)+"/buildings", d.body(i), 200, &d.cities[i].order)
			} else {
				b.as(d.other).check(t, d.path(i)+"/buildings", d.body(i), 200, &d.cities[i].order)
				d.verify(t, b.api, i, 2)
				a.set(t, "release", "")
				must(t, <-done)
			}
			d.verify(t, b.api, i, 2)
		}
		d.finish(t)
	})
}
