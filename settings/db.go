package settings

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"my-clan-wars/config"
	"my-clan-wars/internal/citystate"
	"my-clan-wars/internal/sqlstats"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Open pins every pooled connection to UTC, strict SQL semantics and integer seconds.
func Open(dsn string) (*sql.DB, error) { return OpenPool(dsn, config.Database{}) }

func OpenPool(dsn string, limits config.Database) (*sql.DB, error) {
	if err := limits.Validate(); err != nil {
		return nil, err
	}
	limits = limits.Defaults()
	c, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, err
	}
	c.ParseTime = true
	c.Loc = time.UTC
	c.MultiStatements = false
	if c.Params == nil {
		c.Params = map[string]string{}
	}
	c.Params["time_zone"] = "'+00:00'"
	c.Params["sql_mode"] = "'ONLY_FULL_GROUP_BY,STRICT_TRANS_TABLES,NO_ZERO_IN_DATE,NO_ZERO_DATE,ERROR_FOR_DIVISION_BY_ZERO,NO_ENGINE_SUBSTITUTION'"
	c.Timeout = 5 * time.Second
	c.ReadTimeout = 15 * time.Second
	c.WriteTimeout = 15 * time.Second
	var db *sql.DB
	if os.Getenv("SLG_SQL_STATS") == "1" {
		connector, err := mysql.NewConnector(c)
		if err != nil {
			return nil, err
		}
		db = sql.OpenDB(sqlstats.Connector{Connector: connector})
	} else {
		db, err = sql.Open("mysql", c.FormatDSN())
		if err != nil {
			return nil, err
		}
	}
	db.SetMaxOpenConns(limits.MaxOpen)
	db.SetMaxIdleConns(limits.MaxIdle)
	db.SetConnMaxLifetime(limits.MaxLifetime)
	db.SetConnMaxIdleTime(limits.MaxIdleTime)
	return db, nil
}

func InitDb(dsn string) (*gorm.DB, error) {
	return InitDbPool(dsn, config.Database{})
}
func InitDbPool(dsn string, limits config.Database) (*gorm.DB, error) {
	db, err := OpenPool(dsn, limits)
	if err != nil {
		return nil, err
	}
	gdb, err := gorm.Open(gormmysql.New(gormmysql.Config{Conn: db}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		db.Close()
		return nil, err
	}
	return gdb, nil
}

// Migrate uses a connection-scoped lock; MySQL DDL is deliberately not treated as transactional.
func Migrate(ctx context.Context, db *sql.DB, path string) error {
	return applyMigration(ctx, db, os.DirFS(filepath.Dir(path)), filepath.Base(path), 1)
}

// MigrateMist verifies the original DDL before upgrading both supported worlds.
// A database may already contain v1 or v2 and live cities.
func MigrateMist(ctx context.Context, db *sql.DB, dir string) error {
	return MigrateFS(ctx, db, os.DirFS(dir))
}

const SchemaVersion = 32

// MigrateFS uses the same version order and checksums for disk and embedded SQL.
func MigrateFS(ctx context.Context, db *sql.DB, source fs.FS) error {
	for i, name := range []string{
		"000001_init.up.sql",
		"000002_mist_economy.up.sql",
		"000003_service_relations.up.sql",
		"000004_city_delivery.up.sql",
		"000005_schema_comments.up.sql",
		"000006_world_gold_policy.up.sql",
		"000007_gold_wallet.up.sql",
		"000008_gold_completion.up.sql",
		"000009_city_state.up.sql",
		"000010_city_state_ready.up.sql",
		"000011_city_cache.up.sql",
		"000012_mist_training.up.sql",
		"000013_mist_march.up.sql",
		"000014_actor_material_revision.up.sql",
		"000015_actor_asset_revision.up.sql",
		"000016_actor_fence.up.sql",
		"000017_battle_notification.up.sql",
		"000018_neutral_camps.up.sql",
		"000019_scouting.up.sql",
		"000020_mist_cavalry.up.sql",
		"000021_mist_gather.up.sql",
		"000022_mist_exploration.up.sql",
		"000023_city_governance.up.sql",
		"000024_alliance_reinforcements.up.sql",
		"000025_mist_settlement.up.sql",
		"000026_mist_siege.up.sql",
		"000027_mist_season.up.sql",
		"000028_mist_market.up.sql",
		"000029_mist_caravan_events.up.sql",
		"000030_mist_operations.up.sql",
		"000031_mist_troop_transfer.up.sql",
		"000032_mist_defense_request.up.sql",
	} {
		if err := applyMigration(ctx, db, source, name, i+1); err != nil {
			return err
		}
	}
	return nil
}

func applyMigration(ctx context.Context, db *sql.DB, source fs.FS, name string, version int) error {
	data, err := fs.ReadFile(source, name)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var locked int
	if err = conn.QueryRowContext(ctx, "SELECT GET_LOCK(CONCAT(DATABASE(), ':slg_migrate'),10)").Scan(&locked); err != nil {
		return err
	}
	if locked != 1 {
		return fmt.Errorf("migration lock unavailable")
	}
	defer conn.ExecContext(context.Background(), "SELECT RELEASE_LOCK(CONCAT(DATABASE(), ':slg_migrate'))")
	_, err = conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migration (version INT PRIMARY KEY, sha256 CHAR(64) NOT NULL, applied_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP)`)
	if err != nil {
		return err
	}
	var old string
	err = conn.QueryRowContext(ctx, "SELECT sha256 FROM schema_migration WHERE version=?", version).Scan(&old)
	if err == nil {
		if old != digest {
			return fmt.Errorf("migration %d checksum mismatch", version)
		}
		return nil
	}
	if err != sql.ErrNoRows {
		return err
	}
	if version == 1 {
		var count int
		if err = conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name<>'schema_migration'").Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return fmt.Errorf("unversioned/nonempty database: inspect partial DDL; use a new empty test database")
		}
	}
	if version == 10 {
		if err = citystate.Backfill(ctx, conn); err != nil {
			return fmt.Errorf("city state backfill: %w", err)
		}
	}
	if version == 12 {
		var military int
		if err = conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM city_troop)
 OR EXISTS(SELECT 1 FROM game_order WHERE queue_type=2)
 OR EXISTS(SELECT 1 FROM world_event WHERE event_type=2)`).Scan(&military); err != nil {
			return err
		}
		if military != 0 {
			return fmt.Errorf("migration 12 requires an empty military state; inspect existing future-use rows")
		}
	}
	if version == 13 {
		var military bool
		if err = conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM army_march)
 OR EXISTS(SELECT 1 FROM march_troop) OR EXISTS(SELECT 1 FROM battle_report)
 OR EXISTS(SELECT 1 FROM world_event WHERE subject_type=2 OR event_type IN (3,4))`).Scan(&military); err != nil {
			return err
		}
		if military {
			return fmt.Errorf("migration 13 requires empty march tables and events")
		}
	}
	// Each version contains no procedures or semicolons inside literals.
	var clean strings.Builder
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			clean.WriteString(line)
			clean.WriteByte('\n')
		}
	}
	for i, stmt := range strings.Split(clean.String(), ";") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if version == 12 {
			applied, checkErr := trainingDDLApplied(ctx, conn, i)
			if checkErr != nil {
				return checkErr
			}
			if applied {
				continue
			}
		}
		if version == 13 {
			applied, checkErr := marchDDLApplied(ctx, conn, i)
			if checkErr != nil {
				return checkErr
			}
			if applied {
				continue
			}
		}
		if _, err = conn.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("migration %d statement %d (DDL may be partially applied): %w", version, i+1, err)
		}
	}
	_, err = conn.ExecContext(ctx, "INSERT INTO schema_migration(version,sha256) VALUES(?,?)", version, digest)
	return err
}
