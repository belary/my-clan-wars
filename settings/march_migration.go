package settings

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// InnoDB applies each ALTER atomically. A migration interrupted between
// statements may skip an ALTER only after verifying its full set of objects.
func marchDDLApplied(ctx context.Context, conn *sql.Conn, step int) (bool, error) {
	type column struct{ name, kind, nullable, value, expression string }
	type index struct {
		name, columns string
		nonUnique     int
	}
	var table, check, clause string
	var cols []column
	var indexes []index
	switch step {
	case 0:
		table, check, clause = "game_world", "ck_world_march", "(march_enabledin(0,1))"
		cols = []column{{"march_enabled", "tinyint unsigned", "NO", "0", ""}}
	case 1:
		table, check, clause = "army_march", "ck_march_terms", "((json_type(terms_snapshot)='OBJECT')and((return_resultisnull)or(json_type(return_result)='OBJECT')))"
		cols = []column{
			{"command_request_id", "bigint unsigned", "NO", "", ""},
			{"terms_snapshot", "json", "NO", "", ""},
			{"return_result", "json", "YES", "", ""},
			{"loot_clay", "bigint unsigned", "NO", "0", ""},
			{"loot_crop", "bigint unsigned", "NO", "0", ""},
			{"active_source_city_id", "bigint unsigned", "YES", "", "(casewhen(statusin(0,1))thensource_city_idelsenullend)"},
		}
		indexes = []index{{"uk_march_request", "command_request_id", 0}, {"uk_march_active_city", "world_id,active_source_city_id", 0},
			{"idx_march_target_city", "world_id,target_city_id,status,arrival_at,id", 1}}
	case 2:
		table, check, clause = "world_event", "ck_event_peer", "(((event_type=3)and(city_id>0)and(peer_city_id>0)and(city_id<>peer_city_id))or((event_type<>3)and(peer_city_id=0)))"
		cols = []column{{"peer_city_id", "bigint unsigned", "NO", "0", ""}}
		indexes = []index{{"idx_peer_city_head", "world_id,peer_city_id,status,due_at,priority,id", 1}}
	case 3:
		table, check, clause = "city_mist_stock", "ck_city_march", "((active_marchisnull)or(json_type(active_march)='OBJECT'))"
		cols = []column{{"active_march", "json", "YES", "", ""}}
	default:
		return false, fmt.Errorf("unexpected migration 13 statement %d", step+1)
	}
	compact := strings.NewReplacer(" ", "", "`", "", "_utf8mb4", "", "_utf8mb3", "", "\\", "")
	bad := fmt.Errorf("migration 13 has an incomplete or incompatible march schema on %s", table)
	have := 0
	for _, c := range cols {
		var kind, nullable, value, expression, extra, comment string
		err := conn.QueryRowContext(ctx, `SELECT column_type,is_nullable,COALESCE(column_default,''),generation_expression,extra,column_comment
 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name=? AND column_name=?`, table, c.name).
			Scan(&kind, &nullable, &value, &expression, &extra, &comment)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return false, err
		}
		if kind != c.kind || nullable != c.nullable || value != c.value || compact.Replace(strings.ToLower(expression)) != c.expression ||
			c.expression != "" && extra != "STORED GENERATED" || comment == "" {
			return false, fmt.Errorf("%w: column %s has type %q, nullable %q, default %q, expression %q, extra %q", bad, c.name, kind, nullable, value, expression, extra)
		}
		have++
	}
	for _, idx := range indexes {
		var cols sql.NullString
		var unique sql.NullInt64
		if err := conn.QueryRowContext(ctx, `SELECT GROUP_CONCAT(column_name ORDER BY seq_in_index),MAX(non_unique)
 FROM information_schema.statistics WHERE table_schema=DATABASE() AND table_name=? AND index_name=?`, table, idx.name).
			Scan(&cols, &unique); err != nil {
			return false, err
		}
		if !cols.Valid {
			continue
		}
		if cols.String != idx.columns || unique.Int64 != int64(idx.nonUnique) {
			return false, bad
		}
		have++
	}
	var enforced, definition string
	err := conn.QueryRowContext(ctx, `SELECT tc.enforced,cc.check_clause
 FROM information_schema.table_constraints tc JOIN information_schema.check_constraints cc
 ON cc.constraint_schema=tc.constraint_schema AND cc.constraint_name=tc.constraint_name
 WHERE tc.constraint_schema=DATABASE() AND tc.table_name=? AND tc.constraint_name=? AND tc.constraint_type='CHECK'`, table, check).
		Scan(&enforced, &definition)
	if err == nil {
		if enforced != "YES" || compact.Replace(definition) != clause {
			return false, fmt.Errorf("%w: check %s has definition %q", bad, check, definition)
		}
		have++
	} else if err != sql.ErrNoRows {
		return false, err
	}
	if have == 0 {
		return false, nil
	}
	if have != len(cols)+len(indexes)+1 {
		return false, bad
	}
	return true, nil
}
