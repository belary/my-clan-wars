package services

import (
	"context"
	"database/sql"
	"math"
	"sort"
	"strings"
	"time"

	"my-clan-wars/models"
)

const (
	campMarchType    = 5
	campArrivalEvent = 5
	campReportType   = 4
	campRecovery     = 4 * time.Hour
)

type campDefinition struct {
	Code        string       `json:"code"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Threat      int          `json:"threat"`
	Recommended int          `json:"recommended"`
	Resources   [2]string    `json:"resources"`
	Guard       string       `json:"guard"`
	Quantity    int64        `json:"quantity,string"`
	Defense     int64        `json:"defense,string"`
	Loot        models.Goods `json:"loot"`
}

var mistCamps = [...]struct {
	campDefinition
	count, near, far int
}{
	{campDefinition{"goblin", "哥布林营地", "哥布林斥候在附近林地囤积了木材和粮食。", 1, 3, [2]string{"wood", "crop"}, "哥布林斥候", 2, 10,
		models.Goods{Wood: 30 * models.Unit, Clay: 10 * models.Unit, Iron: 8 * models.Unit, Crop: 24 * models.Unit}}, 2, 1, 2},
	{campDefinition{"bandit", "盗匪据点", "流亡盗匪用木材和黏土加固了据点。", 2, 12, [2]string{"wood", "clay"}, "流亡盗匪", 4, 12,
		models.Goods{Wood: 100 * models.Unit, Clay: 84 * models.Unit, Iron: 40 * models.Unit, Crop: 40 * models.Unit}}, 2, 2, 4},
	{campDefinition{"mine", "废弃矿洞", "洞穴巨魔守着矿洞深处的铁矿和黏土。", 3, 24, [2]string{"iron", "clay"}, "洞穴巨魔", 5, 15,
		models.Goods{Wood: 80 * models.Unit, Clay: 160 * models.Unit, Iron: 240 * models.Unit, Crop: 48 * models.Unit}}, 1, 3, 5},
}

type MapCamp struct {
	ReadyAt     time.Time `json:"ready_at,omitzero"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Threat      int       `json:"threat"`
	Recommended int       `json:"recommended"`
	Resources   [2]string `json:"resources"`
}

func campTerrain(kind string) bool {
	switch kind {
	case "wood", "ore", "clay", "wheat", "grain":
		return true
	default:
		return false
	}
}

type placedCamp struct {
	tile mapTile
	def  campDefinition
}

// Reuse persisted terrain so the map and command resolve the same five tiles,
// including worlds created before camps existed. Distance bands are preferred
// and a seeded order breaks ties without consulting any mutable camp state.
func placeMistCamps(seed int64, x, y int, tiles []mapTile) []placedCamp {
	type candidate struct {
		tile     mapTile
		distance float64
		rank     uint64
	}
	var pool []candidate
	for _, tile := range tiles {
		if tile.occupied || !campTerrain(tile.Kind) || tile.X == x && tile.Y == y {
			continue
		}
		rank := uint64(seed) ^ uint64(tile.X)*73856093 ^ uint64(tile.Y)*19349663
		rank = (rank ^ (rank >> 13)) * 0x9e3779b97f4a7c15
		pool = append(pool, candidate{tile, math.Hypot(float64(tile.X-x), float64(tile.Y-y)), rank})
	}
	camps := make([]placedCamp, 0, 5)
	for _, def := range mistCamps {
		gap := func(d float64) float64 {
			return max(0, float64(def.near)-d, d-float64(def.far))
		}
		sort.SliceStable(pool, func(i, j int) bool {
			a, b := gap(pool[i].distance), gap(pool[j].distance)
			if a != b {
				return a < b
			}
			return pool[i].rank < pool[j].rank
		})
		n := min(def.count, len(pool))
		for _, c := range pool[:n] {
			camps = append(camps, placedCamp{c.tile, def.campDefinition})
		}
		pool = pool[n:]
	}
	return camps
}

func resolveMistCamp(ctx context.Context, tx *sql.Tx, t MarchTarget, source mistMarchCity, sel MarchSelection) (placedCamp, error) {
	var seed int64
	var capital bool
	err := tx.QueryRowContext(ctx, `SELECT w.map_seed,c.is_capital FROM city c
 JOIN game_world w ON w.id=c.world_id WHERE c.id=? AND c.world_id=?`, t.City, t.World).Scan(&seed, &capital)
	if err != nil {
		return placedCamp{}, err
	}
	if !capital {
		return placedCamp{}, ErrMarchTarget
	}
	tiles, err := mistMapTiles(ctx, tx, t.World, source.X, source.Y)
	if err != nil {
		return placedCamp{}, err
	}
	for _, c := range placeMistCamps(seed, source.X, source.Y, tiles) {
		if c.tile.X == sel.X && c.tile.Y == sel.Y && c.def.Code == sel.CampCode {
			return c, nil
		}
	}
	return placedCamp{}, ErrMarchTarget
}

// Recovery is a view of the player's last victory, at the battle second.
// Only active cooldowns need to be returned to the guide.
func campReadyTimes(ctx context.Context, tx *sql.Tx, world, member int64, tiles []int64, at time.Time) (map[int64]time.Time, error) {
	out := make(map[int64]time.Time)
	if len(tiles) == 0 {
		return out, nil
	}
	args := []any{campReportType, at.Add(-campRecovery), world, member, campMarchType}
	for _, tile := range tiles {
		args = append(args, tile)
	}
	rows, err := tx.QueryContext(ctx, `SELECT m.target_tile_id,MAX(b.battle_at)
 FROM army_march m JOIN battle_report b ON b.march_id=m.id AND b.world_id=m.world_id AND b.attacker_id=m.world_player_id
 AND b.report_type=? AND b.result=1 AND b.battle_at>?
 WHERE m.world_id=? AND m.world_player_id=? AND m.march_type=? AND m.target_tile_id IN (?`+
		strings.Repeat(",?", len(tiles)-1)+`) GROUP BY m.target_tile_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var tile int64
		var battle time.Time
		if err = rows.Scan(&tile, &battle); err != nil {
			return nil, err
		}
		out[tile] = battle.Add(campRecovery)
	}
	return out, rows.Err()
}
