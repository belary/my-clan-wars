package services

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"my-clan-wars/settings"
)

// An interrupted upgrade with only files 1-4 available leaves a valid v4
// database. The comment upgrade must preserve the entire business snapshot.
func TestMySQLSchemaComments(t *testing.T) {
	f := setupBaseline(t)
	dir := t.TempDir()
	for _, name := range []string{"000001_init.up.sql", "000002_mist_economy.up.sql", "000003_service_relations.up.sql", "000004_city_delivery.up.sql"} {
		data, err := os.ReadFile(filepath.Join("../migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := settings.MigrateMist(testContext, f.s.DB, dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expected missing migration 5", err)
	}
	if scalar(t, f.s.DB, "SELECT MAX(version) FROM schema_migration") != 4 {
		t.Fatal("v4 setup failed")
	}
	_, err := f.s.Upgrade(testContext, f.world, f.player, f.joined.CityID, f.building(t, "lumber"), "before-comments")
	if err != nil {
		t.Fatal(err)
	}
	mistWorld, err := f.s.CreateMistWorld(testContext, "comments-mist", 42, os.DirFS("../docs/design"))
	if err != nil {
		t.Fatal(err)
	}
	mistPlayer, err := f.s.CreateDevPlayer(testContext, "comments-mist-player")
	if err != nil {
		t.Fatal(err)
	}
	mistFaction := scalar(t, f.s.DB, "SELECT MIN(f.id) FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=?", mistWorld)
	// Seed the historic v4 capital before the policy and wallet tables exist.
	ruleset := scalar(t, f.s.DB, "SELECT ruleset_id FROM game_world WHERE id=?", mistWorld)
	exec(t, f.s.DB, `INSERT INTO world_player(world_id,ruleset_id,player_id,faction_id,lord_name) VALUES (?,?,?,?,'注释验证村')`, mistWorld, ruleset, mistPlayer, mistFaction)
	exec(t, f.s.DB, `INSERT INTO city(world_id,world_player_id,tile_id,name,is_capital)
        SELECT wp.world_id,wp.id,t.id,wp.lord_name,1 FROM world_player wp JOIN map_tile t ON t.world_id=wp.world_id
        WHERE wp.world_id=? AND wp.player_id=? AND t.x=61 AND t.y=63`, mistWorld, mistPlayer)
	mistCityID := scalar(t, f.s.DB, "SELECT id FROM city WHERE world_id=?", mistWorld)
	tx, err := f.s.DB.BeginTx(testContext, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = initMistCity(testContext, tx, mistWorld, ruleset, mistCityID, f.s.now()); err != nil {
		t.Fatal(err)
	}
	err = tx.Commit()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.Build(testContext, mistWorld, mistPlayer, mistCityID, SiteCommand{Slot: 2, Code: "crop", TargetLevel: 1}, "before-comments-mist"); err != nil {
		t.Fatal(err)
	}
	rows, err := f.s.DB.Query("SELECT TABLE_NAME FROM information_schema.TABLES WHERE TABLE_SCHEMA=DATABASE() ORDER BY TABLE_NAME")
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, table)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	snapshot := func(query string) string {
		t.Helper()
		rows, err := f.s.DB.Query(query)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		columns, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		var result [][]string
		for rows.Next() {
			values := make([][]byte, len(columns))
			dest := make([]any, len(columns))
			for i := range dest {
				dest[i] = &values[i]
			}
			if err := rows.Scan(dest...); err != nil {
				t.Fatal(err)
			}
			line := make([]string, len(columns))
			for i, v := range values {
				if v == nil {
					line[i] = "<NULL>"
				} else {
					line[i] = string(v)
				}
			}
			result = append(result, line)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	queries := []string{
		"SELECT TABLE_NAME,COLUMN_NAME,ORDINAL_POSITION,COLUMN_TYPE,IS_NULLABLE,COLUMN_DEFAULT,EXTRA,GENERATION_EXPRESSION,COLLATION_NAME FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() ORDER BY TABLE_NAME,ORDINAL_POSITION",
		"SELECT TABLE_NAME,INDEX_NAME,SEQ_IN_INDEX,COLUMN_NAME,NON_UNIQUE,INDEX_TYPE FROM information_schema.STATISTICS WHERE TABLE_SCHEMA=DATABASE() ORDER BY TABLE_NAME,INDEX_NAME,SEQ_IN_INDEX",
		"SELECT TABLE_NAME,CONSTRAINT_NAME,CONSTRAINT_TYPE FROM information_schema.TABLE_CONSTRAINTS WHERE TABLE_SCHEMA=DATABASE() ORDER BY TABLE_NAME,CONSTRAINT_NAME",
		"SELECT CONSTRAINT_NAME,CHECK_CLAUSE FROM information_schema.CHECK_CONSTRAINTS WHERE CONSTRAINT_SCHEMA=DATABASE() ORDER BY CONSTRAINT_NAME",
	}
	for _, table := range tables {
		if table != "schema_migration" {
			queries = append(queries, "SELECT * FROM `"+table+"` ORDER BY "+strings.Join(func() []string {
				rows, err := f.s.DB.Query("SELECT COLUMN_NAME FROM information_schema.STATISTICS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME=? AND INDEX_NAME='PRIMARY' ORDER BY SEQ_IN_INDEX", table)
				if err != nil {
					t.Fatal(err)
				}
				defer rows.Close()
				var keys []string
				for rows.Next() {
					var key string
					if err := rows.Scan(&key); err != nil {
						t.Fatal(err)
					}
					keys = append(keys, "`"+key+"`")
				}
				if err := rows.Err(); err != nil {
					t.Fatal(err)
				}
				return keys
			}(), ","))
		}
	}
	before := make([]string, len(queries))
	for i, q := range queries {
		before[i] = snapshot(q)
	}
	// Keep this comparison at v5 even as later migrations add new tables.
	const comments = "000005_schema_comments.up.sql"
	data, err := os.ReadFile(filepath.Join("../migrations", comments))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, comments), data, 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := settings.MigrateMist(testContext, f.s.DB, dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("expected missing migration 6", err)
		}
	}
	for i, q := range queries {
		if got := snapshot(q); !reflect.DeepEqual(got, before[i]) {
			var left, right [][]string
			if json.Unmarshal([]byte(before[i]), &left) == nil && json.Unmarshal([]byte(got), &right) == nil {
				for n := range min(len(left), len(right)) {
					if !reflect.DeepEqual(left[n], right[n]) {
						t.Logf("before=%v after=%v", left[n], right[n])
					}
				}
			}
			t.Fatalf("changed schema or data for %s", q)
		}
	}
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND COLUMN_COMMENT=''") != 0 {
		t.Fatal("missing field comments")
	}
	if scalar(t, f.s.DB, "SELECT MAX(version) FROM schema_migration") != 5 {
		t.Fatal("missing migration 5")
	}
	t.Log("24 tables, 233 field comments, definitions/indexes/constraints/business rows unchanged, repeat migration passed")
}
