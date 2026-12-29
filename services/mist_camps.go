package services

import (
	"math"
	"sort"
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
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Threat      int       `json:"threat"`
	Recommended int       `json:"recommended"`
	Resources   [2]string `json:"resources"`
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
		if tile.occupied || tile.Kind == "meadow" || tile.Kind == "sea" || tile.Kind == "peak" || tile.X == x && tile.Y == y {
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
