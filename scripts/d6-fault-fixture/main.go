// Creates a new isolated test world without replacing existing worlds or schema.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-sql-driver/mysql"
	"my-clan-wars/services"
	"my-clan-wars/settings"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func run() error {
	repo, e := os.Getwd()
	if e != nil {
		return e
	}
	work := filepath.Join(repo, ".local/d6-vm")
	output := filepath.Join(work, "fault-fixture")
	if _, e = os.Stat(output); !os.IsNotExist(e) {
		return errors.New("fault fixture already exists; preserve it")
	}
	cfg, e := mysql.ParseDSN(os.Getenv("SLG_D6_ADMIN_DSN"))
	if e != nil || cfg.Addr != "127.0.0.1:13326" || !strings.HasPrefix(cfg.DBName, "slg_test_") {
		return errors.New("requires owned loopback 13326 database")
	}
	b, e := os.ReadFile(filepath.Join(work, "database.json"))
	if e != nil {
		return e
	}
	var owner struct{ Database string }
	if e = json.Unmarshal(b, &owner); e != nil {
		return e
	}
	if owner.Database != cfg.DBName {
		return errors.New("database ownership mismatch")
	}
	b, e = os.ReadFile(filepath.Join(work, "fixture/fixture.json"))
	if e != nil {
		return e
	}
	var original struct{ World, Legacy int64 }
	if e = json.Unmarshal(b, &original); e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db, e := settings.InitDb(cfg.FormatDSN())
	if e != nil {
		return errors.New("connect failed")
	}
	g, e := services.New(db)
	if e != nil {
		return e
	}
	defer g.DB.Close()
	var versions, pending int
	if e = g.DB.QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM schema_migration),(SELECT COUNT(*) FROM world_event WHERE status<>1)").Scan(&versions, &pending); e != nil {
		return e
	}
	if versions != settings.SchemaVersion || pending != 0 {
		return errors.New("require migrated idle rehearsal database")
	}
	if e = os.Mkdir(output, 0700); e != nil {
		return e
	}
	run := fmt.Sprintf("d6f%d", time.Now().UnixNano())
	w, e := g.CreateMistWorld(ctx, run, 4242, os.DirFS("docs/design"))
	if e != nil {
		return e
	}
	var faction int64
	if e = g.DB.QueryRowContext(ctx, "SELECT MIN(f.id) FROM cfg_faction f JOIN game_world w ON f.ruleset_id=w.ruleset_id WHERE w.id=?", w).Scan(&faction); e != nil {
		return e
	}
	type actor struct {
		Player, City int64
		Token        string
	}
	f := struct {
		World, Legacy int64
		Players       []actor
	}{World: w, Legacy: original.Legacy}
	var identities strings.Builder
	for i := 0; i < 32; i++ {
		name := fmt.Sprintf("%s-%02d", run, i)
		p, e := g.CreateDevPlayer(ctx, name)
		if e != nil {
			return e
		}
		c, e := g.JoinMist(ctx, w, p, faction, name)
		if e != nil {
			return e
		}
		var key [32]byte
		if _, e = rand.Read(key[:]); e != nil {
			return e
		}
		token := fmt.Sprintf("%x", key)
		f.Players = append(f.Players, actor{p, c.CityID, token})
		fmt.Fprintf(&identities, "%x %d %d\n", sha256.Sum256([]byte(token)), p, time.Now().Add(48*time.Hour).Unix())
		b, e = json.MarshalIndent(f, "", "  ")
		if e != nil {
			return e
		}
		if e = os.WriteFile(filepath.Join(output, "fixture.json"), b, 0600); e != nil {
			return e
		}
		if e = os.WriteFile(filepath.Join(output, "identities.txt"), []byte(identities.String()), 0600); e != nil {
			return e
		}
	}
	fmt.Println("Created dedicated fault world and 32 cities; original worlds preserved.")
	return nil
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
