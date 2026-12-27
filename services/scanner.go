package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// Cursors are hints local to a worker. Restarts may rediscover queues.
// A world queue is always serial, even with multiple city scan slots.
type Scanner struct {
	Burst, Dynamic        bool
	game                  *GameService
	page, events, workers int
	legacy, cities        scanCursor
}

type scanCursor struct {
	mu    sync.Mutex
	after QueueID
	wake  time.Time
}

func NewScanner(game *GameService, page, events, workers int) *Scanner {
	return &Scanner{game: game, page: max(1, page), events: max(1, events), workers: max(1, workers)}
}

func (s *GameService) defaultScanner() *Scanner {
	s.scanOnce.Do(func() { s.scanner = NewScanner(s, 64, 64, 2) })
	return s.scanner
}

func (s *GameService) Tick(ctx context.Context) error {
	scanner := s.defaultScanner()
	return errors.Join(scanner.Legacy(ctx), scanner.Cities(ctx))
}

func (s *GameService) TickLegacy(ctx context.Context) error { return s.defaultScanner().Legacy(ctx) }

func (s *Scanner) Legacy(ctx context.Context) error {
	return s.scan(ctx, &s.legacy, "e.city_id=0", 1, nil)
}
func (s *Scanner) Cities(ctx context.Context) error {
	s.cities.mu.Lock()
	defer s.cities.mu.Unlock()
	start := time.Now()
	for page := 1; ; page++ {
		if IntakeStopped(ctx) {
			return ctx.Err()
		}
		if err := s.scanPage(ctx, &s.cities, "e.city_id>0", s.workers, nil); err != nil {
			return err
		}
		if !s.Continue(start, page, s.cities.after) {
			return nil
		}
	}
}

// Continue limits admissions, never the duration of a running transaction.
// A full page has a nonzero cursor. A short or empty page wraps to zero.
func (s *Scanner) Continue(start time.Time, pages int, after QueueID) bool {
	return s.Burst && pages < 3 && after.City > 0 && time.Since(start) < 2*time.Second
}

// CityPage stages a shared cursor independently of the local fallback cursor.
// The caller may publish it only after this page and its lease checks succeed.
func (s *Scanner) CityPage(ctx context.Context, after QueueID, admit func() error) (QueueID, error) {
	cursor, _, err := s.CityPageWithWake(ctx, after, admit)
	return cursor, err
}

// CityPageWithWake also returns a scheduling hint from committed battles.
// It never authorizes settlement and is ignored on page or receipt failure.
func (s *Scanner) CityPageWithWake(ctx context.Context, after QueueID, admit func() error) (QueueID, time.Time, error) {
	page := scanCursor{after: after}
	if err := s.scan(ctx, &page, "e.city_id>0", s.workers, admit); err != nil {
		return after, time.Time{}, err
	}
	return page.after, page.wake, nil
}

func (s *Scanner) scan(ctx context.Context, c *scanCursor, scope string, slots int, admit func() error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return s.scanPage(ctx, c, scope, slots, admit)
}
func (s *Scanner) scanPage(ctx context.Context, c *scanCursor, scope string, slots int, admit func() error) error {
	route := s.game.ActorOwner != "" && scope == "e.city_id>0"
	fields, joins := "e.world_id,e.city_id", ""
	var args []any
	if route {
		fields += ",COALESCE(af.owner<>? AND af.lease_until>UTC_TIMESTAMP(6),FALSE)"
		joins = " LEFT JOIN city_actor_fence af ON af.world_id=e.world_id AND af.city_id=e.city_id "
		args = append(args, s.game.ActorOwner)
	}
	query := "SELECT DISTINCT " + fields + " FROM world_event e JOIN game_world w ON w.id=e.world_id" + joins + " WHERE w.status=1 AND e.status=0 AND e.due_at<=? AND " + scope +
		" AND (e.world_id>? OR (e.world_id=? AND e.city_id>?)) ORDER BY e.world_id,e.city_id LIMIT ?"
	now, err := s.game.scanTime(ctx)
	if err != nil {
		return err
	}
	args = append(args, now, c.after.World, c.after.World, c.after.City, s.page)
	ids, foreign, err := s.game.discover(ctx, query, route, args...)
	if err != nil {
		return err
	}
	var next QueueID
	if len(ids) == s.page {
		next = ids[len(ids)-1]
	}
	failures := make([]error, len(ids))
	var wakes []time.Time
	if (s.Burst && admit != nil) || route {
		wakes = make([]time.Time, len(ids))
	}
	var group sync.WaitGroup
	var nextCity atomic.Int64
	for i := range min(slots, len(ids)) {
		group.Go(func() {
			for index := i; !IntakeStopped(ctx); index += slots {
				// The shared counter assigns an entire queue visit to one slot.
				// Never enqueue a second visit while a hot city is still executing.
				if s.Dynamic && slots > 1 {
					index = int(nextCity.Add(1) - 1)
				}
				if index >= len(ids) {
					return
				}
				id := ids[index]
				if foreign[id] {
					s.game.count("actor_route_foreign")
					if wakes != nil {
						wakes[index] = time.Now().Add(actorLease)
					}
					continue
				}
				visit := &scanVisit{admit: admit}
				visitCtx := context.WithValue(ctx, scanVisitKey{}, visit)
				for range min(s.events, s.game.MaxCatchup) {
					if IntakeStopped(ctx) {
						return
					}
					if admit != nil {
						if err := admit(); err != nil {
							failures[index] = err
							return
						}
					}
					done, e := s.game.processHead(visitCtx, id.World, id.City, 0, "scan")
					if errors.Is(e, ErrActorBusy) {
						s.game.count("actor_route_busy")
						visit.wake = time.Now().Add(actorLease)
						break
					}
					if admit != nil && errors.Is(e, ErrBlocked) {
						s.game.count("scan_blocked")
						break
					}
					if e != nil {
						failures[index] = fmt.Errorf("world %d city %d: %w", id.World, id.City, e)
						break
					}
					if !done {
						break
					}
				}
				if wakes != nil {
					wakes[index] = visit.wake
				}
			}
		})
	}
	group.Wait()
	for _, at := range wakes {
		if !at.IsZero() && (c.wake.IsZero() || at.Before(c.wake)) {
			c.wake = at
		}
	}
	err = errors.Join(append(failures, ctx.Err())...)
	// Local cursors rotate past failed cities to avoid starving later pages.
	// CityPage discards its private cursor on error, before Redis acknowledgement.
	if !IntakeStopped(ctx) {
		c.after = next
	}
	return err
}

func (s *GameService) discover(ctx context.Context, query string, route bool, args ...any) ([]QueueID, map[QueueID]bool, error) {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	run := s.DB.QueryContext
	var conn *sql.Conn
	if s.Observer != nil {
		var err error
		conn, err = s.DB.Conn(ctx)
		if err != nil {
			return nil, nil, err
		}
		defer conn.Close()
		run = conn.QueryContext
	}
	rows, err := run(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var ids []QueueID
	foreign := make(map[QueueID]bool)
	for rows.Next() {
		var id QueueID
		dest := []any{&id.World, &id.City}
		var busy bool
		if route {
			dest = append(dest, &busy)
		}
		if err = rows.Scan(dest...); err != nil {
			return nil, nil, err
		}
		ids = append(ids, id)
		if busy {
			foreign[id] = true
		}
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	if s.Observer != nil {
		s.Observer.Scanned(ctx, conn, ids)
	}
	return ids, foreign, nil
}
