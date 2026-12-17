package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"my-clan-wars/models"
)

// Island centres near the two harbours are fixed. The rest of the archipelago
// uses a seeded island per 10x10 region, with space for channels between them.
func mistTile(seed int64, x, y int) (int, bool, string) {
	h := uint64(seed) ^ uint64(x)*73856093 ^ uint64(y)*19349663
	h = (h ^ (h >> 13)) * 0x9e3779b97f4a7c15
	a, b := x/10, y/10
	region := uint64(seed) + uint64(a)*179 + uint64(b)*911
	cx, cy := a*10+4+int(region%3), b*10+4+int((region/3)%3)
	height := 1 - math.Hypot(float64(x-cx)/4.1, float64(y-cy)/3.2)
	if x >= 53 && x <= 73 && y >= 54 && y <= 68 {
		height = -1
		for _, isle := range [][4]float64{{61, 63, 3.4, 2.65}, {59.8, 64.3, 1.8, 1.7}, {62.3, 61.9, 1.65, 2.1}, {55.3, 61.4, 2.25, 2.45}, {55.3, 66.5, 2.2, 1.85}, {67.1, 64.2, 2.15, 2.4}, {67.8, 58.2, 3.5, 2.55}, {63, 57, 1.9, 1.6}, {71.5, 55.3, 2.35, 1.9}, {58, 68.4, 2.1, 1.6}, {64.6, 66.9, 1.25, 1.08}} {
			height = max(height, 1-math.Hypot((float64(x)-isle[0])/isle[2], (float64(y)-isle[1])/isle[3]))
		}
	}
	height += (float64(h%100)/100 - .5) * .24
	r := (h >> 32) % 100
	var terrain int
	var kind string
	switch {
	case x == 61 && y == 63 || x == 56 && y == 62 || x == 66 && y == 64:
		terrain, kind = 1, "meadow"
	case x == 62 && y == 64 || x == 68 && y == 58:
		terrain, kind = 1, "grain"
	case height < 0:
		terrain, kind = 5, "sea"
	case r < 26:
		terrain, kind = 2, "wood"
	case r < 36:
		terrain, kind = 4, "peak"
	case r < 44:
		terrain, kind = 3, "ore"
	case r < 52:
		terrain, kind = 3, "clay"
	case r < 64:
		terrain, kind = 1, "wheat"
	case r < 66:
		terrain, kind = 1, "grain"
	default:
		terrain, kind = 1, "meadow"
	}
	return terrain, kind != "sea" && kind != "peak", `{"kind":"` + kind + `"}`
}

type MapCell struct {
	X       int    `json:"x"`
	Y       int    `json:"y"`
	Kind    string `json:"kind"`
	Village string `json:"village,omitempty"`
}

type MistLevelInfo struct {
	Level      int          `json:"level"`
	Cost       models.Goods `json:"cost"`
	Population int64        `json:"population"`
	Value      int64        `json:"value"`
	Seconds    [20]int64    `json:"seconds_by_main"`
}
type MistBlueprint struct {
	Requirements map[string]int  `json:"requirements"`
	Levels       []MistLevelInfo `json:"levels"`
}
type MistGuide struct {
	Home    MapCell                   `json:"home"`
	Cells   []MapCell                 `json:"cells"`
	Catalog map[string]*MistBlueprint `json:"catalog"`
}

// Only send the visible neighbourhood, never player identifiers, hidden
// settlement names or the world seed. The static catalog is read on entry.
func (s *GameService) MistGuide(ctx context.Context, worldID, playerID, cityID int64) (MistGuide, error) {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	var out MistGuide
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	_, faction, err := authorize(ctx, tx, worldID, playerID, cityID)
	if err != nil {
		return out, err
	}
	var ruleset int64
	var code string
	err = tx.QueryRowContext(ctx, `SELECT r.id,r.code,t.x,t.y,c.name FROM city c JOIN map_tile t ON t.id=c.tile_id JOIN game_world w ON w.id=c.world_id JOIN cfg_ruleset r ON r.id=w.ruleset_id WHERE c.id=?`, cityID).Scan(&ruleset, &code, &out.Home.X, &out.Home.Y, &out.Home.Village)
	if err != nil {
		return out, err
	}
	if code != MistRuleset {
		return out, ErrInvalid
	}
	x, y := out.Home.X, out.Home.Y
	rows, err := tx.QueryContext(ctx, `SELECT t.x,t.y,t.resource_bonus->>'$.kind',COALESCE(c.name,'') FROM map_tile t LEFT JOIN city c ON c.tile_id=t.id AND c.world_id=t.world_id AND c.status=1
 WHERE t.world_id=? AND t.x BETWEEN ? AND ? AND t.y BETWEEN ? AND ? ORDER BY t.y,t.x`, worldID, max(0, x-8), x+8, max(0, y-4), y+4)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var cell MapCell
		if err = rows.Scan(&cell.X, &cell.Y, &cell.Kind, &cell.Village); err != nil {
			return out, err
		}
		if math.Hypot(float64(cell.X-x)/8, float64(cell.Y-y)/4) > 1 {
			continue
		}
		if cell.X == x && cell.Y == y {
			out.Home.Kind = cell.Kind
		}
		out.Cells = append(out.Cells, cell)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	out.Catalog = make(map[string]*MistBlueprint)
	levels, err := tx.QueryContext(ctx, `SELECT b.code,b.requirements,l.level,l.cost,l.effects FROM cfg_building b JOIN cfg_building_level l ON l.building_type_id=b.id WHERE b.ruleset_id=? AND (b.faction_id IS NULL OR b.faction_id=?) ORDER BY b.id,l.level`, ruleset, faction)
	if err != nil {
		return out, err
	}
	defer levels.Close()
	for levels.Next() {
		var key string
		var req, cost, effects []byte
		var info MistLevelInfo
		if err = levels.Scan(&key, &req, &info.Level, &cost, &effects); err != nil {
			return out, err
		}
		def := out.Catalog[key]
		if def == nil {
			def = &MistBlueprint{}
			if err = json.Unmarshal(req, &def.Requirements); err != nil {
				return out, err
			}
			out.Catalog[key] = def
		}
		if err = decode(cost, &info.Cost); err != nil {
			return out, err
		}
		var effect mistEffect
		if err = decode(effects, &effect); err != nil {
			return out, err
		}
		info.Population, info.Value, info.Seconds = effect.Population, effect.Value, effect.Seconds
		def.Levels = append(def.Levels, info)
	}
	return out, levels.Err()
}
