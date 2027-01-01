package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

type marchReturnedTroop struct {
	Troop     int64  `json:"troop_id,string"`
	Code      string `json:"troop_code"`
	Survived  int64  `json:"survived,string"`
	Accepted  int64  `json:"quantity,string"`
	Disbanded int64  `json:"disbanded,string"`
}
type marchReturnResult struct {
	Troops    []marchReturnedTroop `json:"troops,omitempty"`
	Disbanded int64                `json:"disbanded,string,omitempty"`
	Troop     int64                `json:"troop_id,string"`
	Quantity  int64                `json:"quantity,string"`
	Received  models.Goods         `json:"received"`
	Overflow  models.Goods         `json:"overflow"`
	At        time.Time            `json:"returned_at"`
}

// The immutable report is checked against deterministic inputs, not against a
// fresh defender (whose city may have changed since the original battle).
func verifyMarchReport(ctx context.Context, tx *sql.Tx, src citystate.State, source int64, e event, m marchAuthority) error {
	var attacker, defender, losses, loot, log []byte
	var winner int
	var reinforcement sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT b.attacker_snapshot,b.defender_snapshot,b.casualties,b.loot,b.combat_log,b.result,b.reinforcement_id
 FROM battle_report b JOIN army_march m ON m.id=b.march_id AND m.world_id=b.world_id AND m.source_city_id=b.attacker_city_id AND m.world_player_id=b.attacker_id AND m.arrival_at=b.battle_at
 LEFT JOIN city dest ON dest.id=b.defender_city_id AND dest.id=m.target_city_id AND dest.world_id=b.world_id AND dest.tile_id=m.target_tile_id
 AND (dest.world_player_id=b.defender_id OR EXISTS(SELECT 1 FROM battle_report capture
  WHERE capture.world_id=b.world_id AND capture.defender_city_id=b.defender_city_id AND capture.defender_id=b.defender_id
  AND capture.battle_at>=b.battle_at AND capture.result=1 AND capture.attacker_snapshot->>'$.terms.mode'='siege'))
 WHERE b.march_id=? AND b.world_id=? AND b.attacker_city_id=? AND b.attacker_id=? AND b.ruleset_id=? AND b.random_seed=0 AND b.battle_at=?
 AND ((b.report_type=3 AND m.march_type=3 AND (dest.id IS NOT NULL OR (m.target_city_id IS NULL AND b.defender_city_id IS NULL AND b.defender_id IS NULL)))
 OR (b.report_type=m.march_type AND m.march_type IN (1,2) AND dest.id IS NOT NULL)
 OR (b.report_type=? AND m.march_type=? AND m.target_city_id IS NULL AND b.defender_city_id IS NULL AND b.defender_id IS NULL))`,
		e.Subject, src.World, m.SourceCity, src.Member, src.Rule, m.Arrival, campReportType, campMarchType).Scan(&attacker, &defender, &losses, &loot, &log, &winner, &reinforcement)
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
	}{{attacker, &a}, {losses, &result}, {loot, &taken}} {
		if err = decode(v.raw, v.out); err != nil {
			return err
		}
	}
	if m.Terms.Formula != mistBattleWeightedVersion {
		if err := decode(log, &combatLog); err != nil {
			return err
		}
	}
	if m.Scout {
		var intel ScoutIntel
		if err = decode(defender, &intel); err != nil {
			return err
		}
		if reinforcement.Valid || !reflect.DeepEqual(a.Terms, m.Terms) || a.Quantity != 1 || winner != scoutSuccess || result != (mistBattleResult{Winner: scoutSuccess}) || result != combatLog || taken != (models.Goods{}) || intel.X != m.X || intel.Y != m.Y || !intel.ReturnAt.Equal(e.Due) || intel.CampCode != m.Terms.Camp.Code {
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
	if reinforcement.Valid != (d.Aid != nil) || d.Aid != nil && d.Aid.Team != reinforcement.Int64 {
		return fmt.Errorf("reinforcement identity differs from snapshot")
	}
	if !reflect.DeepEqual(a.Terms, m.Terms) || a.Quantity != m.Initial || d.Troop.Quantity < 0 || d.Protection < 0 {
		return fmt.Errorf("invalid battle snapshot")
	}
	var expected mistBattleResult
	var weighted weightedBattleLog
	if m.Terms.Camp.Code != "" && m.Terms.Formula == mistBattleWeightedVersion {
		expected, weighted, err = a.Terms.resolveWeighted(a.Quantity, d.Troop.Quantity, a.Terms.CampDefense, d.Wall)
	} else if m.Terms.Camp.Code != "" {
		expected, err = a.Terms.resolveBattle(a.Quantity, d.Troop.Quantity, d.Defense, d.Wall)
	} else {
		var groups []battleDefenderTroop
		expected, groups, err = d.resolveWithLog(a.Terms, a.Quantity, &weighted)
		if err == nil && len(d.Troops) > 0 && !slices.Equal(groups, d.Troops) {
			return fmt.Errorf("defender losses differ from snapshot")
		}
		if err == nil && d.Aid != nil {
			loss, err := reinforcementLoss(*d.Aid, groups)
			if err != nil || loss != d.Aid.Loss {
				return fmt.Errorf("reinforcement losses differ from snapshot")
			}
		}
	}
	if err != nil {
		return err
	}
	if m.Terms.Formula == mistBattleWeightedVersion {
		var saved weightedBattleLog
		if err := decode(log, &saved); err != nil {
			return err
		}
		if saved != weighted {
			return fmt.Errorf("weighted combat log differs from snapshot")
		}
		combatLog = saved.mistBattleResult
		groups, err := m.attackerBattleTroops(result.AttackerLoss)
		if err != nil || !slices.Equal(groups, a.Troops) {
			return fmt.Errorf("attacker losses differ from snapshot")
		}
		for i, g := range groups {
			if g.Survived != m.Rows[i].Live {
				return fmt.Errorf("march survivor differs from report")
			}
		}
	}
	if expected != result || result != combatLog || winner != result.Winner || m.Initial-result.AttackerLoss != m.Quantity || taken != m.Loot {
		return fmt.Errorf("battle result differs from authority")
	}
	var expectedLoot models.Goods
	if winner == 1 && m.Terms.Mode != modeSiege {
		expectedLoot, err = m.allocateBattleLoot(d.Stock, d.Protection, m.Quantity)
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
	if m.NoBattle != "" {
		var reported bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM battle_report WHERE world_id=? AND march_id=?)", worldID, e.Subject).Scan(&reported); err != nil {
			return err
		}
		if reported || m.Quantity != m.Initial || m.Loot != (models.Goods{}) {
			return fmt.Errorf("invalid withdrawn march cargo")
		}
	} else if m.Terms.Mode == modeGather {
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
	result := marchReturnResult{Troop: m.Terms.Troop, Received: returned.Received, Overflow: returned.Overflow, At: e.Due}
	groups := m.liveRoster()
	if len(groups) == 0 {
		groups = []models.GarrisonTroop{{Troop: m.Terms.Troop, Code: m.Terms.Code, Quantity: m.Quantity, Upkeep: m.Terms.Upkeep}}
	}
	if len(m.Rows) > 0 && len(groups) == 2 && m.Terms.Troops[0].Class == 3 {
		groups[0], groups[1] = groups[1], groups[0]
	}
	var available int64
	if city != m.SourceCity {
		crop, err := trainingCrop(ctx, tx, src, city)
		if err != nil {
			return err
		}
		available, err = crop.available()
		if err != nil && !errors.Is(err, ErrCrop) {
			return err
		}
	}
	for _, g := range groups {
		var atHome int64
		for _, home := range src.Garrison {
			if home.Troop == g.Troop {
				atHome = home.Quantity
				break
			}
		}
		accepted := g.Quantity
		if city != m.SourceCity {
			accepted = min(accepted, available/g.Upkeep)
			available -= accepted * g.Upkeep
		}
		quantity, err := mistMarchSum(atHome, accepted)
		if err != nil {
			return err
		}
		if accepted > 0 {
			if _, err = tx.ExecContext(ctx, `INSERT INTO city_troop(city_id,troop_type_id,quantity) VALUES(?,?,?) ON DUPLICATE KEY UPDATE quantity=?`, city, g.Troop, quantity, quantity); err != nil {
				return err
			}
		}
		result.Quantity += accepted
		result.Disbanded += g.Quantity - accepted
		if len(m.Rows) != 0 {
			result.Troops = append(result.Troops, marchReturnedTroop{g.Troop, g.Code, g.Quantity, accepted, g.Quantity - accepted})
		}
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE march_troop SET quantity=0 WHERE march_id=?`, e.Subject); err != nil {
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
	if city == m.SourceCity && state.Economy.Rate != src.Economy.Rate {
		return fmt.Errorf("return changed live troop upkeep")
	}
	return state.Save(ctx, tx, city, false)
}
