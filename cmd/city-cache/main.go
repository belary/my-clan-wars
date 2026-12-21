// Local maintenance only. Operators must drain world-wide mutations before
// activation and use a new generation for every attempt.
package main

import (
	"context"
	"flag"
	"github.com/go-sql-driver/mysql"
	"log"
	"my-clan-wars/internal/citycache"
	"my-clan-wars/settings"
	"net"
	"os"
	"strings"
	"time"
)

func main() {
	action := flag.String("action", "", "enable or disable")
	previous := flag.String("previous", "", "expected previous cache generation")
	flag.Parse()
	dsn := os.Getenv("SLG_TEST_DSN")
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || cfg.Net != "tcp" || !strings.HasPrefix(cfg.DBName, "slg_test_") {
		log.Fatal("expected a named isolated database")
	}
	host, port, err := net.SplitHostPort(cfg.Addr)
	if err != nil || !net.ParseIP(host).IsLoopback() || port == "3308" {
		log.Fatal("expected isolated loopback MySQL")
	}
	_, admin, err := citycache.Load(os.Getenv("SLG_CITY_CACHE_FILE"), os.Getenv("SLG_CITY_ADMIN_PASSWORD"), true)
	if err != nil {
		log.Fatal(err)
	}
	defer admin.Close()
	db, err := settings.Open(dsn)
	if err != nil {
		log.Fatal("database unavailable")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	switch *action {
	case "enable":
		err = admin.Enable(ctx, db, *previous)
	case "disable":
		err = admin.Disable(ctx, db)
	default:
		log.Fatal("choose enable or disable")
	}
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("city cache %s world=%d generation=%s", *action, admin.Binding().World, admin.Binding().Generation)
}
