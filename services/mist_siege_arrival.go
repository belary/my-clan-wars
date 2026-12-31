package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

// The original march owner remains the authority for troop rules and receipts.
func displacedMarchSource(ctx context.Context, tx *sql.Tx, source citystate.State, e event) (citystate.State, error) {
	if source.March.Find(e.Subject) != nil {
		return source, nil
	}
	err := tx.QueryRowContext(ctx, `SELECT wp.id,wp.player_id,wp.faction_id
 FROM army_march m JOIN world_player wp ON wp.id=m.world_player_id AND wp.world_id=m.world_id AND wp.ruleset_id=?
 WHERE m.id=? AND m.world_id=? AND m.source_city_id=? AND m.status=0 AND m.return_city_id IS NOT NULL`,
		source.Rule, e.Subject, source.World, e.Peer).Scan(&source.Member, &source.Player, &source.Faction)
	return source, err
}

func marchWithdrawal(ctx context.Context, tx *sql.Tx, e event, src, dst citystate.State, m marchAuthority) (string, error) {
	if m.ReturnCity != m.SourceCity {
		return "source_occupied", nil
	}
	if m.TargetOccupation != m.Terms.TargetOccupation {
		return "target_occupied", nil
	}
	if src.Member == dst.Member {
		return "", fmt.Errorf("march target belongs to attacker")
	}
	if m.Terms.Mode != modeSiege {
		return "", nil
	}
	if err := requireSeasonArrival(ctx, tx, src.World, e.Due); err != nil {
		if errors.Is(err, ErrSeasonClosed) {
			return "siege_unavailable", nil
		}
		return "", err
	}
	err := siegeEligibility(ctx, tx, MarchTarget{src.World, src.Player, e.Peer}, src.Member, e.City, e.Due)
	if err == nil {
		_, err = marchProtection(ctx, tx, src.World, src.Member, e.Peer, e.City, e.Due, false)
	}
	if errors.Is(err, ErrSiegeProtected) || errors.Is(err, ErrMarchProtected) || errors.Is(err, ErrForbidden) ||
		errors.Is(err, ErrConflict) || errors.Is(err, ErrMarchTarget) || errors.Is(err, ErrMarchCooldown) || errors.Is(err, ErrPrerequisite) {
		return "siege_unavailable", nil
	}
	return "", err
}

func (s *GameService) withdrawMarch(ctx context.Context, tx *sql.Tx, w world, e event, src, dst citystate.State, m marchAuthority, reason string, now time.Time) error {
	ret, err := saveMarchCargo(ctx, tx, e, src.World, m.ReturnCity, m, m.Quantity, models.Goods{})
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE army_march SET no_battle_reason=? WHERE id=?", reason, e.Subject); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE world_event SET status=1,processed_at=?,retry_after=NULL,last_error='' WHERE id=?", now, e.ID); err != nil {
		return err
	}
	if m.ReturnCity == m.SourceCity {
		src.March = src.March.AfterArrival(e.Subject, m.Quantity, ret.Time)
	} else if err = s.refreshWithdrawalHome(ctx, tx, w, src.World, m.ReturnCity); err != nil {
		return err
	}
	if err = src.Save(ctx, tx, e.Peer, false); err != nil {
		return err
	}
	return dst.Save(ctx, tx, e.City, false)
}

// The exclusive world lock covers the changed return queue. Refresh its
// projection without advancing the capital's inventory time.
func (s *GameService) refreshWithdrawalHome(ctx context.Context, tx *sql.Tx, w world, worldID, capital int64) error {
	home, err := lockMistCity(ctx, tx, w, worldID, capital)
	if err != nil {
		return err
	}
	if err = home.Save(ctx, tx, capital, false); err != nil {
		return err
	}
	return s.invalidateCity(ctx, w.Guard, worldID, capital)
}

func (s *GameService) occupyMistCity(ctx context.Context, tx *sql.Tx, w world, e event, src, dst citystate.State, a, d models.MistEconomy) error {
	var report, capital int64
	if err := tx.QueryRowContext(ctx, "SELECT id FROM battle_report WHERE world_id=? AND march_id=? AND result=1", src.World, e.Subject).Scan(&report); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, "SELECT id FROM city WHERE world_id=? AND world_player_id=? AND is_capital AND status=1", src.World, dst.Member).Scan(&capital); err != nil {
		return err
	}
	if dst.Training != nil {
		if err := siegeWriteOne(ctx, tx, "UPDATE game_order SET status=2,completed_at=? WHERE id=? AND world_id=? AND city_id=? AND status=0 AND finish_at>?",
			e.Due, dst.Training.ID, src.World, e.City, e.Due); err != nil {
			return err
		}
		if err := siegeWriteOne(ctx, tx, `UPDATE world_event SET status=1,processed_at=?,retry_after=NULL,last_error='source_occupied'
   WHERE world_id=? AND city_id=? AND event_type=2 AND subject_type=1 AND subject_id=? AND status=0 AND due_at>?`,
			e.Due, src.World, e.City, dst.Training.ID, e.Due); err != nil {
			return err
		}
	}

	// Return events already published under the old city need a new wake.
	result, err := tx.ExecContext(ctx, `UPDATE world_event ev JOIN army_march m ON m.id=ev.subject_id AND m.world_id=ev.world_id
 SET ev.city_id=?,ev.publish_after=UTC_TIMESTAMP(3),ev.published_at=NULL,ev.publish_attempts=ev.publish_attempts+1
 WHERE ev.world_id=? AND ev.city_id=? AND ev.event_type=4 AND ev.subject_type=2 AND ev.status IN (0,2)
 AND m.world_player_id=? AND m.active_source_city_id=? AND m.status=1 AND ev.due_at=m.return_at`,
		capital, src.World, e.City, dst.Member, e.City)
	if err != nil {
		return err
	}
	moved, err := result.RowsAffected()
	if err != nil {
		return err
	}
	var returning int64
	for _, m := range dst.March.All() {
		if m.Status == 1 {
			returning++
		}
	}
	if moved != returning {
		return fmt.Errorf("missing return event during occupation")
	}
	result, err = tx.ExecContext(ctx, `UPDATE army_march SET return_city_id=? WHERE world_id=? AND world_player_id=? AND active_source_city_id=?`,
		capital, src.World, dst.Member, e.City)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != int64(len(dst.March.All())) {
		return fmt.Errorf("missing march during occupation")
	}
	if moved > 0 {
		if err = s.refreshWithdrawalHome(ctx, tx, w, src.World, capital); err != nil {
			return err
		}
	}

	if err = changeStrategicBeneficiary(ctx, tx, src.World, e.City, src.Member, e.Due); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE mist_market_offer SET status=2,closed_at=?,close_reason='occupation'
 WHERE world_id=? AND seller_city_id=? AND status=0`, e.Due, src.World, e.City); err != nil {
		return err
	}
	if err = siegeWriteOne(ctx, tx, `UPDATE city SET world_player_id=?,occupation_report_id=?
 WHERE id=? AND world_id=? AND world_player_id=? AND NOT is_capital`, src.Member, report, e.City, src.World, dst.Member); err != nil {
		return err
	}
	if err = siegeWriteOne(ctx, tx, `UPDATE city_mist_stock
 SET world_player_id=?,player_id=?,faction_id=?,governance_mode='none',governance_version=0,governance_effective_at=NULL
 WHERE city_id=? AND world_id=? AND world_player_id=?`, src.Member, src.Player, src.Faction, e.City, src.World, dst.Member); err != nil {
		return err
	}

	for _, city := range []struct {
		id      int64
		economy models.MistEconomy
		rev     int64
	}{{e.Peer, a, src.Revision}, {e.City, d, dst.Revision}} {
		state, err := citystate.Derive(ctx, tx, city.id, city.economy)
		if err != nil {
			return err
		}
		state.Revision = city.rev
		if err = state.Save(ctx, tx, city.id, false); err != nil {
			return err
		}
	}
	return nil
}

func siegeWriteOne(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("occupation authority changed")
	}
	return nil
}

func displacedReturnQuantity(ctx context.Context, tx *sql.Tx, city int64, src citystate.State, m marchAuthority) (int64, error) {
	crop, err := trainingCrop(ctx, tx, src, city)
	if err != nil {
		return 0, err
	}
	available, err := crop.available()
	if errors.Is(err, ErrCrop) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return min(m.Quantity, available/m.Terms.Upkeep), nil
}
