package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

var ErrTrainingDisabled = errors.New("training intake disabled")

type TrainingTarget struct{ World, Player, City int64 }

type TrainingPreview struct {
	Options      []TrainingOption `json:"options"`
	Option       TrainingOption   `json:"option"`
	Quantity     int64            `json:"quantity"`
	Max          int64            `json:"max_quantity"`
	Reasons      []string         `json:"limits"`
	Facility     int              `json:"facility_level"`
	Cost         models.Goods     `json:"cost"`
	UnitSeconds  int64            `json:"unit_seconds"`
	Finish       *time.Time       `json:"finish_at"`
	Version      string           `json:"quote_version"`
	CropNet      int64            `json:"crop_net_per_hour,string"`
	CropAfter    *int64           `json:"crop_net_after_training_per_hour,string"`
	CropCapacity int64            `json:"crop_capacity_per_hour,string"`
}

type TrainingOption struct {
	Code         string         `json:"code"`
	Name         string         `json:"name"`
	Cost         models.Goods   `json:"unit_cost"`
	Upkeep       int64          `json:"unit_upkeep_per_hour,string"`
	Requirements map[string]int `json:"requirements"`
}

type trainingConfig struct {
	id, facility int64
	definition   mistTroopDefinition
	option       TrainingOption
}

type trainingPlan struct {
	preview  TrainingPreview
	terms    mistTrainingTerms
	config   trainingConfig
	snapshot models.TrainingSnapshot
	settled  models.MistEconomy
	limit    mistTrainingLimit
}

func validTrainingCode(code string) bool {
	if len(code) == 0 || len(code) > 32 {
		return false
	}
	for _, c := range code {
		if !(c >= 'a' && c <= 'z') && !(c >= '0' && c <= '9') && c != '_' {
			return false
		}
	}
	return true
}

func (t TrainingTarget) check() error {
	if t.World <= 0 || t.City <= 0 || t.Player <= 0 {
		return ErrInvalid
	}
	return nil
}

func trainingConfigs(ctx context.Context, tx *sql.Tx, s citystate.State) ([]trainingConfig, error) {
	rows, err := tx.QueryContext(ctx, `SELECT t.id,t.code,t.name,t.cost,t.train_seconds,t.upkeep_crop_per_hour,
 t.requirements,t.training_building_type_id,b.code,t.unit_class
 FROM cfg_troop t JOIN cfg_building b ON b.id=t.training_building_type_id AND b.ruleset_id=t.ruleset_id
 AND (b.faction_id IS NULL OR b.faction_id=t.faction_id)
 WHERE t.ruleset_id=? AND t.faction_id=? ORDER BY t.id`, s.Rule, s.Faction)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var configs []trainingConfig
	for rows.Next() {
		var config trainingConfig
		var cost, requirement []byte
		d := &config.definition
		if err = rows.Scan(&config.id, &d.Code, &d.Name, &cost, &d.BaseSeconds, &d.Upkeep, &requirement,
			&config.facility, &d.Facility, &d.UnitClass); err != nil {
			return nil, err
		}
		config.option.Code, config.option.Name, config.option.Upkeep = d.Code, d.Name, d.Upkeep
		if err = decode(cost, &d.Cost); err != nil {
			return nil, err
		}
		if err = decode(requirement, &config.option.Requirements); err != nil {
			return nil, err
		}
		d.RequiredLevel = config.option.Requirements[d.Facility]
		if !mistTrainingFacility(d.UnitClass, d.Facility) || d.RequiredLevel != 1 || len(config.option.Requirements) != 1 ||
			!validTrainingCode(d.Code) || d.Name == "" || d.Upkeep <= 0 {
			return nil, fmt.Errorf("invalid published training configuration")
		}
		config.option.Cost = d.Cost
		configs = append(configs, config)
	}
	return configs, rows.Err()
}

func loadTrainingWorld(ctx context.Context, tx *sql.Tx, t TrainingTarget) (w world, enabled bool, err error) {
	err = tx.QueryRowContext(ctx, `SELECT w.ruleset_id,r.code,w.status,w.speed_multiplier,w.start_at,w.end_at,
 (w.training_enabled=1)
 FROM game_world w JOIN cfg_ruleset r ON r.id=w.ruleset_id AND r.status=1 WHERE w.id=?`, t.World).
		Scan(&w.Ruleset, &w.Code, &w.Status, &w.Speed, &w.Start, &w.End, &enabled)
	return
}

// Project the active building at its target level, using the same effects as
// building completion. A level zero construction has no present effect.
func trainingCrop(ctx context.Context, tx *sql.Tx, s citystate.State, city int64) (mistTrainingCrop, error) {
	upkeep, err := s.Upkeep()
	if err != nil || s.Economy.Rate.Crop < 0 || s.Economy.Rate.Crop > math.MaxInt64-upkeep {
		return mistTrainingCrop{}, fmt.Errorf("invalid city crop state")
	}
	current := s.Economy.Rate.Crop + upkeep
	crop := mistTrainingCrop{Current: current, AfterBuilding: current, Upkeep: upkeep, Reserved: s.Reserved()}
	if s.Active == nil {
		return crop, nil
	}
	sites, err := citystate.ReadSites(ctx, tx, city, s.Rule)
	if err != nil {
		return crop, err
	}
	for i, site := range sites {
		if site.ID != s.Active.BuildingID {
			continue
		}
		target, err := loadMistUpgrade(ctx, tx, s.Rule, s.Faction, SiteCommand{site.Slot, site.Code, s.Active.TargetLevel})
		if err != nil {
			return crop, err
		}
		sites[i].Level = s.Active.TargetLevel
		sites[i].Population = target.level.effect.Population
		sites[i].Value = target.level.effect.Value
		projected, err := s.Economy.WithSites(sites)
		if err != nil {
			return crop, err
		}
		crop.AfterBuilding = projected.Rate.Crop
		return crop, nil
	}
	return crop, fmt.Errorf("active construction missing from city")
}

func (svc *GameService) makeTrainingPlan(ctx context.Context, tx *sql.Tx, t TrainingTarget, s citystate.State, now time.Time, code string, quantity int64) (trainingPlan, error) {
	var p trainingPlan
	configs, err := trainingConfigs(ctx, tx, s)
	if err != nil {
		return p, err
	}
	for _, config := range configs {
		p.preview.Options = append(p.preview.Options, config.option)
		if config.definition.Code == code {
			p.config = config
		}
	}
	if p.config.id == 0 {
		return p, ErrForbidden
	}
	p.preview.Option, p.preview.Quantity = p.config.option, quantity
	p.preview.Reasons = []string{}
	p.preview.CropNet = s.Economy.Rate.Crop
	for _, b := range s.Buildings {
		if b.TypeID == p.config.facility {
			p.preview.Facility = max(p.preview.Facility, b.Level)
		}
	}
	if p.preview.Facility < p.config.definition.RequiredLevel {
		p.preview.Reasons = []string{"missing_prerequisite"}
		return p, nil
	}
	var effect mistEffect
	var raw []byte
	if err := tx.QueryRowContext(ctx, "SELECT effects FROM cfg_building_level WHERE building_type_id=? AND level=?",
		p.config.facility, p.preview.Facility).Scan(&raw); err != nil {
		return p, err
	}
	if err := decode(raw, &effect); err != nil {
		return p, err
	}
	if p.terms, err = prepareMistTrainingTerms(p.config.definition, effect.TrainPermille, quantity); err != nil {
		return p, err
	}
	crop, err := trainingCrop(ctx, tx, s, t.City)
	if err != nil {
		return p, err
	}
	if p.settled, err = s.Economy.At(now); err != nil {
		return p, err
	}
	p.limit, err = mistTrainingAvailability(p.settled.Balance, crop, p.config.definition, s.Training != nil)
	if err != nil {
		return p, err
	}
	p.preview.Max, p.preview.Reasons = p.limit.Max, p.limit.Reasons
	p.preview.Cost, p.preview.UnitSeconds = p.terms.Cost, p.terms.UnitSeconds
	p.preview.CropCapacity = min(crop.Current, crop.AfterBuilding) - crop.Upkeep
	if p.terms.Upkeep <= p.preview.CropNet {
		net := p.preview.CropNet - p.terms.Upkeep
		p.preview.CropAfter = &net
	}
	finish := now.Add(time.Duration(p.terms.Seconds) * time.Second)
	if finish.Year() > 9999 {
		return p, ErrInvalid
	}
	p.preview.Finish = &finish
	// G06.2: the normal service still exposes only a quote; a package-private
	// integration fixture can exercise real admission and completion.
	if p.config.definition.UnitClass == 3 && !svc.g06CavalryValidation {
		p.preview.Max = 0
		p.preview.Reasons = append(p.preview.Reasons, "troop_pending")
		return p, nil
	}
	p.snapshot = models.TrainingSnapshot{Version: 1, Rules: s.Published, Facility: p.config.facility,
		Level: p.preview.Facility, Permille: effect.TrainPermille, UnitSeconds: p.terms.UnitSeconds, Upkeep: p.config.definition.Upkeep}
	key, err := commandKey("", struct {
		World, City, Rule, Troop, Quantity int64
		Snapshot                           models.TrainingSnapshot
		Cost                               models.Goods
	}{t.World, t.City, s.Rule, p.config.id, quantity, p.snapshot, p.terms.Cost})
	p.preview.Version = key.hash
	return p, err
}

func (s *GameService) TrainingPreview(ctx context.Context, t TrainingTarget, code string, quantity int64) (TrainingPreview, error) {
	var out TrainingPreview
	if t.check() != nil || !validTrainingCode(code) || quantity < 1 || quantity > mistTrainingBatchLimit {
		return out, ErrInvalid
	}
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var row citystate.Record
	var ref time.Time
	var global sql.NullTime
	err = tx.QueryRowContext(ctx, stateReadSQL, t.World, MistRuleset, t.City, t.World, t.Player).
		Scan(append([]any{&ref, &global}, row.Dest()...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrForbidden
	}
	if err != nil {
		return out, err
	}
	if err = row.Decode(); err != nil {
		return out, err
	}
	w, enabled, err := loadTrainingWorld(ctx, tx, t)
	if err != nil {
		return out, err
	}
	if !enabled {
		return out, ErrTrainingDisabled
	}
	now, err := s.businessTime(ctx, tx)
	if err != nil {
		return out, err
	}
	now = now.Truncate(time.Second)
	w.Through = sql.NullTime{Time: row.Economy.SettledAt, Valid: true}
	if err = w.commandAt(now); err != nil {
		return out, err
	}
	if global.Valid && !global.Time.After(now) || row.Due.Valid && !row.Due.Time.After(now) {
		return out, ErrBacklog
	}
	p, err := s.makeTrainingPlan(ctx, tx, t, row.State, now, code, quantity)
	return p.preview, err
}
