package citycache

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// Guard is read under the world lock already used by game transactions.
type Guard struct{ Mode, Generation, RunID, Identity, Digest string }

const Columns = "w.cache_mode,w.cache_gen,w.redis_run_id,w.identity_revision,w.cache_binding"

func (g *Guard) Dest() []any { return []any{&g.Mode, &g.Generation, &g.RunID, &g.Identity, &g.Digest} }
func (g Guard) Matches(b Binding) bool {
	return g.Mode == "GUARDED" && g.Generation == b.Generation && g.RunID == b.RunID && g.Identity == b.Identity && g.Digest == b.Digest()
}
func Revision(id int64, published time.Time) string {
	return fmt.Sprintf("%d_%d", id, published.UnixMilli())
}

// Each activation uses a newly generated, never recycled 128-bit generation.
// A failed activation is retired with Disable, never by replaying OPEN.
func (c *Client) Enable(ctx context.Context, db *sql.DB, previous string) error {
	if !c.admin || previous == c.b.Generation {
		return ErrGuard
	}
	if err := c.transition(ctx, "prepare"); err != nil {
		return err
	}
	if err := c.switchMode(ctx, db, true, previous); err != nil {
		return err
	}
	return c.transition(ctx, "open")
}

func (c *Client) Disable(ctx context.Context, db *sql.DB) error {
	if err := c.transition(ctx, "close"); err != nil {
		return err
	}
	return c.switchMode(ctx, db, false, c.b.Generation)
}

// Supervisor is an independent authority that owns the dedicated Redis
// process and can attest permanent termination with no snapshot restoration.
// A failed PING, elapsed timeout or new run_id is never sufficient.
type Supervisor interface{ ConfirmRetired(runID string) error }

// Retire is only for a supervisor-controlled environment. Ordinary API,
// worker, and CLI configurations cannot provide this proof.
func (c *Client) Retire(ctx context.Context, db *sql.DB, owner Supervisor) error {
	if !c.admin || owner == nil || owner.ConfirmRetired(c.b.RunID) != nil {
		return ErrGuard
	}
	err := c.switchMode(ctx, db, false, c.b.Generation)
	slog.Info("city cache retirement", "world", c.b.World, "generation", c.b.Generation, "process", c.b.RunID, "confirmed", err == nil)
	return err
}

// Never infer isolation from timeouts. A lost primary requires independent
// fencing and an audited maintenance operation, not an automatic fallback.
func (c *Client) switchMode(ctx context.Context, db *sql.DB, on bool, previous string) error {
	if !c.admin {
		return ErrGuard
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	b := c.b
	var g Guard
	var rule int64
	var published time.Time
	err = tx.QueryRowContext(ctx, "SELECT "+Columns+",w.ruleset_id,r.published_at FROM game_world w JOIN cfg_ruleset r ON r.id=w.ruleset_id AND r.code='mist-economy-v1' AND r.status=1 WHERE w.id=? FOR UPDATE OF w", b.World).Scan(append(g.Dest(), &rule, &published)...)
	if err != nil {
		return err
	}
	if g.Generation != previous {
		return ErrGuard
	}
	var res sql.Result
	if on {
		if g.Mode != "DB_ONLY" || b.Rule != Revision(rule, published) {
			return ErrGuard
		}
		res, err = tx.ExecContext(ctx, `UPDATE game_world SET cache_mode='GUARDED',cache_gen=?,redis_run_id=?,identity_revision=?,cache_binding=? WHERE id=? AND cache_mode='DB_ONLY' AND cache_gen=?`, b.Generation, b.RunID, b.Identity, b.Digest(), b.World, previous)
	} else {
		if g.Mode == "DB_ONLY" && g.Digest == b.Digest() {
			return nil
		}
		if !g.Matches(b) {
			return ErrGuard
		}
		res, err = tx.ExecContext(ctx, `UPDATE game_world SET cache_mode='DB_ONLY' WHERE id=? AND cache_mode='GUARDED' AND cache_gen=?`, b.World, previous)
	}
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if n != 1 || err != nil {
		return errors.Join(ErrGuard, err)
	}
	return tx.Commit()
}
