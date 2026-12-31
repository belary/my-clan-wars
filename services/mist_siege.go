package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const siegeProtection = 2 * time.Hour

var ErrSiegeProtected = errors.New("occupation protection is active")

type SiegeObjective struct {
	ID             int64     `json:"city_id,string"`
	Name           string    `json:"name"`
	X              int       `json:"x"`
	Y              int       `json:"y"`
	Lord           string    `json:"lord"`
	Occupied       bool      `json:"owned"`
	ProtectedUntil time.Time `json:"protected_until"`
}

func siegeObjective(ctx context.Context, tx *sql.Tx, world, member int64) (*SiegeObjective, error) {
	return loadSiegeObjective(ctx, tx, world, member, 0)
}

func loadSiegeObjective(ctx context.Context, tx *sql.Tx, world, member, target int64) (*SiegeObjective, error) {
	var o SiegeObjective
	var since time.Time
	var validHistory bool
	err := tx.QueryRowContext(ctx, `SELECT c.id,c.name,t.x,t.y,wp.lord_name,wp.id=?,
 COALESCE(b.battle_at,s.arrival_at,c.created_at),c.occupation_report_id=0 OR b.id IS NOT NULL
 FROM city c
 JOIN world_player wp ON wp.id=c.world_player_id AND wp.world_id=c.world_id AND wp.status=1
 JOIN map_tile t ON t.id=c.tile_id AND t.world_id=c.world_id
 LEFT JOIN battle_report b ON b.id=c.occupation_report_id AND b.world_id=c.world_id AND b.defender_city_id=c.id AND b.result=1 AND b.attacker_id=c.world_player_id
 AND b.attacker_snapshot->>'$.terms.mode'='siege'
 LEFT JOIN mist_settlement s ON s.new_city_id=c.id AND s.world_id=c.world_id AND s.status=2
 WHERE c.world_id=? AND c.status=1 AND NOT c.is_capital AND (?=0 OR c.id=?)
 ORDER BY c.id LIMIT 1`, member, world, target, target).Scan(&o.ID, &o.Name, &o.X, &o.Y, &o.Lord, &o.Occupied, &since, &validHistory)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !validHistory {
		return nil, fmt.Errorf("invalid occupation record for city %d", o.ID)
	}
	o.ProtectedUntil = since.Truncate(time.Second).Add(siegeProtection)
	return &o, nil
}

func siegeOutbound(ctx context.Context, tx *sql.Tx, world, member int64) (bool, error) {
	var exists bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM army_march
 WHERE world_id=? AND world_player_id=? AND status=0 AND march_type=1
 AND terms_snapshot->>'$.mode'='siege')`, world, member).Scan(&exists)
	return exists, err
}

func siegeEligibility(ctx context.Context, tx *sql.Tx, t MarchTarget, member, target int64, at time.Time) error {
	var season, bound bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM mist_season WHERE world_id=?),
 EXISTS(SELECT 1 FROM mist_strategic_city WHERE world_id=? AND city_id=?)`, t.World, t.World, target).Scan(&season, &bound); err != nil {
		return err
	}
	if season && !bound {
		return ErrMarchTarget
	}
	var specific int64
	if season {
		specific = target
	}
	o, err := loadSiegeObjective(ctx, tx, t.World, member, specific)
	if err != nil {
		return err
	}
	if o == nil || o.ID != target || o.Occupied {
		return ErrMarchTarget
	}
	if at.Before(o.ProtectedUntil) {
		return ErrSiegeProtected
	}
	residence, branch, err := settlementRequirements(ctx, tx, TrainingTarget(t), member)
	if err != nil {
		return err
	}
	if !residence {
		return ErrPrerequisite
	}
	var settlement bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM mist_settlement WHERE world_id=? AND active_member_id=?)", t.World, member).Scan(&settlement); err != nil {
		return err
	}
	if branch || settlement {
		return ErrConflict
	}
	return nil
}

func siegeAdmission(ctx context.Context, tx *sql.Tx, t MarchTarget, member, target int64, at time.Time) error {
	if err := siegeEligibility(ctx, tx, t, member, target, at); err != nil {
		return err
	}
	pending, err := siegeOutbound(ctx, tx, t.World, member)
	if err != nil {
		return err
	}
	if pending {
		return ErrMarchPending
	}
	return nil
}

func storedMarchMode(mode string) string {
	if mode == modeAttack || mode == modeScout {
		return ""
	}
	return mode
}
