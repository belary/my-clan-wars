package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

type marchReturnResult struct {
	Troop    int64        `json:"troop_id,string"`
	Quantity int64        `json:"quantity,string"`
	Received models.Goods `json:"received"`
	Overflow models.Goods `json:"overflow"`
	At       time.Time    `json:"returned_at"`
}

// The immutable report is checked against deterministic inputs, not against a
// fresh defender (whose city may have changed since the original battle).
func verifyMarchReport(ctx context.Context, tx *sql.Tx, src citystate.State, source int64, e event, m marchAuthority) error {
	var attacker, defender, losses, loot, log []byte
	var winner int
	err := tx.QueryRowContext(ctx, `SELECT b.attacker_snapshot,b.defender_snapshot,b.casualties,b.loot,b.combat_log,b.result
 FROM battle_report b JOIN army_march m ON m.id=b.march_id AND m.world_id=b.world_id AND m.source_city_id=b.attacker_city_id AND m.world_player_id=b.attacker_id AND m.arrival_at=b.battle_at
 LEFT JOIN city dest ON dest.id=b.defender_city_id AND dest.id=m.target_city_id AND dest.world_id=b.world_id AND dest.world_player_id=b.defender_id
 WHERE b.march_id=? AND b.world_id=? AND b.attacker_city_id=? AND b.attacker_id=? AND b.ruleset_id=? AND b.random_seed=0 AND b.battle_at=?
 AND ((b.report_type=3 AND m.march_type=3 AND (dest.id IS NOT NULL OR (m.target_city_id IS NULL AND b.defender_city_id IS NULL AND b.defender_id IS NULL)))
 OR (b.report_type=m.march_type AND m.march_type IN (1,2) AND dest.id IS NOT NULL)
 OR (b.report_type=? AND m.march_type=? AND m.target_city_id IS NULL AND b.defender_city_id IS NULL AND b.defender_id IS NULL))`,
		e.Subject, src.World, source, src.Member, src.Rule, m.Arrival, campReportType, campMarchType).Scan(&attacker, &defender, &losses, &loot, &log, &winner)
	if err != nil {
		return err
	}
	var a battleAttackerSnapshot
	var d battleDefenderSnapshot
	var result, combatLog mistBattleResult
	var taken models.Goods
	for _, v := range []struct {
		raw []byte
		out any
	}{{attacker, &a}, {losses, &result}, {loot, &taken}, {log, &combatLog}} {
		if err = decode(v.raw, v.out); err != nil {
			return err
		}
	}
	if m.Scout {
		var intel ScoutIntel
		if err = decode(defender, &intel); err != nil {
			return err
		}
		if a.Terms != m.Terms || a.Quantity != 1 || winner != scoutSuccess || result != (mistBattleResult{Winner: scoutSuccess}) || result != combatLog || taken != (models.Goods{}) || intel.X != m.X || intel.Y != m.Y || !intel.ReturnAt.Equal(e.Due) || intel.CampCode != m.Terms.Camp.Code {
			return fmt.Errorf("invalid scout report")
		}
		return nil
	}
	if m.Terms.Camp.Code != "" {
		var camp campDefinition
		if err = decode(defender, &camp); err != nil {
			return err
		}
		if camp != m.Terms.Camp {
			return fmt.Errorf("camp report differs from departure terms")
		}
		d.Troop.Quantity, d.Defense, d.Stock = camp.Quantity, camp.Defense, camp.Loot
	} else if err = decode(defender, &d); err != nil {
		return err
	}
	if a.Terms != m.Terms || a.Quantity != m.Initial || d.Troop.Quantity < 0 || d.Protection < 0 {
		return fmt.Errorf("invalid battle snapshot")
	}
	var expected mistBattleResult
	if m.Terms.Camp.Code != "" {
		expected, err = a.Terms.resolveBattle(a.Quantity, d.Troop.Quantity, d.Defense, d.Wall)
	} else {
		var groups []battleDefenderTroop
		expected, groups, err = d.resolve(a.Terms, a.Quantity)
		if err == nil && len(d.Troops) > 0 && !slices.Equal(groups, d.Troops) {
			return fmt.Errorf("defender losses differ from snapshot")
		}
	}
	if err != nil {
		return err
	}
	if expected != result || result != combatLog || winner != result.Winner || m.Initial-result.AttackerLoss != m.Quantity || taken != m.Loot {
		return fmt.Errorf("battle result differs from authority")
	}
	var expectedLoot models.Goods
	if winner == 1 {
		expectedLoot, err = m.Terms.allocateLoot(d.Stock, d.Protection, m.Quantity)
		if err != nil {
			return err
		}
	}
	if taken != expectedLoot {
		return fmt.Errorf("battle loot differs from snapshot")
	}
	return nil
}

func (s *GameService) completeMarchReturn(ctx context.Context, tx *sql.Tx, worldID, city int64, w world, e event, now time.Time) error {
	if w.Code != MistRuleset || city <= 0 || e.Type != 4 || e.SubjectType != 2 || e.Priority != 30 || now.Before(e.Due) {
		return fmt.Errorf("invalid return event")
	}
	src := w.State
	if err := verifiedMarchCity(ctx, tx, city, src); err != nil {
		return err
	}
	m, err := loadActiveMarch(ctx, tx, src, city, e, 1)
	if err != nil {
		return err
	}
	if m.Terms.Mode == modeGather {
		cargo, err := m.gatherCargo()
		if err != nil || cargo != m.Loot {
			return fmt.Errorf("gather cargo differs from departure terms")
		}
	} else if err = verifyMarchReport(ctx, tx, src, city, e, m); err != nil {
		return err
	}
	settled, err := src.Economy.At(e.Due)
	if err != nil {
		return err
	}
	returned, err := returnMistLoot(src.Economy, e.Due, m.Loot)
	if err != nil {
		return err
	}
	if err = models.MistLedger(ctx, tx, worldID, city, 2, e.ID, 1, 1, src.Economy.Balance, settled.Balance, e.Due); err != nil {
		return err
	}
	if err = models.MistLedger(ctx, tx, worldID, city, 2, e.ID, 2, 4, settled.Balance, returned.Stock.Balance, e.Due); err != nil {
		return err
	}
	var atHome int64
	for _, g := range src.Garrison {
		if g.Troop == m.Terms.Troop {
			atHome = g.Quantity
		}
	}
	quantity, err := mistMarchSum(atHome, m.Quantity)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO city_troop(city_id,troop_type_id,quantity) VALUES(?,?,?) ON DUPLICATE KEY UPDATE quantity=?`, city, m.Terms.Troop, quantity, quantity); err != nil {
		return err
	}
	raw, err := json.Marshal(marchReturnResult{m.Terms.Troop, m.Quantity, returned.Received, returned.Overflow, e.Due})
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE march_troop SET quantity=0 WHERE march_id=? AND troop_type_id=?`, e.Subject, m.Terms.Troop); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE army_march SET status=2,completed_at=?,return_result=?,loot_wood=0,loot_clay=0,loot_iron=0,loot_crop=0 WHERE id=?`, e.Due, raw, e.Subject); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE world_event SET status=1,processed_at=?,retry_after=NULL,last_error='' WHERE id=?", now, e.ID); err != nil {
		return err
	}
	state, err := citystate.Derive(ctx, tx, city, returned.Stock)
	if err != nil {
		return err
	}
	state.Revision = src.Revision
	if state.Economy.Rate != src.Economy.Rate {
		return fmt.Errorf("return changed live troop upkeep")
	}
	return state.Save(ctx, tx, city, false)
}
