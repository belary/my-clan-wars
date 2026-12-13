// Package testdb creates a disposable local MySQL database per test.
package testdb

import (
	"crypto/rand"
	"fmt"
	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"my-clan-wars/settings"
	"net"
	"os"
	"testing"
)

func Open(t *testing.T) *gorm.DB {
	t.Helper()
	db, _ := OpenWithDSN(t)
	return db
}

// OpenWithDSN also returns the isolated connection string for child API
// processes. Keep it in their environment, never in arguments or logs.
func OpenWithDSN(t *testing.T) (*gorm.DB, string) {
	t.Helper()
	dsn := os.Getenv("SLG_TEST_DSN")
	if dsn == "" {
		t.Skip("SLG_TEST_DSN unset: real MySQL integration test skipped")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	host, _, err := net.SplitHostPort(cfg.Addr)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() || cfg.DBName != "" {
		t.Fatal("SLG_TEST_DSN must target loopback TCP with no database; tests create isolated slg_test_* databases")
	}
	admin, err := settings.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	var random [8]byte
	if _, err = rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	database := fmt.Sprintf("slg_test_%x", random)
	if _, err = admin.Exec("CREATE DATABASE " + database + " CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP DATABASE " + database); err != nil {
			t.Error(err)
		}
	})
	cfg.DBName = database
	gdb, err := settings.InitDb(cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	pool, err := gdb.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	return gdb, cfg.FormatDSN()
}
