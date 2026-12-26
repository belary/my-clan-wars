//go:build hc03

package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHO03Guard(t *testing.T) {
	hcGate(t)
	a := newArena(t, 3, "low", false)
	s, w, c := a.s, a.world, a.target.City
	s.Observer = nil
	s.DB.SetMaxOpenConns(1)
	base := t.Context()
	reset := func(t *testing.T) event {
		a.restore(t)
		a.clock.Store(a.due.Unix())
		_, err := s.processScopedHead(base, w, c, 0, 0, "catchup")
		var stale *pairedHead
		if !errors.As(err, &stale) {
			t.Fatal(err)
		}
		_, err = s.processHead(base, w, c, 0, "scan")
		hcMust(t, err)
		return stale.event
	}
	build := func(ctx context.Context, name string) error {
		_, err := s.Build(ctx, w, a.target.Player, c, SiteCommand{2, "crop", 2}, name)
		return err
	}
	for _, mode := range []string{"holder-exits", "changed-head", "read-failure"} {
		t.Run(mode, func(t *testing.T) {
			stale := reset(t)
			ctx := WithHCYield(t.Context(), 5, "guard", &HCRecord{})
			_, err := s.marchPrerequisite(ctx, w, stale, "catchup", 0)
			hcMust(t, err)
			q := ctx.Value(yieldKey{}).(*yieldState)
			q.onWait = func() {
				if s.DB.Stats().InUse != 0 {
					t.Fatal("retained connection")
				}
				switch mode {
				case "changed-head":
					_, err := s.processHead(base, w, c, 0, "scan")
					hcMust(t, err)
				case "holder-exits":
					tx, err := s.DB.BeginTx(base, nil)
					hcMust(t, err)
					defer tx.Rollback()
					if _, _, _, err = lockMistPair(base, tx, w, c, stale.Peer); err != nil {
						t.Fatal(err)
					}
				case "read-failure":
					exec(t, s.DB, "RENAME TABLE world_event TO ho03_hidden")
					t.Cleanup(func() { exec(t, s.DB, "RENAME TABLE ho03_hidden TO world_event") })
				}
			}
			err = build(ctx, "guard-probe")
			if q.waits != 1 || s.DB.Stats().InUse != 0 {
				t.Fatal(q.waits, err)
			}
			if mode == "read-failure" {
				if err == nil || errors.Is(err, ErrSite) {
					t.Fatal(err)
				}
				return
			}
			if !errors.Is(err, ErrSite) {
				t.Fatal(err)
			}
			expected := "yield_active"
			if mode == "changed-head" {
				expected = "yield_done"
			}
			if got := q.record.Points[2].Name; got != expected {
				t.Fatal(got)
			}
			hcCompare(t, a.ref[1], a.snapshot(t, 0))
		})
	}
	t.Run("cancel", func(t *testing.T) {
		stale := reset(t)
		const n = 8
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		ready := make(chan struct{}, n)
		results := make(chan error, n)
		// Pause at the start of the wait, so all requests must have returned
		// the same single connection before clients can disconnect together.
		clients := make(chan error, n)
		srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			req := WithHCYield(r.Context(), 20, "cancel", &HCRecord{})
			q := req.Value(yieldKey{}).(*yieldState)
			q.onWait = func() {
				ready <- struct{}{}
				select {
				case <-req.Done():
				case <-ctx.Done():
				}
			}
			_, err := s.marchPrerequisite(req, w, stale, "catchup", 0)
			if err == nil {
				err = build(req, r.URL.Path[1:])
			}
			results <- err
		}))
		defer srv.Close()
		defer cancel()
		for i := range n {
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/cancel-%d", srv.URL, i), nil)
			hcMust(t, err)
			go func() {
				res, err := srv.Client().Do(req)
				if res != nil {
					res.Body.Close()
				}
				clients <- err
			}()
		}
		for range n {
			select {
			case <-ready:
			case err := <-results:
				t.Fatalf("early exit %v", err)
			case <-ctx.Done():
				t.Fatal("cancel barrier timed out")
			}
		}
		if s.DB.Stats().InUse != 0 {
			t.Error("pool still busy")
		}
		hcMust(t, s.DB.PingContext(ctx))
		cancel()
		for range n {
			if err := <-clients; !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
			if err := <-results; !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		}
		if scalar(t, s.DB, "SELECT COUNT(*) FROM battle_report") != 1 {
			t.Fatal("advanced during cancellation")
		}
	})
	t.Run("limits", func(t *testing.T) {
		stale := reset(t)
		_, err := s.processScopedHead(base, w, c, 0, 0, "catchup")
		var pair *pairedHead
		if !errors.As(err, &pair) {
			t.Fatal(err)
		}
		ctx := WithHCYield(base, 5, "limits", &HCRecord{})
		q := ctx.Value(yieldKey{}).(*yieldState)
		check := func(ctx context.Context, e event) {
			done, err := s.yieldCompleted(ctx, w, c, e, a.due)
			if done || err != nil {
				t.Fatal(done, err)
			}
		}
		e := pair.event
		check(ctx, e)
		noteDuplicate(ctx, w, stale, "scan")
		check(ctx, e)
		noteDuplicate(ctx, w+1, stale, "catchup")
		check(ctx, e)
		for _, change := range []func(*event){
			func(x *event) { x.Global = true },
			func(x *event) { x.City++ },
			func(x *event) { x.ID = stale.ID },
			func(x *event) { x.Status = 2 },
			func(x *event) { x.Type = 1 },
			func(x *event) { x.Retry = sql.NullTime{Valid: true, Time: a.due.Add(time.Hour)} },
			func(x *event) { x.Due = a.due.Add(time.Hour) },
		} {
			x := e
			change(&x)
			noteDuplicate(ctx, w, stale, "catchup")
			check(ctx, x)
			check(ctx, e)
		}
		noteDuplicate(ctx, w, stale, "catchup")
		short, cancel := context.WithTimeout(ctx, 2*time.Millisecond)
		defer cancel()
		check(short, e)
		q.spent = 79 * time.Millisecond
		noteDuplicate(ctx, w, stale, "catchup")
		check(ctx, e)
		if q.waits != 0 {
			t.Fatal(q.waits)
		}
		q.spent = 0
		for range 6 {
			noteDuplicate(ctx, w, stale, "catchup")
			check(ctx, e)
		}
		if q.waits != 4 || len(q.record.Points) != 12 {
			t.Fatal(q.waits)
		}
	})
}
