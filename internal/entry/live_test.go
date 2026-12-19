package entry

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

type access struct {
	Attempt, Upstream, Generation string
	Status                        int
	Seconds                       float64
}

func TestD6EntryLive(t *testing.T) {
	path := os.Getenv("SLG_D6_ENTRY_CONFIG")
	if path == "" {
		t.Skip("requires owned D6 entry and VM environment")
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Dir(c.Prefix)
	var f struct {
		World   int64
		Players []struct {
			City  int64
			Token string
		}
	}
	raw, err := os.ReadFile(c.Fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &f); err != nil || len(f.Players) < 2 {
		t.Fatal("invalid fixture")
	}
	cert, err := os.ReadFile(filepath.Join(c.Prefix, "tls/entry.crt"))
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(cert) {
		t.Fatal("invalid CA")
	}
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	control := &http.Client{Timeout: 9 * time.Second, Transport: &http.Transport{}}
	defer control.CloseIdleConnections()
	key, e := os.ReadFile(filepath.Join(c.Prefix, "control.key"))
	if e != nil {
		t.Fatal(e)
	}
	post := func(path string, b []byte) (*http.Response, error) {
		req, _ := http.NewRequest("POST", "http://"+c.ControlListen+path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+string(key))
		return control.Do(req)
	}
	unauth, e := control.Post("http://"+c.ControlListen+"/control", "application/json", strings.NewReader("{\"Node\":\"A\",\"Disabled\":true}"))
	if e != nil {
		t.Fatal(e)
	}
	unauth.Body.Close()
	if unauth.StatusCode != 404 {
		t.Fatal("unauthorized management request accepted")
	}
	gateway := "https://localhost:" + strings.Split(c.Listen, ":")[1]
	api := fmt.Sprintf("/api/v1/worlds/%d/cities/%d", f.World, f.Players[0].City)
	run := fmt.Sprintf("d6-%d", time.Now().UnixNano())
	sequence := 0
	results := []map[string]any{}
	call := func(method, path, body, phase string, auth bool) (int, []byte, string, time.Duration) {
		sequence++
		attempt := fmt.Sprintf("%s-%s-%d", run, phase, sequence)
		req, e := http.NewRequest(method, gateway+path, strings.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("X-D6-Attempt", attempt)
		if auth {
			req.Header.Set("Authorization", "Bearer "+f.Players[0].Token)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		start := time.Now()
		r, e := client.Do(req)
		if e != nil {
			return 0, nil, attempt, time.Since(start)
		}
		defer r.Body.Close()
		b, e := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if e != nil {
			t.Fatal(e)
		}
		return r.StatusCode, b, attempt, time.Since(start)
	}
	state := func() (string, map[string]Health) {
		r, e := control.Get("http://" + c.ControlListen + "/status")
		if e != nil {
			return "", nil
		}
		defer r.Body.Close()
		var s struct {
			Applied   string
			Confirmed bool
			Nodes     map[string]Health
		}
		_ = json.NewDecoder(r.Body).Decode(&s)
		if !s.Confirmed {
			return "?", s.Nodes
		}
		return s.Applied, s.Nodes
	}
	wait := func(want string) {
		until := time.Now().Add(12 * time.Second)
		for time.Now().Before(until) {
			s, _ := state()
			if s == want {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("route not confirmed: want %q", want)
	}
	manual := func(node string, disabled bool) error {
		b, _ := json.Marshal(map[string]any{"Node": node, "Disabled": disabled})
		r, e := post("/control", b)
		if e != nil {
			return e
		}
		defer r.Body.Close()
		if r.StatusCode != 204 {
			return fmt.Errorf("manual change status %d", r.StatusCode)
		}
		return nil
	}
	cleanupManual := func() { _ = manual("A", false); _ = manual("B", false) }
	t.Cleanup(cleanupManual)
	logs := func() map[string]access {
		b, e := os.ReadFile(filepath.Join(c.Prefix, "logs/access.jsonl"))
		if e != nil {
			t.Fatal(e)
		}
		if bytes.Contains(b, []byte(f.Players[0].Token)) || bytes.Contains(b, []byte("PRIVATE_QUERY_SENTINEL")) {
			t.Fatal("sensitive content leaked")
		}
		out := map[string]access{}
		for _, line := range bytes.Split(b, []byte("\n")) {
			var row access
			if json.Unmarshal(line, &row) == nil && strings.HasPrefix(row.Attempt, run) {
				out[row.Attempt] = row
			}
		}
		return out
	}
	checkWindow := func(phase, want string, duration time.Duration, count int) {
		var attempts []string
		var delays []time.Duration
		start := time.Now()
		for i := 0; (duration > 0 && time.Since(start) < duration) || (duration == 0 && i < count); i++ {
			code, _, attempt, delay := call("GET", api, "", phase, true)
			if code != 200 {
				t.Fatalf("%s unexpected HTTP %d", phase, code)
			}
			attempts = append(attempts, attempt)
			delays = append(delays, delay)
			if duration > 0 {
				time.Sleep(100 * time.Millisecond)
			}
		}
		time.Sleep(100 * time.Millisecond)
		rows := logs()
		distribution := map[string]int{}
		for _, attempt := range attempts {
			row, ok := rows[attempt]
			if !ok {
				t.Fatal("missing attempt in access log")
			}
			distribution[row.Upstream]++
			allowed := false
			for _, n := range c.Nodes {
				if strings.Contains(want, n.Name) && n.Address == row.Upstream {
					allowed = true
				}
			}
			if !allowed || strings.Contains(row.Upstream, ",") {
				t.Fatalf("misroute or retry in %s: %s", phase, row.Upstream)
			}
		}
		if want == "AB" && len(distribution) != 2 {
			t.Fatal("same client did not reach both nodes")
		}
		sort.Slice(delays, func(i, j int) bool { return delays[i] < delays[j] })
		report := map[string]any{"phase": phase, "requests": len(attempts), "upstreams": distribution, "p95_ms": delays[(len(delays)-1)*95/100].Milliseconds(), "p99_ms": delays[(len(delays)-1)*99/100].Milliseconds()}
		results = append(results, report)
		t.Log(report)
	}
	if e := manual("A", false); e != nil {
		t.Fatal(e)
	}
	if e := manual("B", false); e != nil {
		t.Fatal(e)
	}
	wait("AB")
	checkWindow("baseline", "AB", 0, 40)
	if code, _, _, _ := call("GET", api+"?debug=PRIVATE_QUERY_SENTINEL", "", "redaction", true); code != 400 {
		t.Fatal("deployment query guard changed")
	}
	for _, p := range []string{"/readyz", "/status", "/livez", "/internal/drain", "/play/", "/generation"} {
		code, _, _, _ := call("GET", p, "", "private", false)
		if code != 404 {
			t.Fatal("internal path exposed", p, code)
		}
	}
	if code, _, _, _ := call("GET", api, "", "auth", false); code != 401 {
		t.Fatal("unauthenticated request accepted")
	}
	body := "{\"slot\":2,\"code\":\"crop\",\"target_level\":1,\"request_id\":\"d6-vm-first\"}"
	for range 8 {
		code, b, _, _ := call("POST", api+"/buildings", body, "replay", true)
		var out struct{ Data struct{ ID string } }
		if code != 200 || json.Unmarshal(b, &out) != nil || out.Data.ID != "1" {
			t.Fatal("original request replay changed")
		}
	}
	if e := manual("A", true); e != nil {
		t.Fatal(e)
	}
	wait("B")
	checkWindow("manualA", "B", 0, 16)
	if e := manual("B", true); e != nil {
		t.Fatal(e)
	}
	wait("")
	if code, _, _, _ := call("POST", api+"/buildings", body, "allout", true); code != 503 {
		t.Fatal("all-out request did not fail closed")
	}
	if e := manual("A", false); e != nil {
		t.Fatal(e)
	}
	wait("A")
	// Persist B exclusion across an actual controller restart.
	ctrl := filepath.Join(work, "entry-controller.exe")
	r, e := post("/stop", []byte("{}"))
	if e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
	time.Sleep(300 * time.Millisecond)
	stdout, e := os.OpenFile(filepath.Join(c.Prefix, "restart.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command(ctrl, "-config", path, "-action", "watch")
	cmd.Dir = repo
	cmd.Stdout = stdout
	cmd.Stderr = stdout
	if e = cmd.Start(); e != nil {
		stdout.Close()
		t.Fatal(e)
	}
	go func() { _ = cmd.Wait(); _ = stdout.Close() }()
	_ = os.WriteFile(filepath.Join(c.Prefix, "controller.pid"), []byte(fmt.Sprint(cmd.Process.Pid)), 0600)
	wait("A")
	_, nodes := state()
	if !nodes["B"].Disabled {
		t.Fatal("manual exclusion lost across restart")
	}
	checkWindow("restartManual", "A", 0, 12)
	if e := manual("B", false); e != nil {
		t.Fatal(e)
	}
	wait("AB")
	if err := exec.Command(ctrl, "-config", path, "-action", "watch").Run(); err == nil {
		t.Fatal("second controller allowed")
	}
	// Real bad syntax must preserve the live file and working gateway.
	active := filepath.Join(c.Prefix, "nginx.conf")
	before, e := os.ReadFile(active)
	if e != nil {
		t.Fatal(e)
	}
	engine := NewEngine(c)
	if engine.Apply(t.Context(), "invalid_d6_directive;", false) == nil {
		t.Fatal("invalid syntax accepted")
	}
	after, e := os.ReadFile(active)
	if e != nil || !bytes.Equal(before, after) {
		t.Fatal("bad candidate changed active config")
	}
	checkWindow("badCandidate", "AB", 0, 12)
	ssh := func(command string) error {
		args := []string{"-i", filepath.Join(work, "ssh/id_ed25519"), "-o", "UserKnownHostsFile=" + filepath.Join(work, "ssh/known_hosts"), "-o", "StrictHostKeyChecking=yes", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "d6@172.20.178.134", command}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		return exec.CommandContext(ctx, "ssh", args...).Run()
	}
	restoreA := func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		command := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-File", filepath.Join(repo, "scripts/d6-vm-host-start.ps1"), "-Role", "api", "-ResumeExited")
		command.Dir = repo
		return command.Run()
	}
	for _, node := range []string{"B", "A"} {
		wait("AB")
		start := time.Now()
		if node == "B" {
			t.Cleanup(func() { _ = ssh("sudo systemctl start slg-api") })
			if e := ssh("sudo systemctl stop slg-api"); e != nil {
				t.Fatal(e)
			}
		} else {
			t.Cleanup(func() {
				s, _ := state()
				if !strings.Contains(s, "A") {
					_ = restoreA()
				}
			})
			b, e := os.ReadFile(filepath.Join(work, "host-api.json"))
			if e != nil {
				t.Fatal(e)
			}
			var r struct{ ControlToken string }
			if json.Unmarshal(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}), &r) != nil {
				t.Fatal("invalid host receipt")
			}
			req, _ := http.NewRequest("POST", "http://127.0.0.1:18081/internal/drain", nil)
			req.Header.Set("Authorization", "Bearer "+r.ControlToken)
			resp, e := control.Do(req)
			if e != nil {
				t.Fatal(e)
			}
			resp.Body.Close()
			if resp.StatusCode != 202 {
				t.Fatal("host drain failed")
			}
		}
		want := "A"
		if node == "A" {
			want = "B"
		}
		until := time.Now().Add(12 * time.Second)
		attempts, failures := 0, 0
		for time.Now().Before(until) {
			route, _ := state()
			if route == want {
				break
			}
			code, _, _, _ := call("GET", api, "", "transition"+node, true)
			attempts++
			if code != 200 {
				failures++
			}
			time.Sleep(100 * time.Millisecond)
		}
		wait(want)
		elapsed := time.Since(start)
		results = append(results, map[string]any{"phase": "remove" + node, "observed_ms": elapsed.Milliseconds(), "transition_attempts": attempts, "transition_errors": failures})
		checkWindow("removed"+node, want, 10*time.Second, 0)
		restoreStart := time.Now()
		if node == "B" {
			if e := ssh("sudo systemctl start slg-api"); e != nil {
				t.Fatal(e)
			}
		} else {
			if e := restoreA(); e != nil {
				t.Fatal(e)
			}
		}
		wait("AB")
		results = append(results, map[string]any{"phase": "restore" + node, "observed_ms": time.Since(restoreStart).Milliseconds()})
		checkWindow("restored"+node, "AB", 0, 16)
	}
	b, e := json.MarshalIndent(map[string]any{"run": run, "utc": time.Now().UTC(), "results": results}, "", "  ")
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(c.Prefix, "live-results.json"), b, 0600); e != nil {
		t.Fatal(e)
	}
	t.Log("all entry scenarios passed; failure-window errors are reported separately")
}
