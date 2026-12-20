package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"
)

func verifyE1Watermarks(r *runner, d e1Dataset) error {
	before := d.OriginalWatermarks
	if before == nil {
		if e := closureRead(filepath.Join(d.Directory, "original-watermarks.json"), &before); e != nil {
			return fmt.Errorf("initial watermark evidence missing")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, e := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return e
	}
	defer tx.Rollback()
	after, e := closureWatermarks(ctx, tx)
	if e != nil {
		return e
	}
	for world, at := range before {
		now, ok := after[world]
		if !ok || now.Before(at) {
			return fmt.Errorf("original world watermark regressed")
		}
	}
	return nil
}

func validateE1Dataset(r *runner, d e1Dataset) error {
	if d.State != "prepared_retained" || len(d.Actors) != 3 || d.ReadRate <= 0 || d.WriteRate <= 0 || d.WriteRate > 40 || !strings.HasPrefix(d.Run, "e1-") {
		return fmt.Errorf("invalid E1 manifest")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	worlds := map[int64]bool{}
	for _, w := range d.Worlds {
		if worlds[w] || w <= d.Limits["game_world"].Max {
			return fmt.Errorf("E1 world is not new and unique")
		}
		worlds[w] = true
		var name string
		if e := r.db.QueryRowContext(ctx, "SELECT name FROM game_world WHERE id=?", w).Scan(&name); e != nil || !strings.HasPrefix(name, d.Run+"-r") {
			return fmt.Errorf("E1 world ownership mismatch")
		}
	}
	tokens := map[int64]string{}
	for _, a := range r.f.Players {
		tokens[a.Player] = a.Token
	}
	cities := map[int64]bool{}
	for _, trial := range d.Actors {
		if len(trial) != d.WriteRate*720 {
			return fmt.Errorf("E1 trial fixture coverage mismatch")
		}
		for _, a := range trial {
			if !worlds[a.World] || cities[a.Actor.City] || a.Actor.City <= d.Limits["city"].Max || tokens[a.Actor.Player] == "" || tokens[a.Actor.Player] != a.Actor.Token {
				return fmt.Errorf("E1 actor ownership mismatch")
			}
			cities[a.Actor.City] = true
		}
	}
	return nil
}

// Recheck existing measurements only. Never reruns requests or rewrites the
// original failed driver result; a tooling failure remains visible evidence.
func auditRecordedE1(config, dataset string) (ret error) {
	r, e := open(config)
	if e != nil {
		return e
	}
	defer r.db.Close()
	dataset, e = closureOwned(filepath.Dir(r.c.Prefix), dataset)
	if e != nil {
		return e
	}
	var d e1Dataset
	if e = closureRead(dataset, &d); e != nil {
		return e
	}
	if filepath.Dir(dataset) != d.Directory {
		return fmt.Errorf("E1 path ownership mismatch")
	}
	if e = validateE1Dataset(r, d); e != nil {
		return e
	}
	if _, e = os.Stat(filepath.Join(d.Directory, "run-finished.json")); e != nil {
		return fmt.Errorf("measurement has not finished")
	}
	path := filepath.Join(d.Directory, fmt.Sprintf("recorded-audit-%d.json", time.Now().UnixNano()))
	report := map[string]any{"started": time.Now().UTC(), "run": d.Run, "scope": "read-only audit of existing recorded attempts; no new requests", "original_result_preserved": true, "state": "running"}
	defer func() {
		report["finished"] = time.Now().UTC()
		if ret != nil {
			report["state"] = "failed"
			report["error"] = ret.Error()
		}
		_ = save(path, report)
		fmt.Println("Recorded E1 audit", path)
	}()
	file, e := os.Open(filepath.Join(d.Directory, "attempts.jsonl"))
	if e != nil {
		return e
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	var all []e1Attempt
	ids := map[string]bool{}
	for {
		var a e1Attempt
		e = decoder.Decode(&a)
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
		if ids[a.Request] {
			return fmt.Errorf("duplicate attempt ID")
		}
		ids[a.Request] = true
		all = append(all, a)
	}
	var phases []map[string]any
	targets := true
	for trial := 1; trial <= 3; trial++ {
		for _, phase := range []struct {
			name    string
			seconds int
		}{{"warmup", 120}, {"steady", 600}} {
			row := map[string]any{"trial": trial, "phase": phase.name}
			var bad, total int
			for _, kind := range []string{"read", "build"} {
				var group []e1Attempt
				for _, a := range all {
					if a.Trial == trial && a.Phase == phase.name && a.Kind == kind {
						group = append(group, a)
					}
				}
				s := e1Summarize(group, phase.seconds)
				rate := d.ReadRate
				if kind == "build" {
					rate = d.WriteRate
				}
				if s.Planned != rate*phase.seconds {
					return fmt.Errorf("recorded measurement incomplete")
				}
				row[kind] = s
				total += s.Planned
				bad += s.Unexpected
				if phase.name == "steady" && (s.DriverOmitted > 0 || kind == "read" && s.P95MS > 100 || kind == "build" && s.P95MS > 200) {
					targets = false
				}
			}
			if phase.name == "steady" && float64(bad)/float64(total) >= 0.001 {
				targets = false
			}
			phases = append(phases, row)
		}
	}
	report["phases"] = phases
	report["suggested_first_tier_targets_passed"] = targets
	audit, e := e1Audit(r, d, all)
	report["audit"] = audit
	if e != nil {
		return e
	}
	after, e := e1Preservation(context.Background(), r.db, d.Limits)
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(d.Limits, after) {
		return fmt.Errorf("original business rows changed")
	}
	report["original_tables_unchanged"] = len(after)
	if e = verifyE1Watermarks(r, d); e != nil {
		return e
	}
	report["original_watermarks_monotonic"] = true
	report["state"] = "passed_with_limits"
	if !targets {
		report["state"] = "targets_not_met"
	}
	return nil
}
