package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

type marchAuthority struct {
	Rows                                     []marchTroopRow
	ReturnCity, SourceCity, TargetOccupation int64
	NoBattle                                 string
	Scout                                    bool
	Tile                                     int64
	X, Y                                     int
	Name                                     string
	Terms                                    marchSnapshot
	Initial, Quantity                        int64
	Departure, Arrival                       time.Time
	Returning                                sql.NullTime
	Loot                                     models.Goods
}

// All callers already hold the source city lock. The arrival also holds the
// destination lock; no caller may acquire a second city here.
func loadActiveMarch(ctx context.Context, tx *sql.Tx, src citystate.State, source int64, e event, status int) (marchAuthority, error) {
	var m marchAuthority
	var raw, receipt []byte
	var target, oldLoot, detailCount int64
	var kind int
	var capital bool
	var terrain, publishedFormula string
	var from, to mistMarchCity
	var expected marchSnapshot
	err := tx.QueryRowContext(ctx, `SELECT fs.x,fs.y,ts.x,ts.y,fp.player_id,COALESCE(tp.player_id,0),fp.ruleset_id,COALESCE(tp.ruleset_id,0),
 m.target_tile_id,COALESCE(dest.name,''),COALESCE(m.target_city_id,0),m.march_type,origin.is_capital,ts.resource_bonus->>'$.kind',m.departure_at,m.arrival_at,m.return_at,m.terms_snapshot,
 COALESCE(m.return_city_id,m.source_city_id),m.source_city_id,COALESCE(dest.occupation_report_id,0),m.no_battle_reason,
 mt.initial_quantity,mt.quantity,m.loot_wood,m.loot_clay,m.loot_iron,m.loot_crop,
 m.loot_stone+m.loot_food+m.loot_crystal,(SELECT COUNT(*) FROM march_troop WHERE march_id=m.id),
 req.result,r.combat_formula_version,COALESCE(req.result->>'$.terms.formula','mist-battle-v1'),r.published_at,t.id,t.code,t.attack,t.defense,CAST(t.speed_tiles_per_hour*1000 AS UNSIGNED),t.carry_capacity,t.upkeep_crop_per_hour
 FROM army_march m JOIN march_troop mt ON mt.march_id=m.id AND mt.troop_type_id=(SELECT MIN(first.troop_type_id) FROM march_troop first WHERE first.march_id=m.id)
 JOIN cfg_troop t ON t.id=mt.troop_type_id AND t.ruleset_id=? AND t.faction_id=?
 JOIN cfg_ruleset r ON r.id=t.ruleset_id AND r.status=1
 JOIN command_request req ON req.id=m.command_request_id AND req.world_id=m.world_id AND req.world_player_id=m.world_player_id AND req.command_type=4 AND req.effective_at=m.departure_at
 AND (m.march_type<>6 OR (req.result->>'$.terms.mode'='gather' AND req.result->>'$.terms.target_type'='resource'
 AND req.result->>'$.terms.resource_code'=m.terms_snapshot->>'$.gather.code'
 AND req.result->>'$.terms.quantity'=mt.initial_quantity))
 AND (COALESCE(req.result->>'$.terms.mode','')='raid')=(COALESCE(m.terms_snapshot->>'$.mode','')='raid')
 AND (COALESCE(req.result->>'$.terms.mode','')='siege')=(COALESCE(m.terms_snapshot->>'$.mode','')='siege')
 JOIN city origin ON origin.id=m.source_city_id AND origin.world_id=m.world_id
 JOIN map_tile fs ON fs.id=origin.tile_id AND fs.world_id=m.world_id
 JOIN map_tile ts ON ts.id=m.target_tile_id AND ts.world_id=m.world_id
 AND (m.march_type<>6 OR (req.result->>'$.terms.x'=ts.x AND req.result->>'$.terms.y'=ts.y))
 JOIN world_player fp ON fp.id=m.world_player_id AND fp.world_id=m.world_id
 AND (origin.world_player_id=fp.id OR m.return_city_id IS NOT NULL)
 JOIN city home ON home.id=COALESCE(m.return_city_id,m.source_city_id) AND home.world_id=m.world_id AND home.world_player_id=fp.id
 AND (m.return_city_id IS NULL OR home.is_capital)
 JOIN player source_player ON source_player.id=fp.player_id
 LEFT JOIN city dest ON dest.id=m.target_city_id AND dest.world_id=m.world_id AND dest.tile_id=m.target_tile_id
 LEFT JOIN world_player tp ON tp.id=dest.world_player_id AND tp.world_id=m.world_id
 LEFT JOIN player target_player ON target_player.id=tp.player_id
 WHERE m.id=? AND m.world_id=? AND m.world_player_id=? AND IF(?=0,m.source_city_id,home.id)=? AND (m.march_type IN (3,5,6) AND m.target_city_id IS NULL OR m.march_type IN (1,2,3) AND target_player.id IS NOT NULL) AND m.status=? AND m.completed_at IS NULL AND m.return_result IS NULL FOR UPDATE OF m,mt`,
		src.Rule, src.Faction, e.Subject, src.World, src.Member, status, source, status).Scan(&from.X, &from.Y, &to.X, &to.Y, &from.Player, &to.Player, &from.Rule, &to.Rule, &m.Tile, &m.Name, &target, &kind, &capital, &terrain, &m.Departure, &m.Arrival, &m.Returning, &raw, &m.ReturnCity, &m.SourceCity, &m.TargetOccupation, &m.NoBattle, &m.Initial, &m.Quantity, &m.Loot.Wood, &m.Loot.Clay, &m.Loot.Iron, &m.Loot.Crop, &oldLoot, &detailCount,
		&receipt, &publishedFormula, &expected.Formula, &expected.Published, &expected.Troop, &expected.Code, &expected.Attack, &expected.Defense, &expected.Speed, &expected.Carry, &expected.Upkeep)
	if err != nil {
		return m, err
	}
	if err = decode(raw, &m.Terms); err != nil {
		return m, err
	}
	expected.TargetOccupation = m.Terms.TargetOccupation
	if kind == 1 && target != 0 && m.Terms.Mode == modeSiege && capital {
		expected.Mode = modeSiege
	}
	m.Scout = kind == scoutMarchType
	m.X, m.Y = to.X, to.Y
	singleCity := target == 0
	gather := kind == gatherMarchType
	if kind == raidMarchType || kind == campMarchType && m.Terms.Mode == modeRaid {
		expected.Mode = modeRaid
	}
	if gather {
		code := m.Terms.Gather.Code
		if !capital || !gatherTerrain(code, terrain) || expected.Formula != gatherVersion || m.Quantity != m.Initial {
			return m, fmt.Errorf("invalid gather terms")
		}
		expected.Mode = modeGather
		expected.Gather = gatherTerms{code, gatherCap, int64(gatherRecovery / time.Second)}
	} else if singleCity {
		d := m.Terms.Camp
		if !capital || !campTerrain(terrain) || !validTrainingCode(d.Code) || d.Name == "" || d.Guard == "" ||
			d.Quantity <= 0 || d.Defense <= 0 {
			return m, fmt.Errorf("invalid camp terms")
		}
		expected.Camp = d
	}
	expected.Seconds = m.Arrival.Unix() - m.Departure.Unix()
	a := src.March.Find(e.Subject)
	if expected.Formula == mistBattleWeightedVersion && m.Terms.Formula == expected.Formula {
		if m.Scout || gather {
			return m, ErrInvalid
		}
		var saved MarchReceipt
		if err := decode(receipt, &saved); err != nil {
			return m, err
		}
		rows, err := readMarchTroopRows(ctx, tx, e.Subject, true)
		if err != nil {
			return m, err
		}
		if int64(len(rows)) != detailCount || saved.MarchID != e.Subject || saved.City != m.SourceCity ||
			!saved.Departure.Equal(m.Departure) || !saved.Preview.Arrival.Equal(m.Arrival) ||
			saved.Preview.X != to.X || saved.Preview.Y != to.Y || saved.Preview.Target != target ||
			storedMarchMode(saved.Preview.Mode) != expected.Mode || m.Terms.Mode != expected.Mode ||
			saved.Preview.CampCode != expected.Camp.Code || m.Terms.Seconds != expected.Seconds ||
			!m.Terms.Published.Equal(expected.Published) || m.Terms.Camp != expected.Camp ||
			m.Terms.CampDefense != mistCampDefenseV3(expected.Camp) || m.Terms.Gather != (gatherTerms{}) ||
			m.Terms.Troop != 0 || m.Terms.Code != "" || m.Terms.Attack != 0 || m.Terms.Defense != 0 || m.Terms.Upkeep != 0 || m.Terms.Carry != 0 {
			return m, fmt.Errorf("invalid weighted march terms")
		}
		if err := checkWeightedReceipt(saved, m.Terms, rows); err != nil {
			return m, err
		}
		m.Rows, m.Initial, m.Quantity = rows, saved.Preview.Quantity, 0
		for _, row := range rows {
			m.Quantity, err = mistMarchSum(m.Quantity, row.Live)
			if err != nil {
				return m, err
			}
		}
		expected.Speed = m.Terms.Speed
		if m.ReturnCity == m.SourceCity && (a == nil || a.Scout || a.Status != status || !a.Due.Equal(e.Due) ||
			a.Quantity != m.Quantity || !reflect.DeepEqual(a.Troops, m.liveRoster())) {
			return m, fmt.Errorf("invalid weighted march projection")
		}
	} else {
		if (m.ReturnCity == m.SourceCity && (a == nil || a.Scout != m.Scout || m.Scout && (m.Initial != 1 || m.Loot != (models.Goods{})) || a.Status != status || a.Troop != m.Terms.Troop || a.Code != m.Terms.Code || a.Upkeep != m.Terms.Upkeep || a.Quantity != m.Quantity || !a.Due.Equal(e.Due))) ||
			!reflect.DeepEqual(expected, m.Terms) || (!gather && expected.Formula != mistBattleVersion && expected.Formula != mistBattleCountersVersion) ||
			expected.Attack <= 0 || expected.Defense <= 0 || expected.Upkeep <= 0 || expected.Carry <= 0 || detailCount != 1 {
			return m, fmt.Errorf("invalid march terms or projection")
		}
	}
	if publishedFormula != mistBattleVersion || expected.Seconds <= 0 || oldLoot != 0 || m.Quantity <= 0 || m.Quantity > m.Initial {
		return m, fmt.Errorf("invalid marching power or cargo")
	}
	seconds, err := mistMarchSeconds(from.X, from.Y, to.X, to.Y, expected.Speed)
	if err != nil || seconds != expected.Seconds || from.Player != src.Player || from.Rule != src.Rule || !singleCity && to.Rule != src.Rule {
		return m, fmt.Errorf("invalid march route")
	}
	arrivalCity, arrivalPeer, arrivalType := target, source, 3
	if singleCity {
		arrivalCity, arrivalPeer, arrivalType = source, 0, campArrivalEvent
	}
	if status == 0 && (arrivalCity != e.City || arrivalPeer != e.Peer || arrivalType != e.Type || m.Returning.Valid || !m.Arrival.Equal(e.Due) || m.Initial != m.Quantity || m.Loot != (models.Goods{})) ||
		status == 1 && (source != e.City || e.Peer != 0 || !m.Returning.Valid || !m.Returning.Time.Equal(e.Due) || e.Due.Unix()-m.Arrival.Unix() != expected.Seconds) {
		return m, fmt.Errorf("invalid march event relationship")
	}
	return m, nil
}

func verifiedMarchCity(ctx context.Context, tx *sql.Tx, id int64, state citystate.State) error {
	rebuilt, err := citystate.Derive(ctx, tx, id, state.Economy)
	return checkMarchProjection(id, state, rebuilt, err)
}
func verifyBattleCity(ctx context.Context, tx *sql.Tx, id int64, state citystate.State, due time.Time, m *citystate.Memory) error {
	rebuilt, err := citystate.DeriveBattle(ctx, tx, id, state, due, m)
	return checkMarchProjection(id, state, rebuilt, err)
}
func checkMarchProjection(id int64, state, rebuilt citystate.State, err error) error {
	if err != nil {
		return err
	}
	rebuilt.Revision = state.Revision
	if !reflect.DeepEqual(rebuilt, state) {
		return fmt.Errorf("march city %d projection differs from authority", id)
	}
	return nil
}

func battleDefense(ctx context.Context, tx *sql.Tx, city int64, state citystate.State, m *citystate.Memory, scout bool) (battleDefenderSnapshot, error) {
	var d battleDefenderSnapshot
	for _, g := range state.Garrison {
		var err error
		d.Troop.Quantity, err = mistMarchSum(d.Troop.Quantity, g.Quantity)
		if err != nil {
			return d, err
		}
		if scout {
			continue
		}
		var defense int64
		err = tx.QueryRowContext(ctx, `SELECT t.defense FROM cfg_troop t JOIN cfg_faction f ON f.id=t.faction_id AND f.ruleset_id=t.ruleset_id
 WHERE t.id=? AND t.ruleset_id=? AND t.faction_id=?
 AND ((t.unit_class=1 AND ((f.code='obsidian' AND t.code='obs_shield') OR (f.code='forest' AND t.code='for_spear')))
 OR (t.unit_class=3 AND ((f.code='obsidian' AND t.code='obs_light_cav') OR (f.code='forest' AND t.code='for_light_cav'))))`, g.Troop, state.Rule, state.Faction).Scan(&defense)
		if err != nil {
			return d, err
		}
		if len(state.Garrison) == 1 {
			d.Troop, d.Defense = g, defense
		} else {
			d.Troops = append(d.Troops, battleDefenderTroop{Troop: g, Defense: defense})
		}
	}
	for _, b := range state.Buildings {
		if b.Level == 0 {
			continue
		}
		if b.Code == "wall" {
			if d.Wall.Flat != 0 {
				return d, fmt.Errorf("multiple walls")
			}
			if ef, ok := m.BuildingEffect(b); ok {
				d.Wall.Permille, d.Wall.Flat = ef.WallDefense, ef.WallFlat
			} else if err := tx.QueryRowContext(ctx, `SELECT effects->>'$.wall_defense_permille',effects->>'$.wall_flat_defense' FROM cfg_building_level WHERE building_type_id=? AND level=? AND JSON_TYPE(effects->'$.wall_defense_permille')='INTEGER' AND JSON_TYPE(effects->'$.wall_flat_defense')='INTEGER'`, b.TypeID, b.Level).Scan(&d.Wall.Permille, &d.Wall.Flat); err != nil {
				return d, err
			}
			if d.Wall.Flat <= 0 || d.Wall.Permille <= 0 || d.Wall.Permille > 1000 {
				return d, ErrInvalid
			}
		} else if b.Code == "hide" {
			var n int64
			if ef, ok := m.BuildingEffect(b); ok {
				n = ef.Hide
			} else if err := tx.QueryRowContext(ctx, `SELECT effects->>'$.hide_per_resource_micro' FROM cfg_building_level WHERE building_type_id=? AND level=? AND JSON_TYPE(effects->'$.hide_per_resource_micro')='INTEGER'`, b.TypeID, b.Level).Scan(&n); err != nil {
				return d, err
			}
			if n <= 0 {
				return d, ErrInvalid
			}
			var err error
			d.Protection, err = mistMarchSum(d.Protection, n)
			if err != nil {
				return d, err
			}
		}
	}
	return d, nil
}

type battleAttackerSnapshot struct {
	Troops   []battleAttackerTroop `json:"troops,omitempty"`
	Terms    marchSnapshot         `json:"terms"`
	Quantity int64                 `json:"quantity,string"`
}
type battleDefenderSnapshot struct {
	Troop      models.GarrisonTroop  `json:"troop"`
	Troops     []battleDefenderTroop `json:"troops,omitempty"`
	Defense    int64                 `json:"defense,string"`
	Wall       mistWallEffect        `json:"wall"`
	Protection int64                 `json:"protection,string"`
	Stock      models.Goods          `json:"stock"`
	Aid        *battleReinforcement  `json:"reinforcement,omitempty"`
}

func (s *GameService) completeMarchArrival(ctx context.Context, tx *sql.Tx, w world, e event, src, dst citystate.State, now time.Time, timer *marchTimer, hint *event, turn *actorTurn) error {
	if e.Type != 3 || e.SubjectType != 2 || e.Priority != 40 || now.Before(e.Due) || !src.Published.Equal(dst.Published) {
		return fmt.Errorf("invalid arrival")
	}
	if err := verifyBattleCity(ctx, tx, e.Peer, src, e.Due, turn.memory(e.Peer)); err != nil {
		return err
	}
	if err := verifyBattleCity(ctx, tx, e.City, dst, e.Due, turn.memory(e.City)); err != nil {
		return err
	}
	identity, err := displacedMarchSource(ctx, tx, src, e)
	if err != nil {
		return err
	}
	m, err := loadActiveMarch(ctx, tx, identity, e.Peer, e, 0)
	if err != nil {
		return err
	}
	reason, err := marchWithdrawal(ctx, tx, e, src, dst, m)
	if err != nil {
		return err
	}
	if reason != "" {
		return s.withdrawMarch(ctx, tx, w, e, src, dst, m, reason, now)
	}
	defending, err := battleDefense(ctx, tx, e.City, dst, turn.memory(e.City), m.Scout)
	if err != nil {
		return err
	}
	if err = addBattleReinforcement(ctx, tx, e.City, dst, e.Due, m.Scout, &defending); err != nil {
		return err
	}
	timer.step("compute")
	a, err := src.Economy.At(e.Due)
	if err != nil {
		return err
	}
	d, err := dst.Economy.At(e.Due)
	if err != nil {
		return err
	}
	var defenderSnapshot any
	var result mistBattleResult
	var log weightedBattleLog
	var groups []battleDefenderTroop
	if m.Scout {
		result.Winner = scoutSuccess
		defenderSnapshot = cityIntel(m, defending.Troop.Quantity, d.Balance, defending.Protection)
	} else {
		defending.Stock = d.Balance
		if m.Terms.Formula == mistBattleWeightedVersion {
			defending.Troops = append([]battleDefenderTroop(nil), defending.groups()...)
			for i := range defending.Troops {
				group := &defending.Troops[i]
				group.DefInf, group.DefCav = mistDefenseV3(group.Troop.Code)
			}
		}
		result, groups, err = defending.resolveWithLog(m.Terms, m.Quantity, &log)
		if err == nil && defending.Aid != nil {
			defending.Aid.Loss, err = reinforcementLoss(*defending.Aid, groups)
		}
		if len(defending.Troops) > 0 {
			defending.Troops = groups
		}
		defenderSnapshot = defending
	}
	if err != nil {
		return err
	}
	survivors := m.Quantity - result.AttackerLoss
	attackerTroops, err := m.prepareBattleSurvivors(result.AttackerLoss)
	if err != nil {
		return err
	}
	var loot models.Goods
	if result.Winner == 1 && m.Terms.Mode != modeSiege {
		loot, err = m.allocateBattleLoot(d.Balance, defending.Protection, survivors)
		if err != nil {
			return err
		}
	}
	timer.step("write")

	for _, v := range []struct {
		id            int64
		before, after models.Goods
	}{{e.Peer, src.Economy.Balance, a.Balance}, {e.City, dst.Economy.Balance, d.Balance}} {
		if err = models.MistLedger(ctx, tx, src.World, v.id, 2, e.ID, 1, 1, v.before, v.after, e.Due); err != nil {
			return err
		}
	}
	after := d.Balance.Array()
	for i, n := range loot.Array() {
		after[i] -= n
	}
	if err = models.MistLedger(ctx, tx, src.World, e.City, 2, e.ID, 2, 3, d.Balance, models.GoodsFrom(after), e.Due); err != nil {
		return err
	}
	d.Balance = models.GoodsFrom(after)
	// Both city locks are held. Do not mutate the input garrison projection.
	var survivingGarrison []models.GarrisonTroop
	if result.DefenderLoss > 0 {
		survivingGarrison, err = saveDefenderCasualties(ctx, tx, e.City, dst, groups, defending.Aid)
		if err != nil {
			return err
		}
	}
	ret, err := saveMarchBattle(ctx, tx, e, src, e.Peer, dst.Member, e.City, m, defenderSnapshot, result, loot, attackerTroops, log)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE world_event SET status=1,processed_at=?,retry_after=NULL,last_error='' WHERE id=?", now, e.ID); err != nil {
		return err
	}
	if m.Terms.Mode == modeSiege && result.Winner == 1 {
		return s.occupyMistCity(ctx, tx, w, e, src, dst, a, d)
	}
	timer.step("derive")
	// Both states were verified under both city locks. No building, training
	// or construction row changed. Do not mutate the snapshots' shared slices.
	sourceAfter, defenderAfter := src, dst
	sourceAfter.Economy, defenderAfter.Economy = a, d
	sourceAfter.March = src.March.AfterArrival(e.Subject, survivors, ret.Time, m.liveRoster()...)
	if result.DefenderLoss > 0 {
		defenderAfter.Garrison = survivingGarrison
	}
	if err = sourceAfter.RefreshBoundary(ctx, tx, e.Peer); err != nil {
		return err
	}
	if err = sourceAfter.SaveBattle(ctx, tx, e.Peer, src); err != nil {
		return err
	}
	if _, ok := ctx.Value(scanVisitKey{}).(*scanVisit); ok {
		// Reuse the boundary read. Global events are checked by head(), never
		// included in the city's derived next_event_at.
		const q = "SELECT city_id,peer_city_id,id,subject_id,event_type,subject_type,priority,status,retry_count,due_at,retry_after FROM world_event WHERE world_id=? AND id=(SELECT id FROM (" + citystate.CityCandidates + ") AS candidate ORDER BY due_at,priority,id LIMIT 1)"
		err = tx.QueryRowContext(ctx, q, src.World, src.World, e.City, src.World, e.City, src.World, e.City, src.World, e.City).Scan(&hint.City, &hint.Peer, &hint.ID, &hint.Subject, &hint.Type, &hint.SubjectType, &hint.Priority, &hint.Status, &hint.Retries, &hint.Due, &hint.Retry)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		defenderAfter.Due = sql.NullTime{Time: hint.Due, Valid: err == nil}
	} else if err = defenderAfter.RefreshBoundary(ctx, tx, e.City); err != nil {
		return err
	}
	if err = defenderAfter.SaveBattle(ctx, tx, e.City, dst); err != nil {
		return err
	}
	turn.memory(e.Peer).RememberBattle(sourceAfter)
	turn.memory(e.City).RememberBattle(defenderAfter)
	turn.memory(e.Peer).RememberBattleAssets(sourceAfter, false, true)
	turn.memory(e.City).RememberBattleAssets(defenderAfter, result.DefenderLoss > 0, false)
	return nil
}

// Battles and gathering share the same cargo and return event.
func saveMarchCargo(ctx context.Context, tx *sql.Tx, e event, world, source int64, m marchAuthority, survivors int64, loot models.Goods) (sql.NullTime, error) {
	var ret sql.NullTime
	if len(m.Rows) != 0 {
		var total int64
		for _, row := range m.Rows {
			if _, err := tx.ExecContext(ctx, "UPDATE march_troop SET quantity=? WHERE march_id=? AND troop_type_id=? AND initial_quantity=?", row.Live, e.Subject, row.Troop, row.Initial); err != nil {
				return ret, err
			}
			total += row.Live
		}
		if total != survivors {
			return ret, fmt.Errorf("march survivors differ from roster")
		}
	} else {
		if _, err := tx.ExecContext(ctx, "UPDATE march_troop SET quantity=? WHERE march_id=? AND troop_type_id=?", survivors, e.Subject, m.Terms.Troop); err != nil {
			return ret, err
		}
	}

	var status int
	var done any
	if survivors == 0 {
		status = 2
		done = e.Due
	} else {
		status = 1
		ret = sql.NullTime{Time: e.Due.Add(time.Duration(m.Terms.Seconds) * time.Second), Valid: true}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE army_march SET status=?,return_at=?,completed_at=?,loot_wood=?,loot_clay=?,loot_iron=?,loot_crop=? WHERE id=?`, status, ret, done, loot.Wood, loot.Clay, loot.Iron, loot.Crop, e.Subject); err != nil {
		return ret, err
	}
	if survivors > 0 {
		_, err := tx.ExecContext(ctx, `INSERT INTO world_event(world_id,city_id,event_type,subject_type,subject_id,due_at,priority,publish_after) VALUES(?,?,4,2,?,?,30,UTC_TIMESTAMP(3))`, world, source, e.Subject, ret)
		if err != nil {
			return ret, err
		}
	}
	return ret, nil
}

func saveMarchBattle(ctx context.Context, tx *sql.Tx, e event, src citystate.State, source, defender, destination int64,
	m marchAuthority, defenderSnapshot any, result mistBattleResult, loot models.Goods, attackerTroops []battleAttackerTroop, weighted weightedBattleLog,
) (sql.NullTime, error) {
	ret, err := saveMarchCargo(ctx, tx, e, src.World, source, m, m.Quantity-result.AttackerLoss, loot)
	if err != nil {
		return ret, err
	}
	var log any = result
	if m.Terms.Formula == mistBattleWeightedVersion {
		if weighted.mistBattleResult != result {
			return ret, fmt.Errorf("invalid weighted battle log")
		}
		log = weighted
	}
	snapshots := []any{battleAttackerSnapshot{Troops: attackerTroops, Terms: m.Terms, Quantity: m.Initial}, defenderSnapshot, result, loot, log}
	raw := make([][]byte, len(snapshots))
	for i, v := range snapshots {
		encoded, err := json.Marshal(v)
		if err != nil {
			return ret, err
		}
		raw[i] = encoded
	}
	reportType := campReportType
	var defenderID, defenderCity any
	if destination != 0 {
		reportType, defenderID, defenderCity = 1, defender, destination
		if m.Terms.Mode == modeRaid {
			reportType = 2
		}
	}
	if m.Scout {
		reportType = scoutReportType
	}
	var reinforcement any
	if d, ok := defenderSnapshot.(battleDefenderSnapshot); ok && d.Aid != nil {
		reinforcement = d.Aid.Team
	}
	report, err := tx.ExecContext(ctx, `INSERT INTO battle_report(world_id,march_id,ruleset_id,attacker_id,defender_id,attacker_city_id,defender_city_id,report_type,result,attacker_snapshot,defender_snapshot,casualties,loot,combat_log,random_seed,battle_at,reinforcement_id) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,?,?)`, src.World, e.Subject, src.Rule, src.Member, defenderID, source, defenderCity, reportType, result.Winner, raw[0], raw[1], raw[2], raw[3], raw[4], e.Due, reinforcement)
	if err != nil {
		return ret, err
	}
	reportID, err := report.LastInsertId()
	if err != nil {
		return ret, err
	}
	const notification = "INSERT INTO battle_notification(report_id,world_player_id,city_id) VALUES (?,?,?)"
	query, args := notification, []any{reportID, src.Member, source}
	if destination != 0 && !m.Scout {
		query += ",(?,?,?)"
		args = append(args, reportID, defender, destination)
	}
	if _, err = tx.ExecContext(ctx, query, args...); err != nil {
		return ret, err
	}
	return ret, nil
}

func (s *GameService) completeCampArrival(ctx context.Context, tx *sql.Tx, w world, e event, now time.Time) error {
	if w.Code != MistRuleset || e.Type != campArrivalEvent || e.City <= 0 || e.Peer != 0 ||
		e.SubjectType != 2 || e.Priority != 40 || now.Before(e.Due) {
		return fmt.Errorf("invalid camp arrival")
	}
	src := w.State
	if err := verifiedMarchCity(ctx, tx, e.City, src); err != nil {
		return err
	}
	m, err := loadActiveMarch(ctx, tx, src, e.City, e, 0)
	if err != nil {
		return err
	}
	camp := m.Terms.Camp
	var result mistBattleResult
	var log weightedBattleLog
	var snapshot any = camp
	var loot models.Goods
	if m.Terms.Mode == modeGather {
		loot, err = m.gatherCargo()
	} else if m.Scout {
		result.Winner = scoutSuccess
		recovery, err := campReadyTimes(ctx, tx, src.World, src.Member, []int64{m.Tile}, e.Due)
		if err != nil {
			return err
		}
		snapshot = campIntel(m, recovery[m.Tile])
	} else if m.Terms.Formula == mistBattleWeightedVersion {
		result, log, err = m.Terms.resolveWeighted(m.Quantity, camp.Quantity, m.Terms.CampDefense, mistWallEffect{})
	} else {
		result, err = m.Terms.resolveBattle(m.Quantity, camp.Quantity, camp.Defense, mistWallEffect{})
	}
	if err != nil {
		return err
	}
	attackerTroops, err := m.prepareBattleSurvivors(result.AttackerLoss)
	if err != nil {
		return err
	}
	if result.Winner == 1 {
		loot, err = m.allocateBattleLoot(camp.Loot, 0, m.Quantity-result.AttackerLoss)
		if err != nil {
			return err
		}
	}
	settled, err := src.Economy.At(e.Due)
	if err != nil {
		return err
	}
	if err = models.MistLedger(ctx, tx, src.World, e.City, 2, e.ID, 1, 1, src.Economy.Balance, settled.Balance, e.Due); err != nil {
		return err
	}
	var ret sql.NullTime
	if m.Terms.Mode == modeGather {
		ret, err = saveMarchCargo(ctx, tx, e, src.World, e.City, m, m.Quantity, loot)
	} else {
		ret, err = saveMarchBattle(ctx, tx, e, src, e.City, 0, 0, m, snapshot, result, loot, attackerTroops, log)
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE world_event SET status=1,processed_at=?,retry_after=NULL,last_error='' WHERE id=?", now, e.ID); err != nil {
		return err
	}
	after := src
	after.Economy = settled
	after.March = src.March.AfterArrival(e.Subject, m.Quantity-result.AttackerLoss, ret.Time, m.liveRoster()...)
	if err = after.RefreshBoundary(ctx, tx, e.City); err != nil {
		return err
	}
	return after.SaveBattle(ctx, tx, e.City, src)
}
