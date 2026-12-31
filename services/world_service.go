package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"my-clan-wars/models"
	"strings"
)

// SeedDev creates an immutable, deliberately small economy test ruleset, not live balancing.
func (s *GameService) SeedDev(ctx context.Context) (int64, error) {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `INSERT INTO cfg_ruleset(code,name,status,combat_formula_version) VALUES('dev-economy-v1','经营闭环测试规则',0,'not-implemented') ON DUPLICATE KEY UPDATE id=LAST_INSERT_ID(id)`)
	if err != nil {
		return 0, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	var status int
	if err = tx.QueryRowContext(ctx, "SELECT status FROM cfg_ruleset WHERE id=? FOR UPDATE", id).Scan(&status); err != nil {
		return 0, err
	}
	if status == 1 {
		return id, tx.Commit()
	}
	if status != 0 {
		return 0, ErrInvalid
	}
	for _, f := range [][2]string{{"obsidian", "曜石王国"}, {"forest", "苍林议会"}} {
		if _, err = tx.ExecContext(ctx, "INSERT INTO cfg_faction(ruleset_id,code,name) VALUES(?,?,?)", id, f[0], f[1]); err != nil {
			return 0, err
		}
	}
	specs := [][3]string{{"castle", "城堡", ""}, {"lumber", "伐木场", "wood"}, {"quarry", "采石场", "stone"}, {"iron_mine", "铁矿场", "iron"}, {"farm", "农田", "food"}, {"crystal_mine", "魔晶矿", "crystal"}, {"warehouse", "仓库", "warehouse"}, {"granary", "粮仓", "granary"}}
	for _, b := range specs {
		req := `{"castle":1}`
		if b[0] == "castle" {
			req = "{}"
		}
		result, err = tx.ExecContext(ctx, "INSERT INTO cfg_building(ruleset_id,code,name,max_level,requirements) VALUES(?,?,?,3,?)", id, b[0], b[1], req)
		if err != nil {
			return 0, err
		}
		bid, e := result.LastInsertId()
		if e != nil {
			return 0, e
		}
		for level := 1; level <= 3; level++ {
			cost := models.Values{Wood: int64(10*level) * models.Unit, Stone: int64(10*level) * models.Unit, Iron: int64(5*level) * models.Unit, Food: int64(5*level) * models.Unit, Crystal: int64(level) * models.Unit}
			effect := Effects{Rates: map[string]int64{}}
			capacity := int64(1000+500*level) * models.Unit
			switch b[2] {
			case "":
			case "warehouse":
				effect.Warehouse = &capacity
			case "granary":
				effect.Granary = &capacity
			default:
				effect.Rates[b[2]] = int64(level) * 10000
			}
			costJSON, _ := json.Marshal(cost)
			effectsJSON, _ := json.Marshal(effect)
			if _, err = tx.ExecContext(ctx, "INSERT INTO cfg_building_level(building_type_id,level,cost,duration_seconds,effects) VALUES(?,?,?,?,?)", bid, level, costJSON, 5*level, effectsJSON); err != nil {
				return 0, err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE cfg_ruleset SET status=1,published_at=? WHERE id=?", s.Now().UTC(), id); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// CreateDevWorld serializes idempotent bootstrap using a connection-scoped advisory lock.
func (s *GameService) CreateDevWorld(ctx context.Context, name string, seed int64) (int64, error) {
	if strings.TrimSpace(name) == "" || len([]rune(name)) > 64 {
		return 0, ErrInvalid
	}
	ruleset, err := s.SeedDev(ctx)
	if err != nil {
		return 0, err
	}
	return s.createWorld(ctx, name, seed, ruleset, false, nil)
}

func (s *GameService) createWorld(ctx context.Context, name string, seed, ruleset int64, mist bool, season *MistSeasonConfig) (int64, error) {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	conn, err := s.DB.Conn(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	var locked int
	if err = conn.QueryRowContext(ctx, "SELECT GET_LOCK(CONCAT(DATABASE(),':world_bootstrap'),10)").Scan(&locked); err != nil {
		return 0, err
	}
	if locked != 1 {
		return 0, fmt.Errorf("bootstrap lock unavailable")
	}
	defer conn.ExecContext(context.Background(), "SELECT RELEASE_LOCK(CONCAT(DATABASE(),':world_bootstrap'))")
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var id int64
	var code string
	if err = tx.QueryRowContext(ctx, "SELECT code FROM cfg_ruleset WHERE id=? AND status=1 FOR SHARE", ruleset).Scan(&code); err != nil {
		return 0, err
	}
	if (mist && code != MistRuleset) || (!mist && code != "dev-economy-v1") {
		return 0, ErrInvalid
	}
	var existingSeed int64
	err = tx.QueryRowContext(ctx, "SELECT id,map_seed FROM game_world WHERE name=? AND ruleset_id=? ORDER BY id LIMIT 1", name, ruleset).Scan(&id, &existingSeed)
	if err == nil {
		if seed != existingSeed {
			return 0, ErrConflict
		}
		if season != nil {
			if err := checkSeasonConfig(ctx, tx, id, *season); err != nil {
				return 0, err
			}
		}
		return id, nil
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	now := s.now()
	r, err := tx.ExecContext(ctx, "INSERT INTO game_world(ruleset_id,name,map_seed,status,start_at,processed_through_at) VALUES(?,?,?,1,?,?)", ruleset, name, seed, now, now)
	if err != nil {
		return 0, err
	}
	id, err = r.LastInsertId()
	if err != nil {
		return 0, err
	}
	if season != nil {
		if err := insertMistSeason(ctx, tx, id, *season); err != nil {
			return 0, err
		}
	}
	for y := 0; y < 128; y++ {
		var slots []string
		var args []any
		for x := 0; x < 128; x++ {
			if mist {
				terrain, found, bonus := mistTile(seed, x, y)
				slots = append(slots, "(?,?,?,?,?,?)")
				args = append(args, id, x, y, terrain, found, bonus)
				continue
			}
			// Placeholder terrain; seed, x and y determine a stable unsigned hash.
			hash := uint64(seed) ^ uint64(x)*73856093 ^ uint64(y)*19349663
			terrain := 1 + hash%6
			found := terrain <= 3
			slots = append(slots, "(?,?,?,?,?,'{}')")
			args = append(args, id, x, y, terrain, found)
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO map_tile(world_id,x,y,terrain_type,can_found_city,resource_bonus) VALUES "+strings.Join(slots, ","), args...); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

// CreateDevPlayer is a local CLI helper; it does not expose an unauthenticated account API.
func (s *GameService) CreateDevPlayer(ctx context.Context, uid string) (int64, error) {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	if len(uid) < 1 || len(uid) > 64 {
		return 0, ErrInvalid
	}
	r, err := s.DB.ExecContext(ctx, `INSERT INTO player(external_uid,nickname) VALUES(?,?) ON DUPLICATE KEY UPDATE id=LAST_INSERT_ID(id)`, uid, uid)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}
