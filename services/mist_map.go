package services

import (
	"context"
	"database/sql"
	"math"
	"time"

	"my-clan-wars/internal/sqlstats"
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
	X         int          `json:"x"`
	Y         int          `json:"y"`
	Kind      string       `json:"kind"`
	Village   string       `json:"village,omitempty"`
	Resource  *MapResource `json:"resource,omitempty"`
	Camp      *MapCamp     `json:"camp,omitempty"`
	Foundable bool         `json:"foundable,omitempty"`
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
	Season      *MistSeasonView           `json:"season,omitempty"`
	Objective   *SiegeObjective           `json:"objective,omitempty"`
	ServerTime  time.Time                 `json:"server_time,omitzero"`
	Home        MapCell                   `json:"home"`
	Cells       []MapCell                 `json:"cells"`
	Catalog     map[string]*MistBlueprint `json:"catalog"`
	Exploration *ExplorationView          `json:"exploration,omitempty"`
	Cities      []OwnedCity               `json:"cities"`
}

type mapTile struct {
	MapCell
	id       int64
	occupied bool
	canFound bool
}

func mistMapTiles(ctx context.Context, tx *sql.Tx, worldID int64, x, y int) ([]mapTile, error) {
	rows, err := tx.QueryContext(sqlstats.Stage(ctx, "map"), `SELECT t.id,t.x,t.y,t.resource_bonus->>'$.kind',COALESCE(IF(c.status=1,c.name,NULL),''),c.id IS NOT NULL,t.can_found_city
 FROM map_tile t LEFT JOIN city c ON c.tile_id=t.id AND c.world_id=t.world_id
 WHERE t.world_id=? AND t.x BETWEEN ? AND ? AND t.y BETWEEN ? AND ? ORDER BY t.y,t.x`, worldID, max(0, x-8), x+8, max(0, y-4), y+4)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tiles []mapTile
	for rows.Next() {
		var tile mapTile
		if err = rows.Scan(&tile.id, &tile.X, &tile.Y, &tile.Kind, &tile.Village, &tile.occupied, &tile.canFound); err != nil {
			return nil, err
		}
		if math.Hypot(float64(tile.X-x)/8, float64(tile.Y-y)/4) <= 1 {
			tiles = append(tiles, tile)
		}
	}
	return tiles, rows.Err()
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
	member, faction, err := authorize(sqlstats.Stage(ctx, "owner"), tx, worldID, playerID, cityID)
	if err != nil {
		return out, err
	}
	var ruleset, seed int64
	var capital bool
	var code string
	var published sql.NullTime
	var start time.Time
	var end sql.NullTime
	var status int
	err = tx.QueryRowContext(sqlstats.Stage(ctx, "home"), `SELECT r.id,r.code,IF(r.status=1,r.published_at,NULL),t.x,t.y,c.name,w.map_seed,c.is_capital,w.start_at,w.end_at,w.status FROM city c JOIN map_tile t ON t.id=c.tile_id JOIN game_world w ON w.id=c.world_id JOIN cfg_ruleset r ON r.id=w.ruleset_id WHERE c.id=?`, cityID).Scan(&ruleset, &code, &published, &out.Home.X, &out.Home.Y, &out.Home.Village, &seed, &capital, &start, &end, &status)
	if err != nil {
		return out, err
	}
	if code != MistRuleset {
		return out, ErrInvalid
	}
	out.Cities, err = ownedMistCities(ctx, tx, worldID, member)
	if err != nil {
		return out, err
	}
	out.ServerTime, err = s.businessTime(ctx, tx)
	if err != nil {
		return out, err
	}
	out.ServerTime = out.ServerTime.Truncate(time.Second)
	out.Season, err = mistSeasonView(ctx, tx, worldID, member)
	if err == nil {
		if out.Season == nil {
			out.Objective, err = siegeObjective(ctx, tx, worldID, member)
		} else {
			err = projectSeason(ctx, tx, worldID, out.Season, out.ServerTime)
		}
	}
	if err != nil {
		return out, err
	}
	x, y := out.Home.X, out.Home.Y
	tiles, err := mistMapTiles(ctx, tx, worldID, x, y)
	if err != nil {
		return out, err
	}
	camps := make(map[int64]MapCamp)
	var sites map[int64]MapResource
	if capital {
		placed := placeMistCamps(seed, x, y, tiles)
		ids := make([]int64, 0, len(placed))
		for _, c := range placed {
			ids = append(ids, c.tile.id)
		}
		open, canStart := explorationOpen(start, end, status, out.ServerTime)
		exploration, err := explorationView(ctx, tx, worldID, member, cityID, x, y, out.ServerTime, open, canStart)
		if err != nil {
			return out, err
		}
		out.Exploration = &exploration
		recovery, err := campReadyTimes(ctx, tx, worldID, member, ids, out.ServerTime)
		if err != nil {
			return out, err
		}
		sites = placeGatherSites(x, y, tiles, placed)
		ready, err := gatherReadyTimes(ctx, tx, worldID, member, out.ServerTime)
		if err != nil {
			return out, err
		}
		for id, site := range sites {
			site.ReadyAt = ready[site.Code]
			sites[id] = site
		}
		for _, c := range placed {
			d := c.def
			camps[c.tile.id] = MapCamp{
				Code: d.Code, Name: d.Name, Description: d.Description, Threat: d.Threat,
				Recommended: d.Recommended, Resources: d.Resources, ReadyAt: recovery[c.tile.id],
			}
		}
	}
	for _, tile := range tiles {
		cell := tile.MapCell
		if site, ok := sites[tile.id]; ok {
			cell.Resource = &site
		}
		if camp, ok := camps[tile.id]; ok {
			cell.Camp = &camp
		}
		cell.Foundable = capital && settlementTile(tile) && cell.Camp == nil && cell.Resource == nil
		if cell.X == x && cell.Y == y {
			out.Home.Kind = cell.Kind
		}
		out.Cells = append(out.Cells, cell)
	}
	catalog, err := s.loadReadCatalog(ctx, tx, catalogKey{ruleset, faction, published.Time})
	if err != nil {
		return out, err
	}
	out.Catalog = catalog.copyDefinitions()
	return out, nil
}
