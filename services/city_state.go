package services

import (
	"context"
	"database/sql"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/internal/sqlstats"
	"my-clan-wars/models"
)

// One statement gives both the original authorization chain and a consistent
// view of inventory, sites, construction and the world-wide event boundary.
const stateReadSQL = "SELECT UTC_TIMESTAMP(6)," + stateFields
const stateFields = `
 (SELECT due_at FROM world_event WHERE world_id=? AND city_id=0 AND status IN (0,2) ORDER BY due_at,priority,id LIMIT 1),
 ` + citystate.Columns + ` FROM city c ` + cityRelations + `
 JOIN cfg_ruleset r ON r.id=w.ruleset_id AND r.code=? AND r.status=1
 JOIN city_mist_stock s ON s.city_id=c.id AND s.world_id=w.id AND s.world_player_id=wp.id
 AND s.player_id=p.id AND s.faction_id=f.id AND s.ruleset_id=r.id AND s.ruleset_published_at=r.published_at` + cityOwnerFilter

func (s *GameService) readCityState(ctx context.Context, world, player, city int64) (models.City, error) {
	var ref time.Time
	var due sql.NullTime
	var row citystate.Record
	out := models.City{ID: city}
	dest := append([]any{&ref, &due}, row.Dest()...)
	query := stateReadSQL
	var gameAt time.Time
	var speed int
	if s.PlayWorld != 0 {
		if s.PlayWorld != world {
			return out, ErrForbidden
		}
		query = "SELECT UTC_TIMESTAMP(6),(SELECT " + playInstant + " FROM dev_play_clock WHERE world_id=w.id),(SELECT rate FROM dev_play_clock WHERE world_id=w.id)," + stateFields
		dest = append([]any{&ref, &gameAt, &speed}, dest[1:]...)
	}
	start := s.Now()
	if err := s.DB.QueryRowContext(sqlstats.Stage(ctx, "city_state"), query, world, MistRuleset, city, world, player).Scan(dest...); err != nil {
		return out, err
	}
	if s.CheckUTC == nil {
		ref = start
	} else if s.CheckUTC(start, ref, s.Now()) != nil {
		return out, ErrClock
	}
	if err := row.Decode(); err != nil {
		return out, err
	}
	if speed != 0 {
		ref = gameAt
	}
	result, err := projectState(city, row.State, due, ref)
	result.PlaySpeed = speed
	return result, err
}

func projectState(city int64, row citystate.State, due sql.NullTime, ref time.Time) (models.City, error) {
	out := models.City{ID: city}
	if row.Due.Valid && (!due.Valid || row.Due.Time.Before(due.Time)) {
		due = row.Due
	}
	out.WorldPlayerID = row.Member
	out.ReadRevision = row.Revision
	out.EstimatedAt = ref.UTC().Truncate(time.Second)
	out.Projection = &models.Projection{}
	if due.Valid {
		out.Projection.NextEvent = &due.Time
		if !due.Time.After(out.EstimatedAt) {
			out.EstimatedAt = due.Time
			out.PendingEvents = true
		}
	}
	current, err := row.Economy.At(out.EstimatedAt)
	if err != nil {
		return out, err
	}
	out.Economy = &current
	out.Governance = row.Governance.View()
	out.Projection.Carry = current.Carry
	out.ActiveTraining, out.Garrison, out.TroopReserved = row.Training, row.Garrison, row.Reserved()
	out.ActiveMarch = row.March
	out.TroopUpkeep, err = row.Upkeep()
	if err != nil {
		return out, err
	}
	out.ActiveOrder = row.Active
	out.Buildings = make([]models.Building, len(row.Buildings))
	for i, b := range row.Buildings {
		out.Buildings[i] = b.Building
	}
	return out, nil
}
