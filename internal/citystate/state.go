// Package citystate builds the bounded, transactionally maintained view of a mist city.
package citystate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"my-clan-wars/internal/sqlstats"
	"my-clan-wars/models"
)

const Ruleset = "mist-economy-v1"

var starterFields = [...]string{"wood", "crop", "iron", "wood", "clay", "wood", "crop", "iron", "crop", "clay", "iron", "clay", "wood", "crop", "crop", "iron", "clay", "crop"}

const (
	mainSlot  = 29
	rallySlot = 30
	wallSlot  = 40
)

func StarterFields() [18]string { return starterFields }
func ValidSlot(slot int, code string) bool {
	if slot < 1 || slot > wallSlot {
		return false
	}
	if slot <= len(starterFields) {
		return code == starterFields[slot-1]
	}
	switch slot {
	case mainSlot:
		return code == "main"
	case rallySlot:
		return code == "rally"
	case wallSlot:
		return code == "wall"
	}
	switch code {
	case "main", "rally", "wall", "wood", "clay", "iron", "crop":
		return false
	}
	return true
}

type Effect struct {
	TrainPermille int64     `json:"train_permille,omitempty"`
	WallDefense   int64     `json:"wall_defense_permille,omitempty"`
	WallFlat      int64     `json:"wall_flat_defense,omitempty"`
	Hide          int64     `json:"hide_per_resource_micro,omitempty"`
	Population    int64     `json:"population"`
	Value         int64     `json:"value"`
	Seconds       [20]int64 `json:"seconds_by_main"`
}

type Building struct {
	models.Building
	TypeID int64 `json:"type_id,string"`
}

type State struct {
	World               int64 `json:"World,string"`
	Member              int64 `json:"Member,string"`
	Player              int64 `json:"Player,string"`
	Faction             int64 `json:"Faction,string"`
	Rule                int64 `json:"Rule,string"`
	Published           time.Time
	Economy             models.MistEconomy
	Governance          models.Governance
	ReinforcementUpkeep int64 `json:"reinforcement_upkeep,string,omitempty"`
	TransferUpkeep      int64 `json:"transfer_upkeep,string,omitempty"`
	Buildings           []Building
	Training            *models.TrainingOrder  `json:"training,omitempty"`
	March               *models.MarchGroup     `json:"active_march,omitempty"`
	Garrison            []models.GarrisonTroop `json:"garrison,omitempty"`
	Active              *models.Order
	Due                 sql.NullTime
	Revision            int64 `json:"Revision,string"`
}

// No HTTP projection here: balances and carries always belong to SettledAt.
func (s *State) Validate() error {
	if !s.Governance.Valid() || s.Governance.Effective.Valid && s.Governance.Effective.Time.After(s.Economy.SettledAt) {
		return errors.New("invalid city governance")
	}
	if s.World <= 0 || s.Member <= 0 || s.Player <= 0 || s.Faction <= 0 || s.Rule <= 0 || s.Published.IsZero() || s.Revision < 1 || len(s.Buildings) < 18 || len(s.Buildings) > 40 {
		return errors.New("incomplete city state")
	}
	last := 0
	ids := make(map[int64]bool, len(s.Buildings))
	matched := s.Active == nil
	for i, b := range s.Buildings {
		if b.ID <= 0 || ids[b.ID] || b.TypeID <= 0 || b.Slot <= last || (i < 18 && b.Slot != i+1) || b.Code == "" || !ValidSlot(b.Slot, b.Code) || b.Level < 0 || b.Level > 20 {
			return errors.New("invalid city state building")
		}
		ids[b.ID] = true
		last = b.Slot
		if a := s.Active; a != nil && a.BuildingID == b.ID {
			matched = a.ID > 0 && a.Status == 0 && a.TargetLevel == b.Level+1 && a.TargetLevel <= 20 && a.FinishAt.After(a.StartAt) && s.Due.Valid && !s.Due.Time.After(a.FinishAt)
		}
	}
	if !matched {
		return errors.New("invalid city state order")
	}
	return s.validateTraining()
}

func ActiveOrder(ctx context.Context, tx *sql.Tx, worldID, cityID int64) (*models.Order, error) {
	rows, err := tx.QueryContext(sqlstats.Stage(ctx, "orders"), `SELECT o.id,o.building_id,o.target_level,o.status,o.start_at,o.finish_at,cb.id
 FROM game_order o LEFT JOIN city_building cb ON cb.id=o.building_id AND cb.city_id=o.city_id
 WHERE o.city_id=? AND o.world_id=? AND o.queue_type=1 AND o.status=0 LIMIT 2`, cityID, worldID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out *models.Order
	for rows.Next() {
		if out != nil {
			return nil, fmt.Errorf("multiple active building orders")
		}
		out = new(models.Order)
		var building int64
		if err := rows.Scan(&out.ID, &out.BuildingID, &out.TargetLevel, &out.Status, &out.StartAt, &out.FinishAt, &building); err != nil {
			return nil, err
		}
	}
	return out, rows.Err()
}

// ReadSites is the source of truth for migration and business writes.
func ReadSites(ctx context.Context, tx *sql.Tx, city, rule int64) ([]models.Site, error) {
	return readSites(ctx, tx, city, rule, nil)
}
func readSites(ctx context.Context, tx *sql.Tx, city, rule int64, m *Memory) ([]models.Site, error) {
	rows, err := tx.QueryContext(sqlstats.Stage(ctx, "sites"), `SELECT cb.id,cb.building_type_id,cb.slot_no,b.code,cb.level,b.ruleset_id,l.effects
 FROM city_building cb JOIN city c ON c.id=cb.city_id JOIN world_player wp ON wp.id=c.world_player_id AND wp.world_id=c.world_id
 LEFT JOIN cfg_building b ON b.id=cb.building_type_id AND (b.faction_id IS NULL OR b.faction_id=wp.faction_id)
 LEFT JOIN cfg_building_level l ON l.building_type_id=b.id AND l.level=cb.level
 WHERE cb.city_id=? ORDER BY cb.slot_no`, city)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sites []models.Site
	for rows.Next() {
		var p models.Site
		var actual int64
		var raw []byte
		if err = rows.Scan(&p.ID, &p.TypeID, &p.Slot, &p.Code, &p.Level, &actual, &raw); err != nil {
			return nil, err
		}
		if actual != rule || !ValidSlot(p.Slot, p.Code) || (len(sites) < 18 && p.Slot != len(sites)+1) {
			return nil, errors.New("invalid site or faction")
		}
		if p.Slot <= 18 {
			p.Value = 3
		}
		if p.Level > 0 {
			e, err := m.decode(p, raw)
			if err != nil {
				return nil, err
			}
			p.Population, p.Value = e.Population, e.Value
		}
		sites = append(sites, p)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(sites) < 18 {
		return nil, errors.New("incomplete mist fields")
	}
	return sites, nil
}

func (s *State) SetSites(sites []models.Site) error {
	return s.setSites(sites, nil)
}
func (s *State) setSites(sites []models.Site, m *Memory) error {
	r, err := m.withSites(s.Economy, sites)
	if err != nil {
		return err
	}
	upkeep, err := s.Upkeep()
	if err != nil || upkeep > 0 && r.Rate.Crop < upkeep {
		return fmt.Errorf("invalid city crop upkeep")
	}
	r.Rate.Crop -= upkeep
	if err := s.Governance.ApplyProduction(&r); err != nil {
		return err
	}
	s.Economy = r
	s.Buildings = make([]Building, len(sites))
	for i, p := range sites {
		s.Buildings[i] = Building{p.Building, p.TypeID}
	}
	return nil
}

const directNextEvent = `SELECT due_at FROM world_event WHERE world_id=? AND city_id=? AND status IN (0,2) ORDER BY due_at,priority,id LIMIT 1`

// CityCandidates excludes global events. The peer sentinel 0 is not a city.
const CityCandidates = `
 (SELECT id,due_at,priority FROM world_event WHERE world_id=? AND city_id=? AND status=0 ORDER BY due_at,priority,id LIMIT 1) UNION ALL
 (SELECT id,due_at,priority FROM world_event WHERE world_id=? AND city_id=? AND status=2 ORDER BY due_at,priority,id LIMIT 1) UNION ALL
 (SELECT id,due_at,priority FROM world_event WHERE world_id=? AND peer_city_id=? AND peer_city_id>0 AND status=0 ORDER BY due_at,priority,id LIMIT 1) UNION ALL
 (SELECT id,due_at,priority FROM world_event WHERE world_id=? AND peer_city_id=? AND peer_city_id>0 AND status=2 ORDER BY due_at,priority,id LIMIT 1)`
const NextEvent = "SELECT due_at FROM (" + CityCandidates + ") AS candidate ORDER BY due_at LIMIT 1"

func (s *State) readDue(ctx context.Context, tx *sql.Tx, city int64, paired bool) error {
	q, args := directNextEvent, []any{s.World, city}
	if paired {
		q, args = NextEvent, []any{s.World, city, s.World, city, s.World, city, s.World, city}
	}
	err := tx.QueryRowContext(sqlstats.Stage(ctx, "city_head"), q, args...).Scan(&s.Due)
	if errors.Is(err, sql.ErrNoRows) {
		s.Due = sql.NullTime{}
		return nil
	}
	return err
}

// Derive reads validated relations, not the redundant columns. The caller owns
// the city's locks or runs a quiesced backfill.
func Derive(ctx context.Context, tx *sql.Tx, city int64, r models.MistEconomy) (State, error) {
	var g models.Governance
	if err := tx.QueryRowContext(ctx, "SELECT governance_mode,governance_effective_at,governance_version FROM city_mist_stock WHERE city_id=?", city).Scan(&g.Mode, &g.Effective, &g.Version); err != nil {
		return State{}, err
	}
	return derive(ctx, tx, city, r, true, g)
}

func derive(ctx context.Context, tx *sql.Tx, city int64, r models.MistEconomy, training bool, g models.Governance) (State, error) {
	s := State{Revision: 1, Economy: r, Governance: g}
	err := tx.QueryRowContext(ctx, `SELECT c.world_id,wp.id,p.id,f.id,r.id,r.published_at
 FROM city c JOIN game_world w ON w.id=c.world_id
 JOIN cfg_ruleset r ON r.id=w.ruleset_id AND r.status=1 AND r.code=?
 JOIN world_player wp ON wp.id=c.world_player_id AND wp.world_id=w.id AND wp.ruleset_id=r.id
 JOIN player p ON p.id=wp.player_id JOIN cfg_faction f ON f.id=wp.faction_id AND f.ruleset_id=r.id
 JOIN map_tile t ON t.id=c.tile_id AND t.world_id=w.id WHERE c.id=?`, Ruleset, city).Scan(&s.World, &s.Member, &s.Player, &s.Faction, &s.Rule, &s.Published)
	if err != nil {
		return s, err
	}
	if training {
		if err = tx.QueryRowContext(ctx, "SELECT "+fmt.Sprintf(reinforcementUpkeep, "?", "?")+","+transferUpkeep,
			s.World, city, s.World, city).Scan(&s.ReinforcementUpkeep, &s.TransferUpkeep); err != nil {
			return s, err
		}
	}
	return s.deriveDetails(ctx, tx, city, training, nil, false)
}

// DeriveBattle requires the identity joins of the ordered city locks and
// proof that this arrival is the first event for both queues in this tx.
// Reconstruct all mutable details independently of the stock projection.
func DeriveBattle(ctx context.Context, tx *sql.Tx, city int64, locked State, arrival time.Time, m *Memory) (State, error) {
	s := State{World: locked.World, Member: locked.Member, Player: locked.Player, Faction: locked.Faction, Rule: locked.Rule, Published: locked.Published, Revision: 1, Economy: locked.Economy, Governance: locked.Governance, ReinforcementUpkeep: locked.ReinforcementUpkeep, Due: sql.NullTime{Time: arrival, Valid: true}}
	s.TransferUpkeep = locked.TransferUpkeep
	empty := m != nil && !m.warmAssets() && locked.Active == nil && locked.Training == nil && locked.March == nil && len(locked.Garrison) == 0
	if empty {
		// A single indexed authority read proves the absence of all dynamic
		// relations. No inference from the cached revision or event second.
		var present bool
		err := tx.QueryRowContext(sqlstats.Stage(ctx, "battle_empty_details"), `SELECT EXISTS(SELECT 1 FROM city_troop WHERE city_id=?) OR EXISTS(SELECT 1 FROM game_order WHERE city_id=? AND world_id=? AND queue_type=1 AND status=0) OR EXISTS(SELECT 1 FROM game_order WHERE city_id=? AND queue_type=2 AND status=0) OR EXISTS(SELECT 1 FROM army_march WHERE world_id=? AND active_source_city_id=?)`, city, city, s.World, city, s.World, city).Scan(&present)
		if err != nil {
			return s, err
		}
		if present {
			return s, errors.New("empty city projection differs from authority")
		}
	}
	return s.deriveDetails(ctx, tx, city, true, m, empty)
}

func (s State) deriveDetails(ctx context.Context, tx *sql.Tx, city int64, training bool, m *Memory, empty bool) (State, error) {
	m.bind(s)
	sites, err := m.readBattleSites(ctx, tx, city, s.Rule)
	if err != nil {
		return s, err
	}
	if training && !empty {
		if err = m.deriveBattleAssets(ctx, tx, city, &s); err != nil {
			return s, err
		}
	}
	if err = s.setSites(sites, m); err != nil {
		return s, err
	}
	if !training && !empty {
		if s.Active, err = ActiveOrder(ctx, tx, s.World, city); err != nil {
			return s, err
		}
	}
	if !s.Due.Valid {
		if err = s.readDue(ctx, tx, city, training); err != nil {
			return s, err
		}
	}
	if err = s.Validate(); err != nil {
		return s, err
	}
	if training {
		m.rememberAssets(s)
	}
	return s, nil
}

func (s State) values(includeBuildings bool) (string, any, error) {
	if err := s.Validate(); err != nil {
		return "", nil, err
	}
	var b []byte
	if includeBuildings {
		var err error
		b, err = json.Marshal(s.Buildings)
		if err != nil || len(b) > 16384 {
			return "", nil, errors.New("invalid buildings payload")
		}
	}
	if s.Active == nil {
		return string(b), nil, nil
	}
	a, err := json.Marshal(s.Active)
	return string(b), string(a), err
}
