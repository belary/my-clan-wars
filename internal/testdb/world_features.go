package testdb

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"testing"
)

// Capture complete rows, including carry, watermarks and order deadlines.
// Call only on the small, isolated, quiescent database owned by this test.
func WorldFeatureState(t *testing.T, db *sql.DB, extraTables ...string) string {
	t.Helper()
	var out bytes.Buffer
	tables := []string{"game_world", "world_player", "city", "city_mist_stock", "game_order", "army_march", "world_event", "command_request"}
	for _, table := range append(tables, extraTables...) {
		rows, err := db.Query("SELECT * FROM " + table + " ORDER BY 1")
		if err != nil {
			t.Fatal(err)
		}
		columns, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		data := make([][]byte, len(columns))
		dest := make([]any, len(columns))
		for i := range data {
			dest[i] = &data[i]
		}
		out.WriteString(table)
		for rows.Next() {
			if err := rows.Scan(dest...); err != nil {
				t.Fatal(err)
			}
			if err := json.NewEncoder(&out).Encode(data); err != nil {
				t.Fatal(err)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
	}
	return out.String()
}
