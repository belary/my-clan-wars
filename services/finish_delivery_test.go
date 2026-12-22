package services

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestFinishInFlight(t *testing.T) {
	for _, mode := range []string{"confirmed", "failed", "superseded"} {
		t.Run(mode, func(t *testing.T) {
			f := paidFixture(t)
			target := f.finishTarget(t)
			db, ctx := f.s.DB, t.Context()
			offline := errors.New("offline")
			sent, err := f.s.PublishOne(ctx, func(ctx context.Context, w Wake, _ time.Time) error {
				if mode == "superseded" {
					exec(t, db, "UPDATE world_event SET publish_after=UTC_TIMESTAMP(3) WHERE id=?", w.Event)
					if sent, e := f.s.PublishOne(ctx, func(context.Context, Wake, time.Time) error { return offline }); !sent || !errors.Is(e, offline) {
						t.Fatal(sent, e)
					}
				}
				r, e := f.s.FinishNow(ctx, target, confirmed("in-flight"))
				if e != nil || r.Result != "paid" {
					t.Fatal(r, e)
				}
				if mode == "failed" {
					return offline
				}
				return nil
			})
			if !sent || mode == "failed" && !errors.Is(err, offline) || mode != "failed" && err != nil {
				t.Fatal(sent, err)
			}
			var attempts int
			var published bool
			if err = db.QueryRow("SELECT publish_attempts,published_at IS NOT NULL FROM world_event WHERE world_id=? AND status=1 AND subject_id=?", target.World, target.Order).Scan(&attempts, &published); err != nil {
				t.Fatal(err)
			}
			if published != (mode == "confirmed") || (attempts == 2) != (mode == "superseded") {
				t.Fatal(attempts, published)
			}
			exec(t, db, "UPDATE world_event SET publish_after=UTC_TIMESTAMP(3) WHERE world_id=?", target.World)
			if sent, e := f.s.PublishOne(ctx, func(context.Context, Wake, time.Time) error { t.Fatal("claimed completed event"); return nil }); sent || e != nil {
				t.Fatal(sent, e)
			}
			f.clock.Add(200)
			if e := f.s.Tick(ctx); e != nil {
				t.Fatal(e)
			}
			checkStoredCity(t, f, 3)
		})
	}
}
