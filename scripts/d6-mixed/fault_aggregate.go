package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Include business commits from failed orchestration, never erase or replay them.
func aggregateFaults(config string) (ret error) {
	r, e := open(config)
	if e != nil {
		return e
	}
	defer r.db.Close()
	defer r.client.CloseIdleConnections()
	defer r.control.CloseIdleConnections()
	files, e := filepath.Glob(filepath.Join(r.c.Prefix, "fault-*", "manifest.json"))
	if e != nil {
		return e
	}
	r.m = manifest{Mode: "d6-fault", Run: fmt.Sprintf("d6-aggregate%d", time.Now().UnixNano()), World: r.f.World, Legacy: r.f.Legacy}
	runs := []string{}
	hasZero := false
	for _, file := range files {
		var m manifest
		b, e := os.ReadFile(file)
		if e != nil {
			return e
		}
		if e = json.Unmarshal(b, &m); e != nil {
			return e
		}
		if !strings.HasPrefix(m.Run, "d6f") && !strings.HasPrefix(m.Run, "d6x") && !strings.HasPrefix(m.Run, "d6r") {
			continue
		}
		if m.Mode != "d6-fault" || m.World != r.f.World || m.Legacy != r.f.Legacy {
			return errors.New("mixed fault manifest ownership")
		}
		if r.m.Signature == "" {
			r.m.Signature = m.Signature
		}
		if m.Signature != r.m.Signature {
			return errors.New("fault signature changed")
		}
		if m.InitialCounts == [3]int64{} {
			hasZero = true
		}
		for _, c := range m.Commands {
			if c.Order.ID > 0 {
				r.m.Commands = append(r.m.Commands, c)
			}
		}
		runs = append(runs, m.Run)
	}
	if !hasZero || len(r.m.Commands) == 0 {
		return errors.New("no original fault baseline or business commits")
	}
	r.out = filepath.Join(r.c.Prefix, "fault-"+r.m.Run)
	if e = os.Mkdir(r.out, 0700); e != nil {
		return e
	}
	r.r.Run = r.m.Run
	r.r.Metrics["source_runs"] = runs
	defer func() {
		r.r.Finished = time.Now().UTC()
		r.r.State = "passed"
		if ret != nil {
			r.r.State = "failed"
			r.r.Error = ret.Error()
		}
		_ = r.persist()
		fmt.Println("Aggregate report", r.out)
	}()
	return r.audit()
}
