package services

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

type BattleSummary struct {
	Raid     bool   `json:"raid,omitempty"`
	CampName string `json:"camp_name,omitempty"`
	Unread   int64  `json:"unread,string"`
	ReportID int64  `json:"report_id,string,omitempty"`
	Role     string `json:"role,omitempty"`
	Winner   int    `json:"winner,omitempty"`
}

// Resolve the city owner before counting. Only the most recent unread report
// needs a lookup, and battle details stay behind the private reports API.
func (s *GameService) BattleNotifications(ctx context.Context, t MarchTarget) (BattleSummary, error) {
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	var out BattleSummary
	const query = `SELECT a.unread, COALESCE(r.id,0), COALESCE(r.result,0),
 CASE WHEN r.attacker_id=a.member_id THEN 'attacker' WHEN r.defender_id=a.member_id THEN 'defender' ELSE '' END,
 IF(r.report_type=4,r.defender_snapshot->>'$.name',''),
 COALESCE(r.attacker_snapshot->>'$.terms.mode','')='raid'
 FROM (SELECT wp.id AS member_id, COUNT(n.report_id) AS unread, MAX(n.report_id) AS latest
 FROM city c ` + cityRelations + `
 LEFT JOIN battle_notification n ON n.world_player_id=wp.id AND (n.city_id=c.id OR c.is_capital AND EXISTS(SELECT 1 FROM city lost WHERE lost.id=n.city_id AND lost.world_id=c.world_id AND lost.world_player_id<>wp.id)) AND n.read_at IS NULL` +
		cityOwnerFilter + ` GROUP BY wp.id) a LEFT JOIN battle_report r ON r.id=a.latest`
	err := s.DB.QueryRowContext(ctx, query, t.City, t.World, t.Player).Scan(&out.Unread, &out.ReportID, &out.Winner, &out.Role, &out.CampName, &out.Raid)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrPrivateMissing
	}
	return out, err
}

// Acknowledge only reports actually displayed, never a whole time range.
// Missing or previously read IDs have no effect and reveal no other player's data.
func (s *GameService) ReadBattleNotifications(ctx context.Context, t MarchTarget, ids []int64) error {
	if len(ids) == 0 || len(ids) > 50 {
		return ErrInvalid
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	member, _, err := authorize(ctx, tx, t.World, t.Player, t.City)
	if errors.Is(err, ErrForbidden) {
		return ErrPrivateMissing
	}
	if err != nil {
		return err
	}
	args := []any{member, t.City, t.City, t.World, member}
	for _, id := range ids {
		if id <= 0 {
			return ErrInvalid
		}
		args = append(args, id)
	}
	query := `UPDATE battle_notification SET read_at=UTC_TIMESTAMP(3)
 WHERE world_player_id=? AND (city_id=? OR EXISTS(SELECT 1 FROM city home JOIN city lost ON lost.id=battle_notification.city_id AND lost.world_id=home.world_id AND lost.world_player_id<>home.world_player_id WHERE home.id=? AND home.world_id=? AND home.world_player_id=? AND home.is_capital)) AND read_at IS NULL AND report_id IN (?` + strings.Repeat(",?", len(ids)-1) + ")"
	if _, err = tx.ExecContext(ctx, query, args...); err != nil {
		return err
	}
	return tx.Commit()
}
