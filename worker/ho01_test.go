//go:build hc03

package worker

import (
	"encoding/json"
	"fmt"
	"my-clan-wars/internal/sqlstats"
	"my-clan-wars/services"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func runHOCommands(t *testing.T, c services.HCConfig, client *http.Client, base string, r *services.HCRecord) {
	defer func() {
		if err := os.WriteFile(filepath.Join(c.Dir, c.Role+".done"), nil, 0600); err != nil {
			t.Error(err)
		}
	}()
	var wg sync.WaitGroup
	for i, action := range c.Legal {
		if strings.HasSuffix(c.Trial, "2") && (i%2 == 0) != (c.Role == "api1") {
			continue
		}
		wg.Go(func() {
			actor := c.Actors[action.Actor]
			url := fmt.Sprintf("%s/api/v1/worlds/%d/cities/%d/%s", base, actor.World, actor.City, action.Path)
			call := func(phase, body string) (int, string, string) {
				method, path := "POST", url
				if body == "" {
					method = "GET"
					path += "/result?request_id=" + action.Request
				}
				req, err := http.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
				if err != nil {
					t.Error(err)
					return 0, "", ""
				}
				req.Header.Set("Authorization", "Bearer "+c.Tokens[action.Actor])
				req.Header.Set("X-HO-Operation", action.Kind+"/"+phase)
				req.Header.Set("Content-Type", "application/json")
				start := time.Now()
				res, err := client.Do(req)
				if err != nil {
					t.Error(err)
					return 0, "", ""
				}
				defer res.Body.Close()
				var out struct {
					Data json.RawMessage
					Code string `json:"error_code"`
				}
				if err = json.NewDecoder(res.Body).Decode(&out); err != nil {
					t.Error(err)
				}
				r.Duration(fmt.Sprintf("http/%s/%s/%d/%s", action.Kind, phase, res.StatusCode, out.Code), time.Since(start))
				return res.StatusCode, out.Code, string(out.Data)
			}
			at := c.Start.Add(100 * time.Millisecond)
			time.Sleep(time.Until(at))
			r.Duration("lag/"+action.Kind, time.Since(at))
			status, code, id := call("first", action.Body)
			if status == 503 && code == "queue_backlog" {
				if !strings.HasPrefix(c.Trial, "retry") {
					return
				}
				time.Sleep(time.Until(c.Start.Add(5 * time.Second)))
				if action.Path != "buildings" {
					s, _, _ := call("check", "")
					if s != 404 {
						t.Errorf("unexpected original receipt %d", s)
						return
					}
				}
				status, code, id = call("retry", action.Body)
			}
			if status != 200 || id == "" || id == "null" {
				t.Errorf("%s %d %s", action.Kind, status, code)
				return
			}
			r.Duration("accepted/"+action.Kind, time.Since(at))
			if action.Path != "buildings" {
				if s, _, data := call("result", ""); s != 200 || data != id {
					t.Errorf("%s receipt mismatch", action.Kind)
				}
			}
			if s, _, data := call("replay", action.Body); s != 200 || data != id {
				t.Errorf("%s replay mismatch", action.Kind)
			}
			if s, reason, _ := call("conflict", action.Changed); s != 409 || reason != "request_id_conflict" {
				t.Errorf("%s changed %d %s", action.Kind, s, reason)
			}
		})
	}
	wg.Wait()
}

// Capture SQL counts without recording statements, credentials or arguments.
func hoSQL(next http.Handler, r *services.HCRecord) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx, stats := sqlstats.Start(req.Context())
		next.ServeHTTP(w, req.WithContext(ctx))
		r.Point("sql/"+req.Header.Get("X-HO-Operation"), int64(len(stats.Calls)))
	})
}
