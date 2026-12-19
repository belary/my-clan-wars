// Package entry manages the isolated D6 Nginx entry configuration.
package entry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Node struct{ Name, Address string }
type Config struct {
	Prefix, Nginx, Listen, VersionListen, ControlListen, Fixture string
	Nodes                                                        []Node
}
type Health struct {
	Good, Bad       int
	Ready, Disabled bool
}

func (h *Health) Sample(ok bool) {
	if ok {
		h.Good++
		h.Bad = 0
		if h.Good >= 3 {
			h.Ready = true
		}
	} else {
		h.Bad++
		h.Good = 0
		if h.Bad >= 2 {
			h.Ready = false
		}
	}
}
func (h Health) Included() bool { return h.Ready && !h.Disabled }
func Load(path string) (Config, error) {
	var c Config
	b, e := os.ReadFile(path)
	if e != nil {
		return c, e
	}
	if e = json.Unmarshal(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}), &c); e != nil {
		return c, e
	}
	if !filepath.IsAbs(c.Prefix) || !filepath.IsAbs(c.Nginx) || len(c.Nodes) != 2 {
		return c, errors.New("invalid entry paths or nodes")
	}
	seen := map[string]bool{}
	for _, n := range c.Nodes {
		if a, err := netip.ParseAddrPort(n.Address); err != nil || a.Port() == 0 {
			return c, errors.New("invalid upstream address")
		}
		if (n.Name != "A" && n.Name != "B") || seen[n.Name] {
			return c, errors.New("invalid or duplicate node")
		}
		seen[n.Name] = true
		host, _, e := net.SplitHostPort(n.Address)
		if e != nil {
			return c, e
		}
		ip := net.ParseIP(host)
		if ip == nil || (!ip.IsLoopback() && !ip.IsPrivate()) {
			return c, errors.New("nodes require private or loopback IP")
		}
	}
	for _, a := range []string{c.Listen, c.VersionListen, c.ControlListen} {
		if p, err := netip.ParseAddrPort(a); err != nil || p.Port() == 0 {
			return c, errors.New("invalid listener address")
		}
		host, _, e := net.SplitHostPort(a)
		if e != nil || !net.ParseIP(host).IsLoopback() {
			return c, errors.New("entry listeners must be loopback")
		}
	}
	if c.Listen == c.VersionListen || c.Listen == c.ControlListen || c.VersionListen == c.ControlListen {
		return c, errors.New("listeners must differ")
	}
	return c, nil
}
func Render(c Config, nodes []Node, revision string) string {
	var upstream string
	if len(nodes) > 0 {
		upstream = "upstream slg_api {\n"
		for _, n := range nodes {
			upstream += fmt.Sprintf("server %s max_fails=0;\n", n.Address)
		}
		upstream += "}\n"
	}
	location := "return 503;"
	if len(nodes) > 0 {
		location = "proxy_pass http://slg_api; proxy_next_upstream off; proxy_connect_timeout 1s; proxy_read_timeout 25s; proxy_set_header Host $host; proxy_set_header X-Forwarded-Proto https; proxy_set_header X-Forwarded-For $remote_addr;"
	}
	return fmt.Sprintf("worker_processes 1;\nworker_shutdown_timeout 30s;\npid logs/nginx.pid;\nerror_log logs/error.log warn;\nevents {worker_connections 512;}\nhttp {\nserver_tokens off;\nkeepalive_timeout 0;\nmap $http_x_d6_attempt $attempt { default \"\"; \"~^[A-Za-z0-9_-]{1,64}$\" $http_x_d6_attempt; }\nlog_format d6 escape=json '{\"at\":\"$time_iso8601\",\"attempt\":\"$attempt\",\"upstream\":\"$upstream_addr\",\"status\":$status,\"seconds\":$request_time,\"upstream_status\":\"$upstream_status\",\"generation\":\"%s\"}';\naccess_log logs/access.jsonl d6;\n%s\nserver {listen %s ssl; server_name localhost; ssl_certificate tls/entry.crt; ssl_certificate_key tls/entry.key; ssl_protocols TLSv1.2 TLSv1.3; client_max_body_size 16k; location /api/v1/ {%s} location / {return 404;} }\nserver {listen %s; access_log off; location = /generation {return 200 '%s';} location / {return 404;} }\n}\n", revision, upstream, c.Listen, location, c.VersionListen, revision)
}
func Atomic(path string, b []byte) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".entry-*")
	if e != nil {
		return e
	}
	name := f.Name()
	defer os.Remove(name)
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(name, path)
}

type Engine struct {
	C      Config
	Run    func(context.Context, ...string) error
	Verify func(context.Context, string) error
	Last   []byte
}

func NewEngine(c Config) *Engine {
	e := &Engine{C: c}
	e.Run = func(ctx context.Context, args ...string) error {
		if len(args) == 2 && args[0] == "-c" {
			cmd := exec.Command(c.Nginx, append([]string{"-p", filepath.ToSlash(c.Prefix) + "/"}, args...)...)
			cmd.Dir = c.Prefix
			log, err := os.OpenFile(filepath.Join(c.Prefix, "logs/launcher.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			cmd.Stdout = log
			cmd.Stderr = log
			if err = cmd.Start(); err != nil {
				log.Close()
				return err
			}
			go func() { _ = cmd.Wait(); _ = log.Close() }()
			return nil
		}
		cmd := exec.CommandContext(ctx, c.Nginx, append([]string{"-p", filepath.ToSlash(c.Prefix) + "/"}, args...)...)
		cmd.Dir = c.Prefix
		output, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("nginx command failed: %w (%s)", err, strings.TrimSpace(string(output)))
		}
		return nil
	}
	e.Verify = func(ctx context.Context, revision string) error {
		client := &http.Client{Timeout: 300 * time.Millisecond, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		defer client.CloseIdleConnections()
		for ctx.Err() == nil {
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+c.VersionListen+"/generation", nil)
			r, err := client.Do(req)
			if err == nil {
				body, _ := io.ReadAll(io.LimitReader(r.Body, 128))
				r.Body.Close()
				if r.StatusCode == 200 && string(body) == revision {
					return nil
				}
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(50 * time.Millisecond):
			}
		}
		return ctx.Err()
	}
	return e
}
func (e *Engine) Apply(ctx context.Context, text string, start bool) error {
	candidate := filepath.Join(e.C.Prefix, "candidate.conf")
	if err := Atomic(candidate, []byte(text)); err != nil {
		return err
	}
	if err := e.Run(ctx, "-t", "-c", "candidate.conf"); err != nil {
		return err
	}
	active := filepath.Join(e.C.Prefix, "nginx.conf")
	old, readErr := os.ReadFile(active)
	if readErr != nil && !os.IsNotExist(readErr) {
		return readErr
	}
	if err := Atomic(active, []byte(text)); err != nil {
		return err
	}
	rollback := func(cause error) error {
		if len(old) == 0 {
			return cause
		}
		if err := Atomic(active, old); err != nil {
			return errors.Join(cause, fmt.Errorf("rollback file failed: %w", err))
		}
		call, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		if err := e.Run(call, "-c", "nginx.conf", "-s", "reload"); err != nil {
			return errors.Join(cause, fmt.Errorf("rollback reload failed: %w", err))
		}
		marker := "location = /generation {return 200 '"
		if i := strings.Index(string(old), marker); i >= 0 {
			revision := strings.SplitN(string(old)[i+len(marker):], "'", 2)[0]
			if err := e.Verify(call, revision); err != nil {
				return errors.Join(cause, fmt.Errorf("rollback generation unconfirmed: %w", err))
			}
		}
		return cause
	}
	args := []string{"-c", "nginx.conf", "-s", "reload"}
	if start {
		args = []string{"-c", "nginx.conf"}
	}
	if err := e.Run(ctx, args...); err != nil {
		return rollback(err)
	}
	// Extract our revision from the rendered control server.
	marker := "location = /generation {return 200 '"
	i := strings.Index(text, marker)
	if i < 0 {
		return errors.New("missing generation")
	}
	revision := strings.SplitN(text[i+len(marker):], "'", 2)[0]
	verifyCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if err := e.Verify(verifyCtx, revision); err != nil {
		return rollback(fmt.Errorf("generation not observed: %w", err))
	}
	e.Last = bytes.Clone([]byte(text))
	return nil
}
