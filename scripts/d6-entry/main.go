// d6-entry controls only the isolated rehearsal Nginx prefix.
package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/subtle"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"flag"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"my-clan-wars/internal/entry"
)

type fixture struct {
	World   int64
	Players []struct {
		City  int64
		Token string
	}
}
type change struct {
	Node     string
	Disabled bool
}
type request struct {
	change
	Result chan error
}

func controlKey(c entry.Config, create bool) (string, error) {
	path := filepath.Join(c.Prefix, "control.key")
	b, e := os.ReadFile(path)
	if os.IsNotExist(e) && create {
		var key [32]byte
		if _, e = rand.Read(key[:]); e != nil {
			return "", e
		}
		b = []byte(fmt.Sprintf("%x", key))
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return "", err
		}
		_, e = f.Write(b)
		f.Close()
	}
	if e != nil {
		return "", e
	}
	if len(b) != 64 {
		return "", fmt.Errorf("invalid local control key")
	}
	return string(b), nil
}

func event(f *os.File, kind string, data any) {
	b, _ := json.Marshal(map[string]any{"utc": time.Now().UTC(), "event": kind, "data": data})
	_, _ = fmt.Fprintln(f, string(b))
}
func prepare(c entry.Config) error {
	for _, d := range []string{"logs", "tls", "temp"} {
		if e := os.MkdirAll(filepath.Join(c.Prefix, d), 0700); e != nil {
			return e
		}
	}
	cert := filepath.Join(c.Prefix, "tls/entry.crt")
	key := filepath.Join(c.Prefix, "tls/entry.key")
	if _, e := os.Stat(cert); e == nil {
		return fmt.Errorf("certificate already exists; preserve trust")
	}
	k, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		return e
	}
	serial, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if e != nil {
		return e
	}
	t := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "D6 local rehearsal"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(7 * 24 * time.Hour), DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, e := x509.CreateCertificate(rand.Reader, t, t, &k.PublicKey, k)
	if e != nil {
		return e
	}
	private, e := x509.MarshalECPrivateKey(k)
	if e != nil {
		return e
	}
	if e = os.WriteFile(key, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: private}), 0600); e != nil {
		return e
	}
	if e = os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); e != nil {
		return e
	}
	return entry.Atomic(filepath.Join(c.Prefix, "manual.json"), []byte("{}"))
}
func probe(ctx context.Context, c entry.Config, n entry.Node, f fixture) bool {
	call, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	get := func(path, token string, ready bool) bool {
		req, e := http.NewRequestWithContext(call, http.MethodGet, "http://"+n.Address+path, nil)
		if e != nil {
			return false
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		r, e := client.Do(req)
		if e != nil {
			return false
		}
		defer r.Body.Close()
		var body struct {
			Ready bool
			Code  int
		}
		if r.StatusCode != 200 || json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body) != nil {
			return false
		}
		if ready {
			return body.Ready
		}
		return body.Code == 200
	}
	return get("/readyz", "", true) && get(fmt.Sprintf("/api/v1/worlds/%d/cities/%d", f.World, f.Players[0].City), f.Players[0].Token, false)
}
func watch(ctx context.Context, c entry.Config) error {
	ctx, cancelWatch := context.WithCancel(ctx)
	defer cancelWatch()
	ln, e := net.Listen("tcp", c.ControlListen)
	if e != nil {
		return fmt.Errorf("single controller listener unavailable: %w", e)
	}
	defer ln.Close()
	key, e := controlKey(c, true)
	if e != nil {
		return e
	}
	var f fixture
	b, e := os.ReadFile(c.Fixture)
	if e != nil {
		return e
	}
	if e = json.Unmarshal(b, &f); e != nil || len(f.Players) == 0 {
		return fmt.Errorf("invalid rehearsal fixture")
	}
	manual := map[string]bool{}
	manualPath := filepath.Join(c.Prefix, "manual.json")
	b, e = os.ReadFile(manualPath)
	if e != nil {
		return e
	}
	if e = json.Unmarshal(b, &manual); e != nil {
		return fmt.Errorf("manual state malformed")
	}
	log, e := os.OpenFile(filepath.Join(c.Prefix, "logs/controller.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer log.Close()
	states := map[string]*entry.Health{}
	for _, n := range c.Nodes {
		states[n.Name] = &entry.Health{Disabled: manual[n.Name]}
	}
	eng := entry.NewEngine(c)
	applied := "?"
	lastError := ""
	var status atomic.Value
	status.Store([]byte("{}"))
	queue := make(chan request, 8)
	mux := http.NewServeMux()
	mux.HandleFunc("/stop", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		w.WriteHeader(202)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		cancelWatch()
	})
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(status.Load().([]byte))
	})
	mux.HandleFunc("/control", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		var x change
		if json.NewDecoder(io.LimitReader(r.Body, 2048)).Decode(&x) != nil || (x.Node != "A" && x.Node != "B") {
			w.WriteHeader(400)
			return
		}
		req := request{x, make(chan error, 1)}
		select {
		case queue <- req:
		case <-r.Context().Done():
			return
		}
		select {
		case err := <-req.Result:
			if err != nil {
				http.Error(w, "change not confirmed", 503)
				return
			}
			w.WriteHeader(204)
		case <-r.Context().Done():
		}
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: time.Second, ReadTimeout: 2 * time.Second, WriteTimeout: 10 * time.Second}
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && (len(r.Header.Values("Authorization")) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+key)) != 1) {
			http.NotFound(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
	go server.Serve(ln)
	defer server.Close()
	start := false
	if _, e = os.Stat(filepath.Join(c.Prefix, "logs/nginx.pid")); os.IsNotExist(e) {
		start = true
	}
	apply := func() error {
		var nodes []entry.Node
		names := ""
		for _, n := range c.Nodes {
			if states[n.Name].Included() {
				nodes = append(nodes, n)
				names += n.Name
			}
		}
		if names == applied && lastError == "" {
			return nil
		}
		revision := fmt.Sprintf("r%d", time.Now().UTC().UnixNano())
		event(log, "apply_begin", map[string]any{"nodes": names, "revision": revision})
		call, cancel := context.WithTimeout(ctx, 7*time.Second)
		defer cancel()
		if err := eng.Apply(call, entry.Render(c, nodes, revision), start); err != nil {
			lastError = err.Error()
			event(log, "apply_failed", map[string]any{"error": err.Error(), "nodes": names})
			return err
		}
		start = false
		lastError = ""
		applied = names
		event(log, "apply_confirmed", map[string]any{"nodes": names, "revision": revision})
		return nil
	}
	snapshot := func() {
		b, _ := json.Marshal(map[string]any{"utc": time.Now().UTC(), "nodes": states, "applied": applied, "confirmed": lastError == "", "last_error": lastError})
		status.Store(b)
	}
	if e = apply(); e != nil {
		return e
	}
	snapshot()
	event(log, "controller_started", nil)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			event(log, "controller_stopped", nil)
			return nil
		case req := <-queue:
			manual[req.Node] = req.Disabled
			b, _ := json.Marshal(manual)
			err := entry.Atomic(manualPath, b)
			if err == nil {
				states[req.Node].Disabled = req.Disabled
				event(log, "manual", req.change)
				err = apply()
			}
			snapshot()
			req.Result <- err
		case <-ticker.C:
			results := make(chan struct {
				name string
				ok   bool
			}, len(c.Nodes))
			for _, n := range c.Nodes {
				go func(n entry.Node) {
					results <- struct {
						name string
						ok   bool
					}{n.Name, probe(ctx, c, n, f)}
				}(n)
			}
			for range c.Nodes {
				x := <-results
				h := states[x.name]
				before := h.Ready
				h.Sample(x.ok)
				if before != h.Ready || !x.ok {
					event(log, "probe", map[string]any{"node": x.name, "ok": x.ok, "ready": h.Ready})
				}
			}
			_ = apply()
			snapshot()
		}
	}
}
func run() error {
	file := flag.String("config", "", "local config JSON")
	action := flag.String("action", "status", "init | watch | status | disable | enable")
	node := flag.String("node", "", "A or B")
	flag.Parse()
	c, e := entry.Load(*file)
	if e != nil {
		return e
	}
	switch *action {
	case "init":
		return prepare(c)
	case "watch":
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
		defer cancel()
		return watch(ctx, c)
	case "status":
		client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{}}
		r, e := client.Get("http://" + c.ControlListen + "/status")
		if e != nil {
			return e
		}
		defer r.Body.Close()
		_, e = io.Copy(os.Stdout, r.Body)
		return e
	case "stop":
		client := &http.Client{Timeout: 3 * time.Second}
		key, e := controlKey(c, false)
		if e != nil {
			return e
		}
		req, _ := http.NewRequest("POST", "http://"+c.ControlListen+"/stop", strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+key)
		r, e := client.Do(req)
		if e != nil {
			return e
		}
		defer r.Body.Close()
		if r.StatusCode != 202 {
			return fmt.Errorf("controller stop failed")
		}
		return nil
	case "disable", "enable":
		b, _ := json.Marshal(change{*node, *action == "disable"})
		client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{}}
		key, e := controlKey(c, false)
		if e != nil {
			return e
		}
		req, _ := http.NewRequest("POST", "http://"+c.ControlListen+"/control", strings.NewReader(string(b)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key)
		r, e := client.Do(req)
		if e != nil {
			return e
		}
		defer r.Body.Close()
		if r.StatusCode != 204 {
			return fmt.Errorf("manual change not confirmed: %d", r.StatusCode)
		}
		return nil
	}
	return fmt.Errorf("unknown action")
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
