package settings

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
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
func Open(dsn string) (*sql.DB, error) {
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
	db, err := sql.Open("mysql", c.FormatDSN())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(12)
	db.SetMaxIdleConns(12)
	db.SetConnMaxLifetime(3 * time.Minute)
	return db, nil
}

func InitDb(dsn string) (*gorm.DB, error) {
	db, err := Open(dsn)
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
	return applyMigration(ctx, db, path, 1)
}

// MigrateMist verifies the original DDL before upgrading both supported worlds.
// A database may already contain v1 or v2 and live cities.
func MigrateMist(ctx context.Context, db *sql.DB, dir string) error {
	if err := Migrate(ctx, db, filepath.Join(dir, "000001_init.up.sql")); err != nil {
		return err
	}
	if err := applyMigration(ctx, db, filepath.Join(dir, "000002_mist_economy.up.sql"), 2); err != nil {
		return err
	}
	if err := applyMigration(ctx, db, filepath.Join(dir, "000003_service_relations.up.sql"), 3); err != nil {
		return err
	}
	if err := applyMigration(ctx, db, filepath.Join(dir, "000004_city_delivery.up.sql"), 4); err != nil {
		return err
	}
	if err := applyMigration(ctx, db, filepath.Join(dir, "000005_schema_comments.up.sql"), 5); err != nil {
		return err
	}
	if err := applyMigration(ctx, db, filepath.Join(dir, "000006_world_gold_policy.up.sql"), 6); err != nil {
		return err
	}
	if err := applyMigration(ctx, db, filepath.Join(dir, "000007_gold_wallet.up.sql"), 7); err != nil {
		return err
	}
	return applyMigration(ctx, db, filepath.Join(dir, "000008_gold_completion.up.sql"), 8)
}

func applyMigration(ctx context.Context, db *sql.DB, path string, version int) error {
	data, err := os.ReadFile(path)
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
		if _, err = conn.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("migration %d statement %d (DDL may be partially applied): %w", version, i+1, err)
		}
	}
	_, err = conn.ExecContext(ctx, "INSERT INTO schema_migration(version,sha256) VALUES(?,?)", version, digest)
	return err
}
