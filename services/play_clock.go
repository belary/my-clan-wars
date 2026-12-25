package services

import (
	"context"
	"errors"
	"time"
)

// The optional development clock belongs to one isolated world. Wall time
// remains authoritative for health checks, connections and request timeouts.
const playInstant = "TIMESTAMPADD(MICROSECOND,TIMESTAMPDIFF(MICROSECOND,real_at,UTC_TIMESTAMP(6))*CAST(rate AS SIGNED),game_at)"

func (s *GameService) ConfigurePlayClock(ctx context.Context, local bool) error {
	var exists bool
	if err := s.DB.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='dev_play_clock')").Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return nil
	}
	if !local {
		return errors.New("play clock requires a single local development server without a broker")
	}
	var world int64
	err := s.DB.QueryRowContext(ctx, `SELECT w.id FROM game_world w JOIN dev_play_clock pc ON pc.world_id=w.id
 JOIN cfg_ruleset r ON r.id=w.ruleset_id WHERE r.code=? AND w.cache_mode='DB_ONLY' AND w.speed_multiplier=1
 AND w.end_at IS NULL AND pc.rate IN (1,2,5,10,30,60) AND pc.real_at<=UTC_TIMESTAMP(6)
 AND (SELECT COUNT(*) FROM game_world)=1 AND (SELECT COUNT(*) FROM dev_play_clock)=1`, MistRuleset).Scan(&world)
	if err != nil {
		return err
	}
	s.PlayWorld = world
	return nil
}

func validPlaySpeed(rate int) bool {
	switch rate {
	case 1, 2, 5, 10, 30, 60:
		return true
	}
	return false
}

func (s *GameService) SetPlaySpeed(ctx context.Context, t TrainingTarget, rate int) error {
	if s.PlayWorld == 0 || t.World != s.PlayWorld || t.check() != nil || !validPlaySpeed(rate) {
		return ErrInvalid
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	// Wait for writers on the previous timeline before sampling the pivot.
	if err = tx.QueryRowContext(ctx, "SELECT id FROM game_world WHERE id=? AND status=1 AND cache_mode='DB_ONLY' FOR UPDATE", t.World).Scan(&id); err != nil {
		return err
	}
	if _, _, err = authorize(ctx, tx, t.World, t.Player, t.City); err != nil {
		return err
	}
	if _, err = s.businessTime(ctx, tx); err != nil {
		return err
	}
	// MySQL evaluates all UTC_TIMESTAMP calls in this statement at the same instant.
	// Use the old rate and anchors before replacing them. Never rewrite event times.
	res, err := tx.ExecContext(ctx, "UPDATE dev_play_clock SET game_at="+playInstant+",real_at=UTC_TIMESTAMP(6),rate=? WHERE world_id=? AND real_at<=UTC_TIMESTAMP(6)", rate, t.World)
	if err != nil {
		return err
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return ErrClock
	}
	return tx.Commit()
}

func (s *GameService) scanTime(ctx context.Context) (time.Time, error) {
	if s.PlayWorld == 0 {
		return s.now(), nil
	}
	var at time.Time
	err := s.DB.QueryRowContext(ctx, "SELECT "+playInstant+" FROM dev_play_clock WHERE world_id=?", s.PlayWorld).Scan(&at)
	return at, err
}
