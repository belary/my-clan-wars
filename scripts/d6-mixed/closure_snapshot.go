package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type closureDigest struct {
	Rows   int64
	SHA256 string
}

func closureMigrations(ctx context.Context, tx *sql.Tx) error {
	files := []string{"000001_init.up.sql", "000002_mist_economy.up.sql", "000003_service_relations.up.sql", "000004_city_delivery.up.sql", "000005_schema_comments.up.sql", "000006_world_gold_policy.up.sql", "000007_gold_wallet.up.sql", "000008_gold_completion.up.sql", "000009_city_state.up.sql", "000010_city_state_ready.up.sql"}
	rows, e := tx.QueryContext(ctx, "SELECT version,sha256 FROM schema_migration ORDER BY version")
	if e != nil {
		return e
	}
	defer rows.Close()
	i := 0
	for rows.Next() {
		var version int
		var digest string
		if e = rows.Scan(&version, &digest); e != nil {
			return e
		}
		if i >= len(files) || version != i+1 {
			return fmt.Errorf("closure migration version mismatch")
		}
		data, err := os.ReadFile(filepath.Join("migrations", files[i]))
		if err != nil {
			return err
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
			return fmt.Errorf("closure migration %d checksum mismatch", version)
		}
		i++
	}
	if e = rows.Err(); e != nil {
		return e
	}
	if i != len(files) {
		return fmt.Errorf("closure requires migration 10")
	}
	return nil
}

// Hash ordered rows locally; never export row contents or credentials.
// World background watermarks are recorded separately, rather than called immutable.
func closureDigests(ctx context.Context, tx *sql.Tx) (map[string]closureDigest, error) {
	rows, e := tx.QueryContext(ctx, "SELECT table_name,engine FROM information_schema.tables WHERE table_schema=DATABASE() ORDER BY table_name")
	if e != nil {
		return nil, e
	}
	var tables []string
	identifier := regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	for rows.Next() {
		var name, engine string
		if e = rows.Scan(&name, &engine); e != nil {
			rows.Close()
			return nil, e
		}
		if !identifier.MatchString(name) || engine != "InnoDB" {
			rows.Close()
			return nil, fmt.Errorf("closure requires safe InnoDB table names")
		}
		tables = append(tables, name)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	out := map[string]closureDigest{}
	for _, table := range tables {
		keys, err := tx.QueryContext(ctx, "SELECT column_name FROM information_schema.key_column_usage WHERE table_schema=DATABASE() AND table_name=? AND constraint_name='PRIMARY' ORDER BY ordinal_position", table)
		if err != nil {
			return nil, err
		}
		var order []string
		for keys.Next() {
			var key string
			if err = keys.Scan(&key); err != nil || !identifier.MatchString(key) {
				keys.Close()
				return nil, fmt.Errorf("closure primary key invalid")
			}
			order = append(order, "`"+key+"`")
		}
		err = keys.Err()
		keys.Close()
		if err != nil || len(order) == 0 {
			return nil, fmt.Errorf("closure requires ordered primary keys")
		}
		data, err := tx.QueryContext(ctx, "SELECT * FROM `"+table+"` ORDER BY "+strings.Join(order, ","))
		if err != nil {
			return nil, err
		}
		columns, err := data.Columns()
		if err != nil {
			data.Close()
			return nil, err
		}
		h := sha256.New()
		encoder := json.NewEncoder(h)
		_ = encoder.Encode(columns)
		var count int64
		for data.Next() {
			values := make([]any, len(columns))
			pointers := make([]any, len(columns))
			for i := range values {
				pointers[i] = &values[i]
			}
			if err = data.Scan(pointers...); err != nil {
				data.Close()
				return nil, err
			}
			for i, column := range columns {
				if table == "game_world" && (column == "processed_through_at" || column == "updated_at") {
					values[i] = "background-watermark-excluded"
				}
			}
			if err = encoder.Encode(values); err != nil {
				data.Close()
				return nil, err
			}
			count++
		}
		err = data.Err()
		data.Close()
		if err != nil {
			return nil, err
		}
		out[table] = closureDigest{count, fmt.Sprintf("%x", h.Sum(nil))}
	}
	return out, nil
}
