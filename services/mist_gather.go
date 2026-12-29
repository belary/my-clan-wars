package services

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"my-clan-wars/models"
)

const (
	modeGather      = "gather"
	gatherVersion   = "mist-gather-v1"
	gatherMarchType = 6
	gatherCap       = 96 * models.Unit
	gatherRecovery  = 4 * time.Hour
)

type gatherTerms struct {
	Code     string `json:"code"`
	Cap      int64  `json:"cap,string"`
	Recovery int64  `json:"recovery_seconds"`
}

type MapResource struct {
	Code    string    `json:"code"`
	Name    string    `json:"name"`
	Cap     int64     `json:"cap,string"`
	ReadyAt time.Time `json:"ready_at,omitzero"`
}

var gatherSites = [...]struct{ code, name, kind string }{
	{"iron", "浅铁矿", "ore"}, {"clay", "黏土坑", "clay"},
	{"wood", "林场", "wood"}, {"crop", "麦田", "wheat"},
}

func (m marchAuthority) gatherCargo() (models.Goods, error) {
	capacity, _, err := mulDivNonnegative(m.Quantity, m.Terms.Carry, 1)
	if err != nil {
		return models.Goods{}, err
	}
	amount := min(capacity, m.Terms.Gather.Cap)
	switch m.Terms.Gather.Code {
	case "wood":
		return models.Goods{Wood: amount}, nil
	case "clay":
		return models.Goods{Clay: amount}, nil
	case "iron":
		return models.Goods{Iron: amount}, nil
	case "crop":
		return models.Goods{Crop: amount}, nil
	}
	return models.Goods{}, fmt.Errorf("unknown gathering resource")
}

func gatherTerrain(code, kind string) bool {
	for _, site := range gatherSites {
		if site.code == code {
			return kind == "meadow" || kind == site.kind || code == "crop" && kind == "grain"
		}
	}
	return false
}

// Reserve native terrain for every resource before filling gaps on meadows.
func placeGatherSites(x, y int, tiles []mapTile, camps []placedCamp) map[int64]MapResource {
	taken := map[int64]bool{}
	for _, c := range camps {
		taken[c.tile.id] = true
	}
	sites := map[int64]MapResource{}
	found := map[string]bool{}
	for _, fallback := range []bool{false, true} {
		for _, site := range gatherSites {
			if found[site.code] {
				continue
			}
			var best int64
			var distance int
			for _, tile := range tiles {
				if tile.occupied || taken[tile.id] || (tile.Kind == "meadow") != fallback || !gatherTerrain(site.code, tile.Kind) {
					continue
				}
				dx, dy := tile.X-x, tile.Y-y
				d := dx*dx + dy*dy
				if d > 0 && (best == 0 || d < distance || d == distance && tile.id < best) {
					best, distance = tile.id, d
				}
			}
			if best != 0 {
				sites[best] = MapResource{Code: site.code, Name: site.name, Cap: gatherCap}
				taken[best], found[site.code] = true, true
			}
		}
	}
	return sites
}

func gatherReadyTimes(ctx context.Context, tx *sql.Tx, world, member int64, at time.Time) (map[string]time.Time, error) {
	rows, err := tx.QueryContext(ctx, `SELECT terms_snapshot->>'$.gather.code', MAX(TIMESTAMPADD(SECOND,
 CAST(terms_snapshot->>'$.gather.recovery_seconds' AS SIGNED),arrival_at))
 FROM army_march WHERE world_id=? AND world_player_id=? AND march_type=? AND status IN (1,2)
 AND arrival_at>? GROUP BY 1`, world, member, gatherMarchType, at.Add(-gatherRecovery))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ready := map[string]time.Time{}
	for rows.Next() {
		var code string
		var until time.Time
		if err = rows.Scan(&code, &until); err != nil {
			return nil, err
		}
		ready[code] = until
	}
	return ready, rows.Err()
}

func resolveGatherSite(ctx context.Context, tx *sql.Tx, t MarchTarget, source mistMarchCity, sel MarchSelection, member int64, at time.Time) (int64, error) {
	var seed int64
	var capital bool
	if err := tx.QueryRowContext(ctx, `SELECT w.map_seed,c.is_capital FROM city c
 JOIN game_world w ON w.id=c.world_id WHERE c.id=? AND c.world_id=?`, t.City, t.World).Scan(&seed, &capital); err != nil {
		return 0, err
	}
	if !capital {
		return 0, ErrMarchTarget
	}
	tiles, err := mistMapTiles(ctx, tx, t.World, source.X, source.Y)
	if err != nil {
		return 0, err
	}
	sites := placeGatherSites(source.X, source.Y, tiles, placeMistCamps(seed, source.X, source.Y, tiles))
	for _, tile := range tiles {
		if tile.X == sel.X && tile.Y == sel.Y && sites[tile.id].Code == sel.ResourceCode {
			ready, err := gatherReadyTimes(ctx, tx, t.World, member, at)
			if err != nil {
				return 0, err
			}
			if at.Before(ready[sel.ResourceCode]) {
				return 0, ErrGatherRecovering
			}
			return tile.id, nil
		}
	}
	return 0, ErrMarchTarget
}
