// d6-fixture seeds an empty script-created local rehearsal database.
// Run from backend; credentials and outputs remain under .local.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"my-clan-wars/services"
	"my-clan-wars/settings"
)

type player struct {
	Player int64
	City   int64
	Token  string
}

func validateTarget() error {
	cfg, e := mysql.ParseDSN(os.Getenv("SLG_D6_ADMIN_DSN"))
	if e != nil {
		return fmt.Errorf("invalid fixture DSN")
	}
	host, port, e := net.SplitHostPort(cfg.Addr)
	if e != nil || host != "127.0.0.1" || port != "13326" || !regexp.MustCompile("^slg_test_[0-9a-f]{16}$").MatchString(cfg.DBName) {
		return fmt.Errorf("requires dedicated loopback 13326 test database")
	}
	return nil
}
func run() error {
	cfg, e := mysql.ParseDSN(os.Getenv("SLG_D6_ADMIN_DSN"))
	if e != nil {
		return fmt.Errorf("invalid fixture DSN")
	}
	host, port, e := net.SplitHostPort(cfg.Addr)
	if e != nil || host != "127.0.0.1" || port != "13326" || !regexp.MustCompile("^slg_test_[0-9a-f]{16}$").MatchString(cfg.DBName) {
		return fmt.Errorf("fixture requires script-created loopback 13326 test database")
	}
	out := os.Getenv("SLG_D6_OUTPUT")
	repo, e := os.Getwd()
	if e != nil {
		return e
	}
	abs, e := filepath.Abs(out)
	if e != nil {
		return e
	}
	root := filepath.Join(repo, ".local") + string(os.PathSeparator)
	if !strings.HasPrefix(abs, root) {
		return fmt.Errorf("fixture output must be under .local")
	}
	if _, e = os.Stat(abs); !os.IsNotExist(e) {
		return fmt.Errorf("fixture output already exists")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db, e := settings.InitDb(cfg.FormatDSN())
	if e != nil {
		return fmt.Errorf("fixture connect failed")
	}
	game, e := services.New(db)
	if e != nil {
		return e
	}
	defer game.DB.Close()
	var tables int
	if e = game.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE()").Scan(&tables); e != nil {
		return e
	}
	if tables != 0 {
		return fmt.Errorf("fixture requires an empty database")
	}
	if e = settings.MigrateMist(ctx, game.DB, "migrations"); e != nil {
		return e
	}
	legacy, e := game.CreateDevWorld(ctx, "d6-legacy", 42)
	if e != nil {
		return e
	}
	world, e := game.CreateMistWorld(ctx, "d6-vm", 42, os.DirFS("docs/design"))
	if e != nil {
		return e
	}
	var faction int64
	if e = game.DB.QueryRowContext(ctx, "SELECT MIN(f.id) FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=?", world).Scan(&faction); e != nil {
		return e
	}
	var players []player
	var rows strings.Builder
	for i := 0; i < 32; i++ {
		name := fmt.Sprintf("d6-vm-%02d", i)
		p, e := game.CreateDevPlayer(ctx, name)
		if e != nil {
			return e
		}
		c, e := game.JoinMist(ctx, world, p, faction, name)
		if e != nil {
			return e
		}
		var key [32]byte
		if _, e = rand.Read(key[:]); e != nil {
			return e
		}
		token := fmt.Sprintf("%x", key)
		players = append(players, player{p, c.CityID, token})
		fmt.Fprintf(&rows, "%x %d %d\n", sha256.Sum256([]byte(token)), p, time.Now().Add(48*time.Hour).Unix())
	}
	if e = os.Mkdir(abs, 0700); e != nil {
		return e
	}
	if e = os.WriteFile(filepath.Join(abs, "identities.txt"), []byte(rows.String()), 0600); e != nil {
		return e
	}
	b, e := json.MarshalIndent(struct {
		World, Legacy int64
		Players       []player
	}{world, legacy, players}, "", "  ")
	if e != nil {
		return e
	}
	if e = os.WriteFile(filepath.Join(abs, "fixture.json"), b, 0600); e != nil {
		return e
	}
	fmt.Println("Created 32 isolated cities and identities; credentials not printed.")
	return nil
}
func main() {
	var err error
	if len(os.Args) == 2 && os.Args[1] == "-audit" {
		err = audit()
	} else {
		err = run()
	}
	if e := err; e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
