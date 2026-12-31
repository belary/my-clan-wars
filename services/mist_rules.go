package services

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io/fs"
	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
	"strconv"
	"strings"
)

const MistRuleset = citystate.Ruleset

// Only the bootstrap command reads the design tables. Published games load
// their configuration from MySQL. Changes to the tables require a new version.
func mistCSV(dir fs.FS, name, digest string, columns int) ([][]string, error) {
	data, err := fs.ReadFile(dir, "economy-"+name+"-v0.1.csv")
	if err != nil {
		return nil, err
	}
	raw := strings.ReplaceAll(string(data), "\r\n", "\n")
	if fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) != digest {
		return nil, fmt.Errorf("%s: %s table checksum mismatch", MistRuleset, name)
	}
	reader := csv.NewReader(strings.NewReader(raw))
	reader.FieldsPerRecord = columns
	rows, err := reader.ReadAll()
	if err != nil || len(rows) != 376 {
		return nil, fmt.Errorf("invalid %s table", name)
	}
	return rows[1:], nil
}

type mistEffect = citystate.Effect
type mistLevel struct {
	cost   models.Goods
	effect mistEffect
}
type mistType struct {
	code, name string
	requires   map[string]int
	levels     []mistLevel
}

func mistBuildingLevels(dir fs.FS) ([][]string, error) {
	return mistCSV(dir, "levels", "bd11229d96345a3d48d6e85c4934886b358af8780d8ca2b6585840abff00f246", 20)
}

func mistCatalog(dir fs.FS) ([]mistType, error) {
	data, err := mistBuildingLevels(dir)
	if err != nil {
		return nil, err
	}
	times, err := mistCSV(dir, "times", "9301f0bdb8a04dde9434e5223bd631575ee2833cf2fc4a3140ac539d195b1bbb", 23)
	if err != nil {
		return nil, err
	}
	keys := map[string]string{}
	for _, row := range data {
		keys[row[1]] = row[2]
	}
	var catalog []mistType
	for i, row := range data {
		code := row[2]
		if row[3] == "1" {
			req := map[string]int{}
			if row[4] != "无" {
				for _, part := range strings.Split(row[4], "、") {
					name := strings.TrimRight(part, "0123456789")
					n, err := strconv.Atoi(part[len(name):])
					if err != nil || n < 1 || keys[name] == "" {
						return nil, fmt.Errorf("invalid requirement %s", part)
					}
					req[keys[name]] = n
				}
			}
			catalog = append(catalog, mistType{code, row[1], req, nil})
		}
		def := &catalog[len(catalog)-1]
		if def.code != code || row[3] != strconv.Itoa(len(def.levels)+1) || times[i][1] != code || times[i][2] != row[3] {
			return nil, fmt.Errorf("level/time mismatch at %s", code)
		}
		var costs [4]int64
		for j := range costs {
			n, err := strconv.ParseInt(row[5+j], 10, 32)
			if err != nil || n < 0 {
				return nil, ErrInvalid
			}
			costs[j] = n * models.Unit
		}
		var effect mistEffect
		effect.Population, err = strconv.ParseInt(row[11], 10, 32)
		if err != nil {
			return nil, err
		}
		switch code {
		case "wood", "clay", "iron", "crop", "warehouse", "granary", "mill", "bakery", "foundry", "brickworks", "sawmill":
			effect.Value, err = strconv.ParseInt(row[13], 10, 32)
			if err != nil {
				return nil, err
			}
		}
		for j := range effect.Seconds {
			n, err := strconv.ParseInt(times[i][3+j], 10, 32)
			if err != nil || n <= 0 {
				return nil, ErrInvalid
			}
			effect.Seconds[j] = n
		}
		def.levels = append(def.levels, mistLevel{models.GoodsFrom(costs), effect})
	}
	return catalog, nil
}

func (s *GameService) CreateMistWorld(ctx context.Context, name string, seed int64, dir fs.FS) (int64, error) {
	return s.createMistWorld(ctx, name, seed, dir, nil)
}

func (s *GameService) CreateMistSeasonWorld(ctx context.Context, name string, seed int64, dir fs.FS, config MistSeasonConfig) (int64, error) {
	if !config.valid() {
		return 0, ErrInvalid
	}
	return s.createMistWorld(ctx, name, seed, dir, &config)
}

func (s *GameService) createMistWorld(ctx context.Context, name string, seed int64, dir fs.FS, config *MistSeasonConfig) (int64, error) {
	if strings.TrimSpace(name) == "" || len([]rune(name)) > 64 {
		return 0, ErrInvalid
	}
	id, err := s.seedMist(ctx, dir)
	if err != nil {
		return 0, err
	}
	return s.createWorld(ctx, name, seed, id, true, config)
}

func (s *GameService) seedMist(ctx context.Context, dir fs.FS) (int64, error) {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var migrated int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_migration WHERE version=4").Scan(&migrated); err != nil {
		return 0, err
	}
	if migrated != 1 {
		return 0, fmt.Errorf("mist economy requires migration 4")
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO cfg_ruleset(code,name,status,combat_formula_version) VALUES(?,'雾海四资源经营 V0.1',0,'not-implemented') ON DUPLICATE KEY UPDATE id=LAST_INSERT_ID(id)`, MistRuleset)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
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
	catalog, err := mistCatalog(dir)
	if err != nil {
		return 0, err
	}
	var trainingSchema bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migration WHERE version=12)").Scan(&trainingSchema); err != nil {
		return 0, err
	}
	var training mistTrainingCatalog
	var cavalrySchema bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migration WHERE version=20)").Scan(&cavalrySchema); err != nil {
		return 0, err
	}
	if trainingSchema {
		training, err = prepareMistTraining(dir)
		if err != nil {
			return 0, err
		}
		if !cavalrySchema {
			training.Troops = training.Troops[:2]
		}
	}
	var marchSchema bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migration WHERE version=13)").Scan(&marchSchema); err != nil {
		return 0, err
	}
	var battle mistBattleEffects
	if marchSchema {
		battle, err = prepareMistBattleEffects(dir)
		if err != nil {
			return 0, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE cfg_ruleset SET combat_formula_version=? WHERE id=?", mistBattleVersion, id); err != nil {
			return 0, err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO cfg_faction(ruleset_id,code,name) VALUES(?,'obsidian','曜石王国'),(?,'forest','苍林议会')`, id, id); err != nil {
		return 0, err
	}
	for _, def := range catalog {
		// G06: preserve the historical CSV and override only v20 publication.
		if cavalrySchema && def.code == "stable" {
			def.requires = map[string]int{"main": 3, "barracks": 1}
		}
		requires, err := json.Marshal(def.requires)
		if err != nil {
			return 0, err
		}
		r, err := tx.ExecContext(ctx, "INSERT INTO cfg_building(ruleset_id,code,name,max_level,requirements) VALUES(?,?,?,?,?)", id, def.code, def.name, len(def.levels), requires)
		if err != nil {
			return 0, err
		}
		bid, err := r.LastInsertId()
		if err != nil {
			return 0, err
		}
		for j, level := range def.levels {
			if marchSchema {
				switch def.code {
				case "wall":
					level.effect.WallDefense, level.effect.WallFlat = battle.Walls[j+1].Permille, battle.Walls[j+1].Flat
				case "hide":
					level.effect.Hide = battle.Hides[j+1]
				}
			}
			if factors, ok := training.Permille[def.code]; ok {
				level.effect.TrainPermille = factors[j]
			}
			cost, err := json.Marshal(level.cost)
			if err != nil {
				return 0, err
			}
			effects, err := json.Marshal(level.effect)
			if err != nil {
				return 0, err
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO cfg_building_level(building_type_id,level,cost,duration_seconds,effects) VALUES(?,?,?,?,?)", bid, j+1, cost, level.effect.Seconds[0], effects); err != nil {
				return 0, err
			}
		}
	}
	for _, troop := range training.Troops {
		if err = insertMistTroop(ctx, tx, id, troop); err != nil {
			return 0, err
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE cfg_ruleset SET status=1,published_at=? WHERE id=?", s.now(), id); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}
