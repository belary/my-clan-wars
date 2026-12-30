package services

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"
)

type Encyclopedia struct {
	Version   string         `json:"catalog_version"`
	Buildings []BookBuilding `json:"buildings"`
	Troops    []BookTroop    `json:"troops"`
}
type BookBuilding struct {
	Code   string      `json:"code"`
	Name   string      `json:"name"`
	Levels []BookLevel `json:"levels"`
}
type BookLevel struct {
	Level   int     `json:"level"`
	Train   *int64  `json:"train_permille,omitempty"`
	Defense *int64  `json:"wall_defense_permille,omitempty"`
	Flat    *int64  `json:"wall_flat_defense,omitempty"`
	Hide    *string `json:"hide_per_resource_micro,omitempty"`
}
type BookTroop struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Attack  int64  `json:"attack"`
	Defense int64  `json:"defense"`
	Speed   int64  `json:"speed_milli"`
	Carry   int64  `json:"carry_per_troop,string"`
	Seconds int64  `json:"base_train_seconds"`
}

// Decode only the fields this building can actually display. Missing legacy
// effects and explicit zeros must remain distinguishable on the wire.
func bookEffect(code string, level int, raw []byte) (BookLevel, error) {
	var effect struct {
		Train   *int64 `json:"train_permille"`
		Defense *int64 `json:"wall_defense_permille"`
		Flat    *int64 `json:"wall_flat_defense"`
		Hide    *int64 `json:"hide_per_resource_micro"`
	}
	if err := json.Unmarshal(raw, &effect); err != nil {
		return BookLevel{}, err
	}
	v := BookLevel{Level: level}
	switch code {
	case "barracks", "stable", "workshop":
		v.Train = effect.Train
	case "wall":
		v.Defense, v.Flat = effect.Defense, effect.Flat
	case "hide":
		if effect.Hide != nil {
			n := strconv.FormatInt(*effect.Hide, 10)
			v.Hide = &n
		}
	}
	return v, nil
}

func (s *GameService) Encyclopedia(ctx context.Context, t TrainingTarget) (Encyclopedia, error) {
	if err := t.check(); err != nil {
		return Encyclopedia{}, err
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return Encyclopedia{}, err
	}
	defer tx.Rollback()
	var rule, faction int64
	var published time.Time
	var available bool
	err = tx.QueryRowContext(ctx, `SELECT r.id,wp.faction_id,s.ruleset_published_at,
 (w.status=1 AND w.start_at<=UTC_TIMESTAMP(3) AND (w.end_at IS NULL OR w.end_at>UTC_TIMESTAMP(3))
 AND r.code=? AND r.status=1 AND r.published_at IS NOT NULL AND r.published_at=s.ruleset_published_at)
 FROM city c `+cityRelations+` JOIN cfg_ruleset r ON r.id=w.ruleset_id
 JOIN city_mist_stock s ON s.city_id=c.id AND s.world_id=w.id AND s.world_player_id=wp.id
 AND s.player_id=p.id AND s.ruleset_id=r.id AND s.faction_id=f.id`+cityOwnerFilter,
		MistRuleset, t.City, t.World, t.Player).Scan(&rule, &faction, &published, &available)
	if errors.Is(err, sql.ErrNoRows) {
		return Encyclopedia{}, ErrForbidden
	}
	if err != nil {
		return Encyclopedia{}, err
	}
	if !available {
		return Encyclopedia{}, ErrUnavailable
	}
	version := fmt.Sprintf("book-v1/%d/%d/%d", rule, faction, published.UnixMicro())
	out := Encyclopedia{Version: fmt.Sprintf("%x", sha256.Sum256([]byte(version))), Buildings: []BookBuilding{}, Troops: []BookTroop{}}
	rows, err := tx.QueryContext(ctx, `SELECT b.code,b.name,l.level,l.effects
 FROM cfg_building b JOIN cfg_building_level l ON l.building_type_id=b.id
 WHERE b.ruleset_id=? AND (b.faction_id IS NULL OR b.faction_id=?) ORDER BY b.id,l.level`, rule, faction)
	if err != nil {
		return Encyclopedia{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var code, name string
		var level int
		var raw []byte
		if err = rows.Scan(&code, &name, &level, &raw); err != nil {
			return Encyclopedia{}, err
		}
		v, e := bookEffect(code, level, raw)
		if e != nil {
			return Encyclopedia{}, e
		}
		n := len(out.Buildings)
		if n == 0 || out.Buildings[n-1].Code != code {
			out.Buildings = append(out.Buildings, BookBuilding{Code: code, Name: name})
			n++
		}
		b := &out.Buildings[n-1]
		if level != len(b.Levels)+1 {
			return Encyclopedia{}, ErrUnavailable
		}
		b.Levels = append(b.Levels, v)
	}
	if err = rows.Err(); err != nil {
		return Encyclopedia{}, err
	}
	troops, err := tx.QueryContext(ctx, `SELECT t.code,t.name,t.attack,t.defense,CAST(t.speed_tiles_per_hour*1000 AS UNSIGNED),t.carry_capacity,t.train_seconds
 FROM cfg_troop t JOIN cfg_faction f ON f.id=t.faction_id AND f.ruleset_id=t.ruleset_id
 WHERE t.ruleset_id=? AND t.faction_id=?
 AND ((t.unit_class=1 AND ((f.code='obsidian' AND t.code='obs_shield') OR (f.code='forest' AND t.code='for_spear')))
 OR (t.unit_class=3 AND ((f.code='obsidian' AND t.code='obs_light_cav') OR (f.code='forest' AND t.code='for_light_cav')))) ORDER BY t.id`, rule, faction)
	if err != nil {
		return Encyclopedia{}, err
	}
	defer troops.Close()
	for troops.Next() {
		var v BookTroop
		if err = troops.Scan(&v.Code, &v.Name, &v.Attack, &v.Defense, &v.Speed, &v.Carry, &v.Seconds); err != nil {
			return Encyclopedia{}, err
		}
		out.Troops = append(out.Troops, v)
	}
	if err = troops.Err(); err != nil {
		return Encyclopedia{}, err
	}
	if err = tx.Commit(); err != nil {
		return Encyclopedia{}, err
	}
	return out, nil
}
