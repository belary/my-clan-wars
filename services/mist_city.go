package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/internal/sqlstats"
	"my-clan-wars/models"
	"sort"
)

// The stock timestamp is the city watermark; every successful command or
// completion in this scope must persist its settlement (including zero gain).
// Slots 1..18 match the resource screen. Village lot N is slot 18+N.
var starterFields = citystate.StarterFields()

const (
	mainSlot  = 29
	rallySlot = 30
	wallSlot  = 40
)

type SiteCommand struct {
	Slot        int
	Code        string
	TargetLevel int
}

var (
	ErrCrop         = errors.New("insufficient free crop")
	ErrPrerequisite = errors.New("building prerequisites not met")
	ErrSite         = errors.New("invalid or occupied site")
)

func initMistBuildings(ctx context.Context, tx *sql.Tx, ruleset, city int64) error {
	add := func(slot int, code string, level int) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO city_building(city_id,building_type_id,slot_no,instance_no,level)
   SELECT ?,id,?,?,? FROM cfg_building WHERE ruleset_id=? AND code=? AND faction_id IS NULL`, city, slot, instanceNo(code, slot), level, ruleset, code)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return fmt.Errorf("missing initial building %s", code)
		}
		return nil
	}
	for i, code := range starterFields {
		if err := add(i+1, code, 0); err != nil {
			return err
		}
	}
	for _, p := range []struct {
		slot int
		code string
	}{{24, "warehouse"}, {25, "granary"}, {mainSlot, "main"}} {
		if err := add(p.slot, p.code, 1); err != nil {
			return err
		}
	}
	return nil
}
func initMistCity(ctx context.Context, tx *sql.Tx, world, ruleset, city int64, now time.Time) error {
	const stock = 750 * models.Unit
	return initMistCityWithGoods(ctx, tx, world, ruleset, city, models.Goods{Wood: stock, Clay: stock, Iron: stock, Crop: stock}, now)
}

func initMistCityWithGoods(ctx context.Context, tx *sql.Tx, world, ruleset, city int64, goods models.Goods, now time.Time) error {
	if err := initMistBuildings(ctx, tx, ruleset, city); err != nil {
		return err
	}
	initial := models.MistEconomy{Balance: goods, SettledAt: now}
	if err := citystate.Insert(ctx, tx, city, initial); err != nil {
		return err
	}
	return models.MistLedger(ctx, tx, world, city, 3, city, 1, 5, models.Goods{}, goods, now)
}

func instanceNo(code string, slot int) int {
	switch code {
	case "wood", "clay", "iron", "crop", "warehouse", "granary", "hide":
		return slot
	}
	return 0
}

// Detail path remains available for comparing the materialized row.
func mistStateWithCatalog(ctx context.Context, tx *sql.Tx, city, ruleset int64, catalog *readCatalog) (models.MistEconomy, []models.Site, error) {
	r, err := models.LoadMist(sqlstats.Stage(ctx, "stock"), tx, city)
	if err != nil {
		return r, nil, err
	}
	query := `SELECT cb.id,cb.slot_no,b.code,cb.level,b.ruleset_id,l.effects
 FROM city_building cb JOIN city c ON c.id=cb.city_id JOIN world_player wp ON wp.id=c.world_player_id AND wp.world_id=c.world_id
 LEFT JOIN cfg_building b ON b.id=cb.building_type_id AND (b.faction_id IS NULL OR b.faction_id=wp.faction_id)
 LEFT JOIN cfg_building_level l ON l.building_type_id=b.id AND l.level=cb.level
 WHERE cb.city_id=? ORDER BY cb.slot_no`
	if catalog != nil {
		query = `SELECT id,slot_no,building_type_id,level FROM city_building WHERE city_id=? ORDER BY slot_no`
	}
	rows, err := tx.QueryContext(sqlstats.Stage(ctx, "sites"), query, city)
	if err != nil {
		return r, nil, err
	}
	defer rows.Close()
	var sites []models.Site
	fields := 0
	for rows.Next() {
		var p models.Site
		var rule int64
		var effects []byte
		if catalog != nil {
			var id int64
			if err = rows.Scan(&p.ID, &p.Slot, &id, &p.Level); err != nil {
				return r, nil, err
			}
			p.Code = catalog.codes[id]
			if p.Code == "" {
				return r, nil, fmt.Errorf("unavailable mist building")
			}
			rule = ruleset
		} else if err = rows.Scan(&p.ID, &p.Slot, &p.Code, &p.Level, &rule, &effects); err != nil {
			return r, nil, err
		}
		if rule != ruleset || !citystate.ValidSlot(p.Slot, p.Code) {
			return r, nil, fmt.Errorf("mist site invariant violated")
		}
		if p.Slot <= len(starterFields) {
			fields++
			p.Value = 3
		}
		if p.Level > 0 && catalog != nil {
			levels := catalog.definitions[p.Code].Levels
			if p.Level > len(levels) {
				return r, nil, fmt.Errorf("missing mist level")
			}
			info := levels[p.Level-1]
			p.Population, p.Value = info.Population, info.Value
		} else if p.Level > 0 {
			var e mistEffect
			if err = decode(effects, &e); err != nil {
				return r, nil, err
			}
			p.Population, p.Value = e.Population, e.Value
		}
		sites = append(sites, p)
	}
	if err = rows.Err(); err != nil {
		return r, nil, err
	}
	if fields != len(starterFields) {
		return r, nil, fmt.Errorf("incomplete mist fields")
	}
	r, err = r.WithSites(sites)
	return r, sites, err
}

type mistUpgrade struct {
	typeID  int64
	costRaw []byte
	level   mistLevel
	req     map[string]int
}

func loadMistUpgrade(ctx context.Context, tx *sql.Tx, ruleset, faction int64, c SiteCommand) (mistUpgrade, error) {
	var u mistUpgrade
	var req, effect []byte
	err := tx.QueryRowContext(ctx, `SELECT b.id,b.requirements,l.cost,l.effects
 FROM cfg_building b JOIN cfg_building_level l ON l.building_type_id=b.id
 WHERE b.ruleset_id=? AND BINARY b.code=? AND (b.faction_id IS NULL OR b.faction_id=?) AND l.level=? AND l.level<=b.max_level`, ruleset, c.Code, faction, c.TargetLevel).Scan(&u.typeID, &req, &u.costRaw, &effect)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrInvalid
	}
	if err != nil {
		return u, err
	}
	if err = decode(req, &u.req); err != nil {
		return u, err
	}
	if err = decode(u.costRaw, &u.level.cost); err != nil {
		return u, err
	}
	if err = decode(effect, &u.level.effect); err != nil {
		return u, err
	}
	for _, v := range u.level.cost.Array() {
		if v <= 0 {
			return u, fmt.Errorf("invalid mist cost")
		}
	}
	return u, nil
}

func checkMistUpgrade(r models.MistEconomy, sites []models.Site, c SiteCommand, u mistUpgrade) (int64, int64, error) {
	return checkMistUpgradeWithTroops(r, sites, c, u, 0, 0)
}

func checkMistUpgradeWithTroops(r models.MistEconomy, sites []models.Site, c SiteCommand, u mistUpgrade, upkeep, reserved int64) (int64, int64, error) {
	var existing models.Building
	highest := make(map[string]int)
	warehouses, occupied := 0, 0
	var projected []models.Site
	for _, p := range sites {
		highest[p.Code] = max(highest[p.Code], p.Level)
		if p.Code == "warehouse" {
			warehouses++
		}
		if p.Slot > 18 && p.Slot != rallySlot && p.Slot != wallSlot {
			occupied++
		}
		if p.Slot == c.Slot {
			existing = p.Building
		} else {
			projected = append(projected, p)
		}
	}
	if existing.ID != 0 && existing.Code != c.Code || existing.Level+1 != c.TargetLevel {
		return 0, 0, ErrSite
	}
	if existing.ID == 0 {
		if c.Slot <= 18 || c.Slot == mainSlot {
			return 0, 0, ErrSite
		}
		if highest[c.Code] > 0 {
			switch c.Code {
			case "warehouse", "granary":
				if highest[c.Code] < 20 {
					return 0, 0, ErrPrerequisite
				}
			case "hide":
				if highest[c.Code] < 10 {
					return 0, 0, ErrPrerequisite
				}
			default:
				return 0, 0, ErrSite
			}
		}
		if occupied >= 19 && warehouses < 2 && c.Slot != wallSlot && c.Slot != rallySlot && c.Code != "warehouse" {
			return 0, 0, ErrSite
		}
	}
	for code, n := range u.req {
		if n < 1 || highest[code] < n {
			return 0, 0, ErrPrerequisite
		}
	}
	main := highest["main"]
	if main < 1 || main > 20 {
		return 0, 0, ErrInvalid
	}
	effect := u.level.effect
	seconds := effect.Seconds[main-1]
	if seconds <= 0 || seconds > 31536000 {
		return 0, 0, ErrInvalid
	}
	projected = append(projected, models.Site{Building: models.Building{Code: c.Code, Level: c.TargetLevel, Slot: c.Slot}, Population: effect.Population, Value: effect.Value})
	next, err := r.WithSites(projected)
	if err != nil {
		return 0, 0, err
	}
	exempt := c.Code == "crop" || ((c.Code == "mill" || c.Code == "bakery") && next.Rate.Crop > r.Rate.Crop+upkeep) ||
		((c.Code == "main" || c.Code == "warehouse" || c.Code == "granary") && c.TargetLevel <= 10 && r.BaseCrop >= 276*models.Unit)
	if next.Rate.Crop < 0 || next.Rate.Crop < models.Unit && !exempt {
		return 0, 0, ErrCrop
	}
	budget := mistTrainingCrop{Current: r.Rate.Crop + upkeep, AfterBuilding: next.Rate.Crop, Upkeep: upkeep, Reserved: reserved}
	if err := budget.checkConstruction(); err != nil {
		return 0, 0, err
	}
	return existing.ID, seconds, nil
}

func prepareMist(ctx context.Context, tx *sql.Tx, w world, now time.Time, worldID, cityID, faction int64, c SiteCommand) (buildPlan, error) {
	if !citystate.ValidSlot(c.Slot, c.Code) || len(c.Code) > 32 || strings.TrimSpace(c.Code) != c.Code || c.TargetLevel < 1 || c.TargetLevel > 20 {
		return buildPlan{}, ErrInvalid
	}
	var pending int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM game_order WHERE city_id=? AND status=0 AND queue_type=1", cityID).Scan(&pending); err != nil {
		return buildPlan{}, err
	}
	if pending > 0 {
		return buildPlan{}, ErrPending
	}
	u, err := loadMistUpgrade(ctx, tx, w.Ruleset, faction, c)
	if err != nil {
		return buildPlan{}, err
	}
	sites, err := citystate.ReadSites(ctx, tx, cityID, w.Ruleset)
	if err != nil {
		return buildPlan{}, err
	}
	if err = w.State.SetSites(sites); err != nil {
		return buildPlan{}, err
	}
	r := w.State.Economy
	upkeep, err := w.State.Upkeep()
	if err != nil {
		return buildPlan{}, err
	}
	id, seconds, err := checkMistUpgradeWithTroops(r, sites, c, u, upkeep, w.State.Reserved())
	if err != nil {
		return buildPlan{}, err
	}
	settled, err := r.At(now)
	if err != nil {
		return buildPlan{}, err
	}
	balance := settled.Balance.Array()
	for i, cost := range u.level.cost.Array() {
		if balance[i] < cost {
			return buildPlan{}, ErrFunds
		}
		balance[i] -= cost
	}
	newSite := id == 0
	if newSite {
		res, err := tx.ExecContext(ctx, "INSERT INTO city_building(city_id,building_type_id,slot_no,instance_no,level) VALUES(?,?,?,?,0)", cityID, u.typeID, c.Slot, instanceNo(c.Code, c.Slot))
		if err != nil {
			return buildPlan{}, err
		}
		id, err = res.LastInsertId()
		if err != nil {
			return buildPlan{}, err
		}
	}
	return buildPlan{id, c.TargetLevel - 1, u.costRaw, now, seconds, func(cmd int64, order models.Order) error {
		if err := models.MistLedger(ctx, tx, worldID, cityID, 1, cmd, 1, 1, r.Balance, settled.Balance, now); err != nil {
			return err
		}
		after := settled
		after.Balance = models.GoodsFrom(balance)
		if err := models.MistLedger(ctx, tx, worldID, cityID, 1, cmd, 2, 2, settled.Balance, after.Balance, now); err != nil {
			return err
		}
		if newSite {
			w.State.Buildings = append(w.State.Buildings, citystate.Building{Building: models.Building{ID: id, Code: c.Code, Slot: c.Slot}, TypeID: u.typeID})
			sort.Slice(w.State.Buildings, func(i, j int) bool { return w.State.Buildings[i].Slot < w.State.Buildings[j].Slot })
		}
		w.State.Economy = after
		w.State.Active = &order
		return w.State.Save(ctx, tx, cityID, newSite)
	}}, nil
}

// Settle through the effective second at the old rates. Only then derive
// the rates of the new level. The caller persists after closing the event.
func settleMistEvent(ctx context.Context, tx *sql.Tx, w *world, city, building int64, e event, effective time.Time, effects []byte) error {
	s := &w.State
	if s.Active == nil || s.Active.ID != e.Subject || s.Active.BuildingID != building {
		return fmt.Errorf("active order mismatch")
	}
	sites, err := citystate.ReadSites(ctx, tx, city, w.Ruleset)
	if err != nil {
		return err
	}
	r, err := s.Economy.WithSites(sites)
	if err != nil {
		return err
	}
	upkeep, err := s.Upkeep()
	if err != nil {
		return err
	}
	r.Rate.Crop -= upkeep
	if err := s.Governance.ApplyProduction(&r); err != nil {
		return err
	}
	settled, err := r.At(effective)
	if err != nil {
		return err
	}
	if err = models.MistLedger(ctx, tx, s.World, city, 2, e.ID, 1, 1, r.Balance, settled.Balance, effective); err != nil {
		return err
	}
	var next mistEffect
	if err = decode(effects, &next); err != nil {
		return err
	}
	for i, p := range sites {
		if p.ID == building {
			if p.Level+1 != s.Active.TargetLevel {
				return fmt.Errorf("target level mismatch")
			}
			sites[i].Level++
			sites[i].Population = next.Population
			sites[i].Value = next.Value
			s.Active = nil
			s.Economy = settled
			return s.SetSites(sites)
		}
	}
	return fmt.Errorf("building missing during completion")
}
