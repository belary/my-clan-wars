package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"my-clan-wars/internal/citystate"
)

// The database issues the epoch. A Redis lease or local deadline can never
// authorize a write. Keep leases short so foreign owners can retry promptly.
var ErrActorBusy = fmt.Errorf("%w: actor lease busy or expired", ErrBacklog)

const actorLease = 750 * time.Millisecond
const actorRenewBefore = 100 * time.Millisecond

type fenceTicket struct {
	key   QueueID
	owner string
	epoch uint64
	until time.Time // conservative local renewal hint only
}
type fenceContextKey struct{}
type fencePolicy struct{ tickets []fenceTicket }

func (s *GameService) fencedContext(ctx context.Context, t *actorTurn) context.Context {
	if !s.FenceChecks && s.ActorOwner == "" {
		return ctx
	}
	p := fencePolicy{}
	if t != nil {
		p.tickets = t.tickets
	}
	return context.WithValue(ctx, fenceContextKey{}, p)
}

// Called after both local mailboxes are admitted but before any business
// lock. Cold/expired claims are all-or-nothing and ordered by city id.
func (s *GameService) acquireActorFences(ctx context.Context, t *actorTurn) error {
	if s.ActorOwner == "" {
		return nil
	}
	if s.DB == nil {
		return ErrUnavailable
	}
	start := time.Now()
	entries := append([]*cityActor(nil), t.actors...)
	sort.Slice(entries, func(i, j int) bool { return entries[i].key.City < entries[j].key.City })
	hot := true
	for _, a := range entries {
		if a.fence.owner != s.ActorOwner || !start.Add(actorRenewBefore).Before(a.fence.until) {
			hot = false
			break
		}
	}
	if hot {
		for _, a := range entries {
			t.tickets = append(t.tickets, a.fence)
		}
		return nil
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// One ordered locking read and one batched update for the pair. Claim
	// the exact observed generations; do not increment based on a second clock
	// sample that might cross the lease deadline between statements.
	ids := make([]string, 0, len(entries))
	args := []any{entries[0].key.World}
	for _, a := range entries {
		ids = append(ids, "?")
		args = append(args, a.key.City)
	}
	condition := "world_id=? AND city_id IN (" + strings.Join(ids, ",") + ")"
	rows, err := tx.QueryContext(ctx, "SELECT city_id,owner,epoch,lease_until>UTC_TIMESTAMP(6) FROM city_actor_fence WHERE "+condition+" ORDER BY city_id FOR UPDATE NOWAIT", args...)
	if err != nil {
		var dbErr *mysql.MySQLError
		if errors.As(err, &dbErr) && dbErr.Number == 3572 {
			return ErrActorBusy
		}
		return err
	}
	for rows.Next() {
		var city int64
		var owner string
		var epoch uint64
		var live bool
		if err = rows.Scan(&city, &owner, &epoch, &live); err != nil {
			rows.Close()
			return err
		}
		if live && owner != s.ActorOwner {
			rows.Close()
			return ErrActorBusy
		}
		if !live || owner != s.ActorOwner {
			epoch++
		}
		t.tickets = append(t.tickets, fenceTicket{QueueID{entries[0].key.World, city}, s.ActorOwner, epoch, start.Add(actorLease)})
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	if len(t.tickets) != len(entries) {
		return ErrForbidden
	}
	cases := make([]string, 0, len(entries))
	writeArgs := []any{s.ActorOwner}
	for _, f := range t.tickets {
		cases = append(cases, "WHEN ? THEN ?")
		writeArgs = append(writeArgs, f.key.City, f.epoch)
	}
	writeArgs = append(writeArgs, actorLease.Microseconds())
	writeArgs = append(writeArgs, args...)
	_, err = tx.ExecContext(ctx, "UPDATE city_actor_fence SET owner=?,epoch=CASE city_id "+strings.Join(cases, " ")+" ELSE epoch END,lease_until=TIMESTAMPADD(MICROSECOND,?,UTC_TIMESTAMP(6)) WHERE "+condition, writeArgs...)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	for _, a := range entries {
		for _, f := range t.tickets {
			if f.key == a.key {
				if a.fence.epoch != f.epoch || a.fence.owner != f.owner {
					// New generation must reload from MySQL, even if asset versions match.
					a.memory = citystate.Memory{}
					for i, v := range t.actors {
						if v == a {
							t.candidate[i] = citystate.Memory{}
						}
					}
				}
				a.fence = f
			}
		}
	}
	return nil
}

func checkActorFence(ctx context.Context, key QueueID, owner string, epoch uint64, live bool) error {
	p, ok := ctx.Value(fenceContextKey{}).(fencePolicy)
	if !ok {
		return nil
	}
	for _, f := range p.tickets {
		if f.key == key {
			if !live || owner != f.owner || epoch != f.epoch {
				return ErrActorBusy
			}
			return nil
		}
	}
	// A database-only path may run only without an active actor lease. Its
	// shared fence row lock blocks a concurrent claim until this tx finishes.
	if len(p.tickets) != 0 || live {
		return ErrActorBusy
	}
	return nil
}

// Holding shared fence rows prevents a takeover while this transaction is
// open. Recheck the DB clock immediately before commit, not the local TTL.
func checkActorCommit(ctx context.Context, tx *sql.Tx) error {
	p, ok := ctx.Value(fenceContextKey{}).(fencePolicy)
	if !ok || len(p.tickets) == 0 {
		return nil
	}
	conditions := make([]string, 0, len(p.tickets))
	args := make([]any, 0, len(p.tickets)*4)
	for _, f := range p.tickets {
		conditions = append(conditions, "(world_id=? AND city_id=? AND owner=? AND epoch=?)")
		args = append(args, f.key.World, f.key.City, f.owner, f.epoch)
	}
	var count int
	q := fmt.Sprintf("SELECT COUNT(*) FROM city_actor_fence WHERE lease_until>UTC_TIMESTAMP(6) AND (%s)", strings.Join(conditions, " OR "))
	if err := tx.QueryRowContext(ctx, q, args...).Scan(&count); err != nil {
		return err
	}
	if count != len(p.tickets) {
		return ErrActorBusy
	}
	return nil
}

// Yield only our exact generation. This is advisory cleanup; expiry remains
// the recovery path if the process or DB connection goes away.
func (s *GameService) releaseActorTickets(ctx context.Context, t *actorTurn) {
	if t == nil || s.ActorOwner == "" {
		return
	}
	for _, a := range t.actors {
		f := a.fence
		if f.owner != s.ActorOwner || f.epoch == 0 {
			continue
		}
		_, _ = s.DB.ExecContext(ctx, "UPDATE city_actor_fence SET lease_until=UTC_TIMESTAMP(6) WHERE world_id=? AND city_id=? AND owner=? AND epoch=?", f.key.World, f.key.City, f.owner, f.epoch)
		a.fence = fenceTicket{}
	}
}
