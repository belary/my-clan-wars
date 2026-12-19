package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-sql-driver/mysql"
	"my-clan-wars/internal/entry"
	"my-clan-wars/models"
	"my-clan-wars/settings"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func open(config string) (*runner, error) {
	if e := checkDSN(os.Getenv("SLG_D6_ADMIN_DSN")); e != nil {
		return nil, e
	}
	c, e := entry.Load(config)
	if e != nil {
		return nil, e
	}
	var f fixture
	b, e := os.ReadFile(c.Fixture)
	if e != nil {
		return nil, e
	}
	if e = json.Unmarshal(b, &f); e != nil || len(f.Players) != 32 {
		return nil, errors.New("requires original 32-city fixture")
	}
	cfg, _ := mysql.ParseDSN(os.Getenv("SLG_D6_ADMIN_DSN"))
	receipt, e := os.ReadFile(filepath.Join(filepath.Dir(c.Prefix), "database.json"))
	if e != nil {
		return nil, e
	}
	var owner struct {
		Database string
		Port     int
	}
	if json.Unmarshal(bytes.TrimPrefix(receipt, []byte{239, 187, 191}), &owner) != nil || owner.Database != cfg.DBName || owner.Port != 13326 {
		return nil, errors.New("database ownership mismatch")
	}
	db, e := settings.Open(cfg.FormatDSN())
	if e != nil {
		return nil, errors.New("rehearsal database connect failed")
	}
	roots := x509.NewCertPool()
	pem, e := os.ReadFile(filepath.Join(c.Prefix, "tls/entry.crt"))
	if e != nil {
		db.Close()
		return nil, e
	}
	if !roots.AppendCertsFromPEM(pem) {
		db.Close()
		return nil, errors.New("invalid rehearsal CA")
	}
	key, e := os.ReadFile(filepath.Join(c.Prefix, "control.key"))
	if e != nil {
		db.Close()
		return nil, e
	}
	r := &runner{c: c, f: f, db: db, key: key, client: &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, control: &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{}}, r: report{Started: time.Now().UTC(), State: "running", Stages: map[string]bool{}, Metrics: map[string]any{}}}
	return r, nil
}
func loadEconomy(ctx context.Context, tx *sql.Tx, city int64) (models.MistEconomy, error) {
	r, e := models.LoadMist(ctx, tx, city)
	if e != nil {
		return r, e
	}
	rows, e := tx.QueryContext(ctx, "SELECT cb.id,cb.slot_no,b.code,cb.level,l.effects FROM city_building cb JOIN cfg_building b ON b.id=cb.building_type_id LEFT JOIN cfg_building_level l ON l.building_type_id=b.id AND l.level=cb.level WHERE cb.city_id=? ORDER BY cb.slot_no", city)
	if e != nil {
		return r, e
	}
	defer rows.Close()
	var sites []models.Site
	for rows.Next() {
		var site models.Site
		var effects []byte
		if e = rows.Scan(&site.ID, &site.Slot, &site.Code, &site.Level, &effects); e != nil {
			return r, e
		}
		if site.Slot <= 18 {
			site.Value = 3
		}
		if site.Level > 0 {
			var effect struct{ Population, Value int64 }
			if e = json.Unmarshal(effects, &effect); e != nil {
				return r, e
			}
			site.Population, site.Value = effect.Population, effect.Value
		}
		sites = append(sites, site)
	}
	if e = rows.Err(); e != nil {
		return r, e
	}
	return r.WithSites(sites)
}
func counts(ctx context.Context, tx *sql.Tx, world int64) ([3]int64, error) {
	var c [3]int64
	for i, table := range []string{"command_request", "game_order", "world_event"} {
		if e := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE world_id=?", world).Scan(&c[i]); e != nil {
			return c, e
		}
	}
	return c, nil
}
func signature(ctx context.Context, tx *sql.Tx, legacy int64) (string, error) {
	var levels, checksum, wallets, balance, gold int64
	if e := tx.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(SUM(CRC32(CONCAT_WS('|',building_type_id,level,cost,effects))),0) FROM cfg_building_level").Scan(&levels, &checksum); e != nil {
		return "", e
	}
	if e := tx.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(SUM(balance),0) FROM gold_wallet").Scan(&wallets, &balance); e != nil {
		return "", e
	}
	if e := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM gold_ledger").Scan(&gold); e != nil {
		return "", e
	}
	old, e := counts(ctx, tx, legacy)
	if e != nil {
		return "", e
	}
	return fmt.Sprintf("%d/%d/%d/%d/%d/%v", levels, checksum, wallets, balance, gold, old), nil
}
func (r *runner) preflight() error {
	if e := r.waitRoute("AB"); e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tx, e := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_migration").Scan(new(int)); e != nil {
		return e
	}
	r.m.InitialCounts, e = counts(ctx, tx, r.f.World)
	if e != nil {
		return e
	}
	r.m.Signature, e = signature(ctx, tx, r.f.Legacy)
	if e != nil {
		return e
	}
	for index := 1; index <= 22; index++ {
		a := r.f.Players[index]
		cmd := expected{Player: a.Player, City: a.City}
		var orders, level int
		if e = tx.QueryRowContext(ctx, "SELECT c.world_player_id,(SELECT COUNT(*) FROM game_order o WHERE o.city_id=c.id),(SELECT level FROM city_building WHERE city_id=c.id AND slot_no=2),COALESCE((SELECT MAX(id) FROM resource_ledger WHERE city_id=c.id),0) FROM city c JOIN world_player wp ON wp.id=c.world_player_id WHERE c.id=? AND c.world_id=? AND wp.player_id=?", a.City, r.f.World, a.Player).Scan(&cmd.Before.Member, &orders, &level, &cmd.Before.Ledger); e != nil {
			return e
		}
		if orders != 0 || level != 0 {
			return fmt.Errorf("city %d already used; preserve previous runs and reserve new idle cities", a.City)
		}
		cmd.Before.Economy, e = loadEconomy(ctx, tx, a.City)
		if e != nil {
			return e
		}
		cmd.Before.Carry = cmd.Before.Economy.Carry
		r.m.Commands = append(r.m.Commands, cmd)
	}
	return r.stage("M1")
}
func execute(config, auditPath, resumePath string) (ret error) {
	r, e := open(config)
	if e != nil {
		return e
	}
	defer r.db.Close()
	defer r.client.CloseIdleConnections()
	defer r.control.CloseIdleConnections()
	if auditPath != "" {
		abs, err := filepath.Abs(auditPath)
		if err != nil {
			return err
		}
		if !strings.HasPrefix(abs, r.c.Prefix+string(os.PathSeparator)) || filepath.Base(abs) != "manifest.json" {
			return errors.New("audit requires owned manifest")
		}
		auditPath = abs
		b, e := os.ReadFile(auditPath)
		if e != nil {
			return e
		}
		if e = json.Unmarshal(b, &r.m); e != nil {
			return e
		}
		r.out = filepath.Dir(auditPath)
		if r.m.World != r.f.World || r.m.Legacy != r.f.Legacy {
			return errors.New("audit world mismatch")
		}
		if e = r.audit(); e != nil {
			return e
		}
		if r.m.Mode == "d6-fault" {
			return nil
		}
		previous, e := os.ReadFile(filepath.Join(r.out, "result.json"))
		if e != nil {
			return e
		}
		if e = json.Unmarshal(previous, &r.r); e != nil {
			return e
		}
		if e = r.metrics(); e != nil {
			return e
		}
		return save(filepath.Join(r.out, "metrics-recheck.json"), r.r.Metrics)
	}
	if resumePath != "" {
		abs, err := filepath.Abs(resumePath)
		if err != nil {
			return err
		}
		if !strings.HasPrefix(abs, r.c.Prefix+string(os.PathSeparator)) || filepath.Base(abs) != "manifest.json" {
			return errors.New("resume requires owned manifest")
		}
		b, err := os.ReadFile(abs)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(b, &r.m); err != nil {
			return err
		}
		r.out = filepath.Dir(abs)
		previous, err := os.ReadFile(filepath.Join(r.out, "result.json"))
		if err != nil {
			return err
		}
		if err = json.Unmarshal(previous, &r.r); err != nil {
			return err
		}
		r.sequence.Store(int64(len(r.r.Attempts)))
		if r.m.World != r.f.World || len(r.m.Commands) != 22 || !r.r.Stages["M2"] || r.r.Stages["M3"] {
			return errors.New("unsupported resume stage")
		}
		for i, c := range r.m.Commands {
			if c.City != r.f.Players[i+1].City || c.Player != r.f.Players[i+1].Player {
				return errors.New("resume fixture mismatch")
			}
		}
		for _, a := range r.r.Attempts {
			if a.Phase == "warm" || a.Phase == "mixed" {
				return errors.New("cannot resume interrupted load")
			}
		}
		if err = os.WriteFile(filepath.Join(r.out, fmt.Sprintf("result-before-resume-%d.json", time.Now().UnixNano())), previous, 0600); err != nil {
			return err
		}
		r.r.State = "running"
		r.r.Error = ""
		r.r.Metrics["resumed_utc"] = time.Now().UTC()
	} else {
		r.m = manifest{Run: fmt.Sprintf("d6m%d", time.Now().UnixNano()), World: r.f.World, Legacy: r.f.Legacy}
		r.r.Run = r.m.Run
		r.out = filepath.Join(r.c.Prefix, "mixed-"+r.m.Run)
		if e = os.Mkdir(r.out, 0700); e != nil {
			return e
		}
	}
	defer func() {
		r.r.Finished = time.Now().UTC()
		if ret != nil {
			r.r.State = "failed"
			r.r.Error = ret.Error()
		} else {
			r.r.State = "passed"
		}
		if e := r.persist(); ret == nil && e != nil {
			ret = e
		}
		fmt.Println("Run report", r.out)
	}()
	if resumePath == "" {
		if e = r.preflight(); e != nil {
			return e
		}
	}
	if e = r.idem(); e != nil {
		return e
	}
	if e = r.load(); e != nil {
		return e
	}
	fmt.Println("Waiting for original due times; no further city writes")
	if e = r.await(); e != nil {
		return e
	}
	if e = r.audit(); e != nil {
		return e
	}
	if e = r.stage("M5"); e != nil {
		return e
	}
	if e = r.metrics(); e != nil {
		return e
	}
	return nil
}
