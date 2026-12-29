package citystate

import (
	"context"
	"database/sql"

	"fmt"
	"time"

	"my-clan-wars/models"
)

func (s State) validateMarch() error {
	var last int64
	for _, a := range s.March.All() {
		if a.ID <= last || a.Scout && a.Quantity != 1 {
			return fmt.Errorf("invalid march group")
		}
		last = a.ID
		if a.ID <= 0 || a.Troop <= 0 || a.Code == "" || a.Quantity <= 0 || a.Upkeep <= 0 ||
			a.Status < 0 || a.Status > 1 || a.Due.IsZero() || a.Due.Nanosecond() != 0 ||
			a.Due.Before(s.Economy.SettledAt) || !s.Due.Valid || s.Due.Time.After(a.Due) {
			return fmt.Errorf("invalid active march")
		}
	}
	return nil
}

func (s *State) deriveMarch(ctx context.Context, tx *sql.Tx, city int64) error {
	var a models.ActiveMarch
	var detail, dueEvent sql.NullInt64
	var due sql.NullTime
	var initial, count int64
	rows, err := tx.QueryContext(ctx, `SELECT m.id,m.is_scout,m.status,mt.troop_type_id,COALESCE(t.code,''),
 COALESCE(mt.quantity,0),COALESCE(mt.initial_quantity,0),COALESCE(t.upkeep_crop_per_hour,0),
 IF(m.status=0,m.arrival_at,m.return_at),e.id,
 (SELECT COUNT(*) FROM march_troop WHERE march_id=m.id)
 FROM army_march m
 LEFT JOIN command_request req ON req.id=m.command_request_id AND req.world_id=m.world_id
 AND req.world_player_id=m.world_player_id AND req.command_type=4 AND req.effective_at=m.departure_at
 LEFT JOIN city target ON target.id=m.target_city_id AND target.world_id=m.world_id
 AND target.tile_id=m.target_tile_id AND target.world_player_id<>m.world_player_id
 LEFT JOIN map_tile tile ON tile.id=m.target_tile_id AND tile.world_id=m.world_id
 LEFT JOIN march_troop mt ON mt.march_id=m.id
 LEFT JOIN cfg_troop t ON t.id=mt.troop_type_id AND t.ruleset_id=? AND t.faction_id=?
 LEFT JOIN world_event e ON e.world_id=m.world_id AND e.subject_id=m.id AND e.subject_type=2 AND e.status IN (0,2)
 AND ((m.status=0 AND e.event_type=3 AND e.city_id=m.target_city_id AND e.peer_city_id=m.source_city_id AND e.due_at=m.arrival_at)
 OR (m.status=0 AND e.event_type=5 AND m.march_type IN (3,5,6) AND e.city_id=m.source_city_id AND e.peer_city_id=0 AND e.due_at=m.arrival_at)
 OR (m.status=1 AND e.event_type=4 AND e.city_id=m.source_city_id AND e.peer_city_id=0 AND e.due_at=m.return_at))
 AND req.id IS NOT NULL AND m.world_player_id=?
 AND (m.march_type IN (1,2,3) AND target.id IS NOT NULL OR m.march_type IN (3,5) AND m.target_city_id IS NULL
 AND tile.resource_bonus->>'$.kind' IN ('wood','ore','clay','wheat','grain')
 AND JSON_TYPE(m.terms_snapshot->'$.camp')='OBJECT'
 OR m.march_type=6 AND m.target_city_id IS NULL AND tile.id IS NOT NULL
 AND m.terms_snapshot->>'$.mode'='gather' AND JSON_TYPE(m.terms_snapshot->'$.gather')='OBJECT')
 WHERE m.world_id=? AND m.active_source_city_id=? ORDER BY m.id`, s.Rule, s.Faction, s.Member, s.World, city)
	if err != nil {
		return err
	}
	defer rows.Close()
	var active []models.ActiveMarch
	for rows.Next() {
		if err = rows.Scan(&a.ID, &a.Scout, &a.Status, &detail, &a.Code, &a.Quantity, &initial, &a.Upkeep, &due, &dueEvent, &count); err != nil {
			return err
		}
		if !detail.Valid || !due.Valid || !dueEvent.Valid || count != 1 || a.Quantity <= 0 || a.Quantity > initial ||
			a.Status == 0 && a.Quantity != initial || a.Upkeep <= 0 || a.Code == "" {
			return fmt.Errorf("invalid march relationship")
		}
		a.Troop, a.Due = detail.Int64, due.Time.Truncate(time.Second)
		active = append(active, a)
	}
	s.March = models.Marches(active)
	return rows.Err()
}
