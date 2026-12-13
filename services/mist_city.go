package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"my-clan-wars/models"
)

// The stock timestamp is the city watermark; every successful command or
// completion in this scope must persist its settlement (including zero gain).
// Slots 1..18 match the resource screen. Village lot N is slot 18+N.
var starterFields = [...]string{"wood", "crop", "iron", "wood", "clay", "wood", "crop", "iron", "crop", "clay", "iron", "clay", "wood", "crop", "crop", "iron", "clay", "crop"}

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

func initMistCity(ctx context.Context, tx *sql.Tx, world, ruleset, city int64, now time.Time) error {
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
	const stock = 750 * models.Unit
	_, err := tx.ExecContext(ctx, `INSERT INTO city_mist_stock(city_id,wood,clay,iron,crop,settled_at) VALUES(?,?,?,?,?,?)`, city, stock, stock, stock, stock, now)
	if err != nil {
		return err
	}
	return models.MistLedger(ctx, tx, world, city, 3, city, 1, 5, models.Goods{}, models.Goods{Wood: stock, Clay: stock, Iron: stock, Crop: stock}, now)
}

func instanceNo(code string, slot int) int {
	switch code {
	case "wood", "clay", "iron", "crop", "warehouse", "granary", "hide":
		return slot
	}
	return 0
}

func validSlot(slot int, code string) bool {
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

// Mist rates are derived from completed buildings. A reserved site at level
// zero has no effect except for the baseline yield of each resource field.
func mistState(ctx context.Context, tx *sql.Tx, city, ruleset int64) (models.MistEconomy, []models.Site, error) {
	r, err := models.LoadMist(ctx, tx, city)
	if err != nil {
		return r, nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT cb.id,cb.slot_no,b.code,cb.level,b.ruleset_id,l.effects
 FROM city_building cb JOIN city c ON c.id=cb.city_id JOIN world_player wp ON wp.id=c.world_player_id AND wp.world_id=c.world_id
 LEFT JOIN cfg_building b ON b.id=cb.building_type_id AND (b.faction_id IS NULL OR b.faction_id=wp.faction_id)
 LEFT JOIN cfg_building_level l ON l.building_type_id=b.id AND l.level=cb.level
 WHERE cb.city_id=? ORDER BY cb.slot_no`, city)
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
		if err = rows.Scan(&p.ID, &p.Slot, &p.Code, &p.Level, &rule, &effects); err != nil {
			return r, nil, err
		}
		if rule != ruleset || !validSlot(p.Slot, p.Code) {
			return r, nil, fmt.Errorf("mist site invariant violated")
		}
		if p.Slot <= len(starterFields) {
			fields++
			p.Value = 3
		}
		if p.Level > 0 {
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
	exempt := c.Code == "crop" || ((c.Code == "mill" || c.Code == "bakery") && next.Rate.Crop > r.Rate.Crop) ||
		((c.Code == "main" || c.Code == "warehouse" || c.Code == "granary") && c.TargetLevel <= 10 && r.BaseCrop >= 276*models.Unit)
	if next.Rate.Crop < 0 || next.Rate.Crop < models.Unit && !exempt {
		return 0, 0, ErrCrop
	}
	return existing.ID, seconds, nil
}

func prepareMist(ctx context.Context, tx *sql.Tx, w world, now time.Time, worldID, cityID, faction int64, c SiteCommand) (buildPlan, error) {
	if !validSlot(c.Slot, c.Code) || len(c.Code) > 32 || strings.TrimSpace(c.Code) != c.Code || c.TargetLevel < 1 || c.TargetLevel > 20 {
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
	r, sites, err := mistState(ctx, tx, cityID, w.Ruleset)
	if err != nil {
		return buildPlan{}, err
	}
	id, seconds, err := checkMistUpgrade(r, sites, c, u)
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
	if id == 0 {
		res, err := tx.ExecContext(ctx, "INSERT INTO city_building(city_id,building_type_id,slot_no,instance_no,level) VALUES(?,?,?,?,0)", cityID, u.typeID, c.Slot, instanceNo(c.Code, c.Slot))
		if err != nil {
			return buildPlan{}, err
		}
		id, err = res.LastInsertId()
		if err != nil {
			return buildPlan{}, err
		}
	}
	return buildPlan{id, c.TargetLevel - 1, u.costRaw, now, seconds, func(cmd int64) error {
		if err := models.MistLedger(ctx, tx, worldID, cityID, 1, cmd, 1, 1, r.Balance, settled.Balance, now); err != nil {
			return err
		}
		after := settled
		after.Balance = models.GoodsFrom(balance)
		if err := models.MistLedger(ctx, tx, worldID, cityID, 1, cmd, 2, 2, settled.Balance, after.Balance, now); err != nil {
			return err
		}
		return models.SaveMist(ctx, tx, cityID, after)
	}}, nil
}

// Read the old sites before the upgrade. The next read or write derives
// rates and capacities from the new level, starting at this watermark.
func settleMistEvent(ctx context.Context, tx *sql.Tx, world, city, ruleset, eventID int64, effective time.Time) error {
	r, _, err := mistState(ctx, tx, city, ruleset)
	if err != nil {
		return err
	}
	settled, err := r.At(effective)
	if err != nil {
		return err
	}
	if err = models.MistLedger(ctx, tx, world, city, 2, eventID, 1, 1, r.Balance, settled.Balance, effective); err != nil {
		return err
	}
	return models.SaveMist(ctx, tx, city, settled)
}
