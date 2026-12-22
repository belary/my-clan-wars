package settings

import (
	"context"
	"database/sql"
	"fmt"
)

// Each v12 ALTER is atomic on InnoDB. Resume after a disconnected invocation
// only when all columns and enforced checks of the corresponding ALTER exist.
func trainingDDLApplied(ctx context.Context, conn *sql.Conn, step int) (bool, error) {
	var table, columns, checks, shape string
	var wantColumns, wantChecks int
	switch step {
	case 0:
		table, columns, checks = "cfg_troop", "'upkeep_crop_per_hour'", "'ck_troop_upkeep'"
		shape = "column_type='bigint unsigned' AND is_nullable='YES'"
		wantColumns, wantChecks = 1, 1
	case 1:
		table, columns, checks = "game_world", "'training_enabled'", "'ck_world_training'"
		shape = "column_type='tinyint unsigned' AND is_nullable='NO' AND column_default='0'"
		wantColumns, wantChecks = 1, 1
	case 2:
		table, columns, checks = "game_order", "'training_snapshot'", "'ck_order_training'"
		shape = "column_type='json' AND is_nullable='YES'"
		wantColumns, wantChecks = 1, 1
	case 3:
		table, columns, checks = "city_mist_stock", "'active_training','garrison'", "'ck_city_training','ck_city_garrison'"
		shape = "column_type='json' AND ((column_name='active_training' AND is_nullable='YES') OR (column_name='garrison' AND is_nullable='NO'))"
		wantColumns, wantChecks = 2, 2
	default:
		return false, fmt.Errorf("unexpected migration 12 statement %d", step+1)
	}
	var haveColumns, haveChecks, haveShape int
	err := conn.QueryRowContext(ctx, `SELECT
 (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name=? AND column_name IN (`+columns+`)),
 (SELECT COUNT(*) FROM information_schema.table_constraints WHERE table_schema=DATABASE() AND table_name=? AND enforced='YES' AND constraint_type='CHECK' AND constraint_name IN (`+checks+`)),
 (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name=? AND column_name IN (`+columns+`) AND (`+shape+`))`,
		table, table, table).Scan(&haveColumns, &haveChecks, &haveShape)
	if err != nil {
		return false, err
	}
	if haveColumns == 0 && haveChecks == 0 {
		return false, nil
	}
	if haveColumns != wantColumns || haveChecks != wantChecks || haveShape != wantColumns {
		return false, fmt.Errorf("migration 12 has an incomplete training schema on %s", table)
	}
	return true, nil
}
