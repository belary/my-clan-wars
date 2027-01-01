package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"

	"my-clan-wars/internal/citystate"
)

var (
	ErrMarchDisabled    = errors.New("march intake is closed")
	ErrMarchProtected   = errors.New("destination has beginner protection")
	ErrGatherBusy       = errors.New("gathering party already active")
	ErrGatherRecovering = errors.New("resource is recovering")
	ErrCampRecovering   = errors.New("neutral camp is recovering")
	ErrMarchCooldown    = errors.New("repeat attack cooldown is active")
	ErrMarchPending     = errors.New("attack already en route to this target")
	ErrMarchFull        = errors.New("no available march slot")
	ErrScoutProtected   = errors.New("scout source has beginner protection")
	ErrMarchTarget      = errors.New("destination is unavailable")
	ErrMarchTroops      = errors.New("not enough available troops")
	ErrMarchReceipt     = errors.New("march receipt unavailable")
	ErrMarchUnknown     = errors.New("check original march result")
)

type MarchTarget struct{ World, Player, City int64 }

const (
	modeAttack    = "attack"
	modeSiege     = "siege"
	modeRaid      = "raid"
	modeScout     = "scout"
	raidMarchType = 2
)

type MarchTroopSelection struct {
	Code     string `json:"troop_code"`
	Quantity int64  `json:"quantity,string"`
}
type MarchSelection struct {
	Plan         int64                 `json:"plan_id,string,omitempty"`
	Troops       []MarchTroopSelection `json:"troops,omitempty"`
	ResourceCode string                `json:"resource_code,omitempty"`
	Mode         string                `json:"mode,omitempty"`
	Scout        bool                  `json:"scout,omitempty"`
	X, Y         int
	Code         string
	Quantity     int64
	TargetType   string `json:"target_type,omitempty"`
	CampCode     string `json:"camp_code,omitempty"`
}

func (c MarchSelection) singleCity() bool { return c.isCamp() || c.Mode == modeGather }
func (c MarchSelection) isCamp() bool     { return c.TargetType == "camp" }

// Preserve the v19 JSON used for both quote and command hashes. Explicit
// attack and scout requests map to their historical representation.
func (c *MarchSelection) normalize() bool {
	if c.ResourceCode != "" && c.Mode != modeGather {
		return false
	}
	switch c.Mode {
	case modeGather:
		if c.Scout || c.TargetType != "resource" || c.CampCode != "" || !gatherTerrain(c.ResourceCode, "meadow") {
			return false
		}
	case "":
	case modeScout:
		c.Scout = true
		c.Mode = ""
	case modeAttack, modeRaid, modeSiege:
		if c.Scout || c.Mode == modeSiege && c.TargetType != "" {
			return false
		}
		if c.Mode == modeAttack {
			c.Mode = ""
		}
	default:
		return false
	}
	if c.Plan < 0 || c.Plan > 0 && (c.Scout || c.TargetType != "" || c.Mode == modeGather) {
		return false
	}
	if c.Troops != nil {
		if c.Code != "" || c.Quantity != 0 || c.Scout || c.Mode == modeGather || len(c.Troops) < 1 || len(c.Troops) > 2 {
			return false
		}
		for _, troop := range c.Troops {
			if !validTrainingCode(troop.Code) || troop.Quantity <= 0 {
				return false
			}
		}
		if len(c.Troops) == 1 {
			c.Code, c.Quantity, c.Troops = c.Troops[0].Code, c.Troops[0].Quantity, nil
		} else {
			a, b := c.Troops[0], c.Troops[1]
			if a.Code == b.Code {
				return false
			}
			if a.Code > b.Code {
				c.Troops = []MarchTroopSelection{b, a}
			}
		}
	}

	return c.X >= 0 && c.X < mistMarchMapSize && c.Y >= 0 && c.Y < mistMarchMapSize &&
		(len(c.Troops) == 2 || validTrainingCode(c.Code) && c.Quantity > 0 && (!c.Scout || c.Quantity == 1)) &&
		(c.Mode == modeGather || c.TargetType == "" && c.CampCode == "" || c.isCamp() && validTrainingCode(c.CampCode))
}

type marchTroopQuote struct {
	Troop int64 `json:"troop_id,string"`
	MarchTroopSelection
	Remaining int64 `json:"remaining,string"`
}
type MarchPreview struct {
	PlannedArrival   *time.Time        `json:"planned_arrival_at,omitempty"`
	Troops           []marchTroopQuote `json:"troops,omitempty"`
	TeamUpkeep       int64             `json:"team_upkeep_per_hour,string,omitempty"`
	AttackInf        int64             `json:"attack_inf,string,omitempty"`
	AttackCav        int64             `json:"attack_cav,string,omitempty"`
	Speed            int64             `json:"speed_milli,omitempty"`
	ResourceCode     string            `json:"resource_code,omitempty"`
	GatherCap        int64             `json:"gather_cap,string,omitempty"`
	GatherAmount     int64             `json:"gather_amount,string,omitempty"`
	Formula          string            `json:"formula,omitempty"`
	Mode             string            `json:"mode,omitempty"`
	Scout            bool              `json:"scout,omitempty"`
	Used             int               `json:"used"`
	Limit            int               `json:"limit"`
	BreaksProtection bool              `json:"breaks_protection,omitempty"`
	Target           int64             `json:"target_city_id,string,omitempty"`
	TargetType       string            `json:"target_type,omitempty"`
	CampCode         string            `json:"camp_code,omitempty"`
	CampName         string            `json:"camp_name,omitempty"`
	X                int               `json:"x"`
	Y                int               `json:"y"`
	Quantity         int64             `json:"quantity,string"`
	Remaining        int64             `json:"remaining,string"`
	Seconds          int64             `json:"seconds"`
	MaxCarry         int64             `json:"max_carry,string"`
	Upkeep           int64             `json:"upkeep_per_hour,string"`
	Arrival          time.Time         `json:"arrival_at"`
	ExpectedReturn   time.Time         `json:"expected_return_at"`
	Version          string            `json:"quote_version"`
}

type marchSnapshot struct {
	Troops           []marchTroopTerms `json:"troops,omitempty"`
	FullCarry        int64             `json:"full_carry,string,omitempty"`
	TeamUpkeep       int64             `json:"team_upkeep_per_hour,string,omitempty"`
	CampDefense      [2]int64          `json:"camp_defense_x2,omitzero"`
	TargetOccupation int64             `json:"target_occupation,string,omitempty"`
	Gather           gatherTerms       `json:"gather,omitzero"`
	Mode             string            `json:"mode,omitempty"`
	Formula          string            `json:"formula"`
	Published        time.Time         `json:"published_at"`
	Troop            int64             `json:"troop_id,string"`
	Code             string            `json:"troop_code"`
	Attack           int               `json:"attack"`
	Defense          int               `json:"defense"`
	Speed            int64             `json:"speed_milli"`
	Carry            int64             `json:"carry_per_troop,string"`
	Upkeep           int64             `json:"upkeep_per_troop,string"`
	Seconds          int64             `json:"seconds"`
	Camp             campDefinition    `json:"camp,omitzero"`
}

type marchPlan struct {
	slot     int
	preview  MarchPreview
	snapshot marchSnapshot
	tile     int64
}

// The switch is
// closed on creation and there is no administrative opening route yet.
func loadMarchWorld(ctx context.Context, tx *sql.Tx, t MarchTarget) (world, error) {
	var w world
	var enabled, effects bool
	var formula, mode string
	err := tx.QueryRowContext(ctx, `SELECT w.ruleset_id,r.code,w.status,w.speed_multiplier,w.start_at,w.end_at,
 w.march_enabled=1,r.combat_formula_version,w.cache_mode,
 (SELECT COUNT(*) FROM cfg_building_level l JOIN cfg_building b ON b.id=l.building_type_id
 WHERE b.ruleset_id=r.id AND ((b.code='wall' AND l.level BETWEEN 1 AND 20
 AND JSON_TYPE(l.effects->'$.wall_flat_defense')='INTEGER' AND l.effects->'$.wall_flat_defense'>0
 AND JSON_TYPE(l.effects->'$.wall_defense_permille')='INTEGER' AND l.effects->'$.wall_defense_permille' BETWEEN 1 AND 1000)
 OR (b.code='hide' AND l.level BETWEEN 1 AND 10 AND JSON_TYPE(l.effects->'$.hide_per_resource_micro')='INTEGER'
 AND l.effects->'$.hide_per_resource_micro'>0)))=30
 FROM game_world w JOIN cfg_ruleset r ON r.id=w.ruleset_id AND r.status=1 WHERE w.id=?`, t.World).
		Scan(&w.Ruleset, &w.Code, &w.Status, &w.Speed, &w.Start, &w.End, &enabled, &formula, &mode, &effects)
	if err != nil {
		return w, err
	}
	if !enabled || w.Code != MistRuleset || formula != mistBattleVersion || (mode != "DB_ONLY" && mode != "GUARDED") || !effects {
		return w, ErrMarchDisabled
	}
	return w, nil
}

const marchCitySelect = `SELECT c.id,c.world_id,wp.ruleset_id,wp.player_id,t.x,t.y,c.tile_id,
 (c.status=1 AND wp.status=1 AND p.status=1 AND t.can_found_city)
 FROM map_tile t JOIN city c ON c.world_id=t.world_id AND c.tile_id=t.id
 JOIN world_player wp ON wp.world_id=c.world_id AND wp.id=c.world_player_id
 JOIN player p ON p.id=wp.player_id WHERE t.world_id=?`

func loadMarchCity(ctx context.Context, tx *sql.Tx, worldID int64, id int64, x, y int) (mistMarchCity, int64, error) {
	var city mistMarchCity
	var tile int64
	cond, args := " AND t.x=? AND t.y=?", []any{worldID, x, y}
	if id != 0 {
		cond, args = " AND c.id=?", []any{worldID, id}
	}
	err := tx.QueryRowContext(ctx, marchCitySelect+cond, args...).Scan(&city.ID, &city.World, &city.Rule, &city.Player, &city.X, &city.Y, &tile, &city.Active)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrMarchTarget
	}
	return city, tile, err
}

// The initial wood grant records the founding second in game time, including
// accelerated saves. Only a committed PvP departure ends protection early.
// Both preview and the locked acceptance path call this before removing troops.
const protectedCapital = `(SELECT l.effective_at > ? AND NOT EXISTS (
  SELECT 1 FROM army_march m WHERE m.world_id=c.world_id AND m.world_player_id=c.world_player_id
  AND m.march_type IN (1,2) AND m.target_city_id IS NOT NULL)
 FROM city c JOIN city capital ON capital.world_id=c.world_id AND capital.world_player_id=c.world_player_id AND capital.is_capital=1
 JOIN resource_ledger l ON l.world_id=c.world_id AND l.city_id=capital.id
  AND l.source_type=3 AND l.source_id=capital.id AND l.resource_type=1 AND l.line_no=1
 WHERE c.world_id=? AND c.id=?)`

func marchProtection(ctx context.Context, tx *sql.Tx, world, member, source, target int64, at time.Time, scout bool) (bool, error) {
	const query = "SELECT " + protectedCapital + ", " + protectedCapital + `, EXISTS (
 SELECT 1 FROM battle_report WHERE world_id=? AND attacker_id=? AND defender_city_id=?
 AND report_type IN (1,2) AND battle_at>?), EXISTS (
 SELECT 1 FROM alliance_member a JOIN alliance_member b ON b.world_id=a.world_id AND b.alliance_id=a.alliance_id
 JOIN alliance m ON m.world_id=a.world_id AND m.id=a.alliance_id AND m.status=1
 JOIN city c ON c.world_id=b.world_id AND c.world_player_id=b.world_player_id
 WHERE a.world_id=? AND a.world_player_id=? AND c.id=?)`
	cutoff := at.Add(-24 * time.Hour)
	var own, theirs, cooling, allies bool
	err := tx.QueryRowContext(ctx, query, cutoff, world, source, cutoff, world, target,
		world, member, target, at.Add(-2*time.Hour), world, member, target).Scan(&own, &theirs, &cooling, &allies)
	if err != nil {
		return false, err
	}
	if allies {
		return false, ErrForbidden
	}
	if theirs {
		return false, ErrMarchProtected
	}
	if scout {
		if own {
			return false, ErrScoutProtected
		}
		return false, nil
	}
	if cooling {
		return false, ErrMarchCooldown
	}
	return own, nil
}

func loadMarchTroopTerms(ctx context.Context, tx *sql.Tx, city int64, state citystate.State, pick MarchTroopSelection, scout bool) (marchTroopTerms, int64, error) {
	var item marchTroopTerms
	troop := mistTroopDefinition{Code: pick.Code}
	var speed, troopID int64
	err := tx.QueryRowContext(ctx, `SELECT t.id,f.code,t.unit_class,t.attack,t.defense,CAST(t.speed_tiles_per_hour*1000 AS UNSIGNED),
 t.carry_capacity,t.upkeep_crop_per_hour FROM cfg_troop t JOIN cfg_faction f ON f.id=t.faction_id AND f.ruleset_id=t.ruleset_id
 WHERE t.ruleset_id=? AND t.faction_id=? AND t.code=?
 AND ((t.unit_class=1 AND ((f.code='obsidian' AND t.code='obs_shield') OR (f.code='forest' AND t.code='for_spear')))
 OR (t.unit_class=3 AND ((f.code='obsidian' AND t.code='obs_light_cav') OR (f.code='forest' AND t.code='for_light_cav'))))`,
		state.Rule, state.Faction, pick.Code).Scan(&troopID, &troop.Faction, &troop.UnitClass, &troop.Attack, &troop.Defense, &speed, &troop.Carry, &troop.Upkeep)
	if errors.Is(err, sql.ErrNoRows) {
		return item, 0, ErrForbidden
	}
	if err != nil {
		return item, 0, err
	}
	if scout && troop.UnitClass != 1 {
		return item, 0, ErrInvalid
	}
	if speed <= 0 || speed%1000 != 0 || troop.Defense <= 0 {
		return item, 0, ErrInvalid
	}
	troop.Speed = int(speed / 1000)
	var available int64
	for _, g := range state.Garrison {
		if g.Troop == troopID {
			if g.Code != troop.Code || g.Upkeep != troop.Upkeep {
				return item, 0, fmt.Errorf("invalid marching troop projection")
			}
			available = g.Quantity
		}
	}
	var stored int64
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT quantity FROM city_troop WHERE city_id=? AND troop_type_id=?),0)", city, troopID).Scan(&stored); err != nil {
		return item, 0, err
	}
	if stored != available {
		return item, 0, fmt.Errorf("marching garrison differs from authority")
	}
	if pick.Quantity > available {
		return item, 0, ErrMarchTroops
	}
	if troop.Attack <= 0 || troop.Carry <= 0 || troop.Upkeep <= 0 {
		return item, 0, ErrInvalid
	}
	item = marchTroopTerms{Troop: troopID, Code: troop.Code, Class: troop.UnitClass, Quantity: pick.Quantity, Attack: troop.Attack, Defense: troop.Defense, Speed: speed, Carry: troop.Carry, Upkeep: troop.Upkeep}
	return item, available - pick.Quantity, nil
}

func makeMarchPlan(ctx context.Context, tx *sql.Tx, t MarchTarget, w world, state citystate.State, selection MarchSelection, at time.Time) (marchPlan, error) {
	var out marchPlan
	source, _, err := loadMarchCity(ctx, tx, t.World, t.City, 0, 0)
	if err != nil {
		return out, err
	}
	var target mistMarchCity
	var tile int64
	var camp campDefinition
	var occupation int64
	if selection.Mode == modeGather {
		tile, err = resolveGatherSite(ctx, tx, t, source, selection, state.Member, at)
		if err != nil {
			return out, err
		}
	} else if selection.isCamp() {
		placed, err := resolveMistCamp(ctx, tx, t, source, selection)
		if err != nil {
			return out, err
		}
		tile, camp = placed.tile.id, placed.def
		recovery, err := campReadyTimes(ctx, tx, t.World, state.Member, []int64{tile}, at)
		if err != nil {
			return out, err
		}
		if at.Before(recovery[tile]) {
			return out, ErrCampRecovering
		}
	} else {
		target, tile, err = loadMarchCity(ctx, tx, t.World, 0, selection.X, selection.Y)
		if err != nil {
			return out, err
		}
		if !target.Active || target.ID == t.City || target.Rule != w.Ruleset || target.Player == t.Player {
			return out, ErrMarchTarget
		}
		if err = tx.QueryRowContext(ctx, "SELECT occupation_report_id FROM city WHERE id=?", target.ID).Scan(&occupation); err != nil {
			return out, err
		}
		if selection.Mode == modeSiege {
			if err = siegeAdmission(ctx, tx, t, state.Member, target.ID, at); err != nil {
				return out, err
			}
		}
	}
	slots, err := loadMarchSlots(ctx, tx, t, state, tile, selection)
	if err != nil {
		return out, err
	}
	out.slot = slots.next
	var rally int
	for _, b := range state.Buildings {
		if b.Code == "rally" {
			rally = b.Level
		}
	}
	if rally < 1 {
		return out, ErrPrerequisite
	}
	picks := selection.Troops
	weighted := !selection.Scout && selection.Mode != modeGather
	if len(picks) == 0 {
		picks = []MarchTroopSelection{{Code: selection.Code, Quantity: selection.Quantity}}
	}
	troops := make([]marchTroopTerms, 0, len(picks))
	remaining := make(map[int64]int64, len(picks))
	for _, pick := range picks {
		troop, left, err := loadMarchTroopTerms(ctx, tx, t.City, state, pick, selection.Scout)
		if err != nil {
			return out, err
		}
		troop.DefInf, troop.DefCav = mistDefenseV3(troop.Code)
		troops = append(troops, troop)
		remaining[troop.Troop] = left
	}
	sort.Slice(troops, func(i, j int) bool { return troops[i].Troop < troops[j].Troop })
	first := troops[0]
	totals, err := totalMarchTroops(troops)
	if err != nil {
		return out, err
	}
	var left int64
	for _, n := range remaining {
		left, err = mistMarchSum(left, n)
		if err != nil {
			return out, err
		}
	}
	departure := mistMarchSource{source, "mist", rally, totals.Quantity, false}
	route := mistTroopDefinition{Code: first.Code, Faction: departure.Faction, Speed: int(totals.Speed / 1000), Attack: 1, Upkeep: 1}
	var terms mistMarchTerms
	var breaksProtection bool
	if selection.singleCity() {
		terms, err = prepareMistDeparture(t.World, t.Player, departure, selection.X, selection.Y, route, totals.Quantity, at, w.End.Time)
	} else {
		terms, err = prepareMistMarch(t.World, t.Player, departure, target, route, totals.Quantity, at, w.End.Time)
		if err == nil {
			breaksProtection, err = marchProtection(ctx, tx, t.World, state.Member, t.City, target.ID, at, selection.Scout)
		}
	}
	if err != nil {
		return out, err
	}
	if selection.Mode == modeSiege {
		if err := requireSeasonArrival(ctx, tx, t.World, terms.Arrival); err != nil {
			return out, err
		}
	}
	upkeep, err := state.Upkeep()
	if err != nil {
		return out, err
	}
	terms.MaxCarry = totals.Carry
	if selection.Scout || selection.Mode == modeSiege {
		terms.MaxCarry = 0
	}
	out.tile = tile
	out.snapshot = marchSnapshot{
		TargetOccupation: occupation, Mode: selection.Mode, Formula: mistBattleCountersVersion, Published: state.Published,
		Troop: first.Troop, Code: first.Code, Attack: first.Attack, Defense: first.Defense,
		Speed: totals.Speed, Carry: first.Carry, Upkeep: first.Upkeep, Seconds: terms.Seconds, Camp: camp,
	}
	if selection.Mode == modeGather {
		out.snapshot.Formula = gatherVersion
		out.snapshot.Gather = gatherTerms{selection.ResourceCode, gatherCap, int64(gatherRecovery / time.Second)}
	}
	if weighted {
		out.snapshot.Formula = mistBattleWeightedVersion
		out.snapshot.Troops = troops
		out.snapshot.Troop, out.snapshot.Code, out.snapshot.Attack, out.snapshot.Defense = 0, "", 0, 0
		out.snapshot.Carry, out.snapshot.Upkeep = 0, 0
		out.snapshot.FullCarry, out.snapshot.TeamUpkeep = totals.Carry, totals.Upkeep
		out.snapshot.CampDefense = mistCampDefenseV3(camp)
	}
	key, err := commandKey("", struct {
		World, Member, Source, Tile, Target int64
		Selection                           MarchSelection
		Terms                               marchSnapshot
	}{t.World, state.Member, t.City, tile, target.ID, selection, out.snapshot})
	mode := modeAttack
	if selection.Scout {
		mode = modeScout
	} else if selection.Mode != "" {
		mode = selection.Mode
	}
	out.preview = MarchPreview{
		Formula: out.snapshot.Formula,
		Mode:    mode,
		Scout:   selection.Scout, Used: slots.used, Limit: slots.limit, BreaksProtection: breaksProtection, Target: target.ID, TargetType: selection.TargetType, CampCode: camp.Code, CampName: camp.Name,
		X: selection.X, Y: selection.Y, Quantity: totals.Quantity, Remaining: left,
		Seconds: terms.Seconds, MaxCarry: terms.MaxCarry, Upkeep: upkeep, Arrival: terms.Arrival, ExpectedReturn: terms.ExpectedReturn, Version: key.hash,
	}
	if weighted {
		out.preview.TeamUpkeep, out.preview.Speed = totals.Upkeep, totals.Speed
		out.preview.AttackInf, out.preview.AttackCav = totals.Inf, totals.Cav
		for _, troop := range troops {
			out.preview.Troops = append(out.preview.Troops, marchTroopQuote{troop.Troop, MarchTroopSelection{troop.Code, troop.Quantity}, remaining[troop.Troop]})
		}
	}
	if selection.Mode == modeGather {
		out.preview.ResourceCode = selection.ResourceCode
		out.preview.GatherCap = gatherCap
		out.preview.GatherAmount = min(gatherCap, terms.MaxCarry)
	}
	return out, err
}

func (s *GameService) MarchPreview(ctx context.Context, t MarchTarget, selection MarchSelection) (MarchPreview, error) {
	if t.World <= 0 || t.Player <= 0 || t.City <= 0 || !selection.normalize() {
		return MarchPreview{}, ErrInvalid
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return MarchPreview{}, err
	}
	defer tx.Rollback()
	var row citystate.Record
	var clock time.Time
	var global sql.NullTime
	err = tx.QueryRowContext(ctx, stateReadSQL, t.World, MistRuleset, t.City, t.World, t.Player).
		Scan(append([]any{&clock, &global}, row.Dest()...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return MarchPreview{}, ErrForbidden
	}
	if err != nil {
		return MarchPreview{}, err
	}
	if err = row.Decode(); err != nil {
		return MarchPreview{}, err
	}
	w, err := loadMarchWorld(ctx, tx, t)
	if err != nil {
		return MarchPreview{}, err
	}
	now, err := s.businessTime(ctx, tx)
	if err != nil {
		return MarchPreview{}, err
	}
	now = now.Truncate(time.Second)
	w.Through = sql.NullTime{Time: row.Economy.SettledAt, Valid: true}
	if err = w.commandAt(now); err != nil {
		return MarchPreview{}, err
	}
	if global.Valid && !global.Time.After(now) || row.Due.Valid && !row.Due.Time.After(now) {
		return MarchPreview{}, ErrBacklog
	}
	p, err := makeMarchPlan(ctx, tx, t, w, row.State, selection, now)
	if err != nil {
		return MarchPreview{}, err
	}
	if selection.singleCity() {
		return p.preview, nil
	}
	if selection.Plan != 0 {
		planned, err := operationWaveForMarch(ctx, tx, t.World, row.Member, p.preview.Target, p.snapshot.TargetOccupation, selection, now, false)
		if err != nil {
			return MarchPreview{}, err
		}
		p.preview.PlannedArrival = &planned
	}
	h, err := head(ctx, tx, t.World, p.preview.Target, w.Code)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return MarchPreview{}, err
	}
	if err == nil && !h.Due.After(now) {
		return MarchPreview{}, ErrBacklog
	}
	return p.preview, nil
}

type marchSlots struct{ used, limit, next int }

// Both preview and admission read the authoritative rows. Admission holds the
// source lock. Count high numbered slots too when a world lowers its limits.
func loadMarchSlots(ctx context.Context, tx *sql.Tx, t MarchTarget, state citystate.State, tile int64, selection MarchSelection) (marchSlots, error) {
	scout := selection.Scout
	var out marchSlots
	var pending bool
	if err := tx.QueryRowContext(ctx, `SELECT IF(?,scout_limit,attack_limit),
 EXISTS(SELECT 1 FROM army_march WHERE world_id=? AND world_player_id=? AND outbound_attack_tile=?)
 FROM game_world WHERE id=?`, scout, t.World, state.Member, tile, t.World).Scan(&out.limit, &pending); err != nil {
		return out, err
	}
	if !scout && pending {
		return out, ErrMarchPending
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,is_scout,march_slot,march_type FROM army_march
 WHERE world_id=? AND active_source_city_id=? ORDER BY id`, t.World, t.City)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	active := state.March.All()
	used := make(map[int]bool)
	for rows.Next() {
		var id int64
		var isScout bool
		var slot, kind int
		if err = rows.Scan(&id, &isScout, &slot, &kind); err != nil {
			return out, err
		}
		if len(active) == 0 || active[0].ID != id || active[0].Scout != isScout {
			return out, fmt.Errorf("march slot differs from projection")
		}
		active = active[1:]
		if selection.Mode == modeGather && kind == gatherMarchType {
			return out, ErrGatherBusy
		}
		if isScout == scout {
			used[slot] = true
		}
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	if len(active) != 0 {
		return out, fmt.Errorf("missing march slot")
	}
	out.used = len(used)
	if out.used >= out.limit {
		return out, ErrMarchFull
	}
	out.next = 1
	for used[out.next] {
		out.next++
	}
	return out, nil
}
