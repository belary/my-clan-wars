package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func verifyRollingReport(config, path string) error {
	r, e := open(config)
	if e != nil {
		return e
	}
	defer r.db.Close()
	defer r.client.CloseIdleConnections()
	defer r.control.CloseIdleConnections()
	abs, e := filepath.Abs(path)
	if e != nil || !strings.HasPrefix(abs, r.c.Prefix+string(os.PathSeparator)) || filepath.Base(abs) != "result.json" {
		return errors.New("requires owned rolling result")
	}
	b, e := os.ReadFile(abs)
	if e != nil {
		return e
	}
	if e = json.Unmarshal(b, &r.r); e != nil {
		return e
	}
	if !strings.HasPrefix(r.r.Run, "d6r") || r.r.State != "passed" {
		return errors.New("rolling run did not pass")
	}
	for _, stage := range []string{"B-worker-v2-reject-false", "B-api-v2-reject-false", "A-worker-v2-reject-false", "A-api-v2-reject-false", "B-api-v2-reject-true", "B-api-v1-reject-false", "B-worker-v1-reject-false", "A-worker-v1-reject-false", "A-api-v1-reject-false", "cross-version-original-replay", "natural-completion-1", "natural-completion-2", "rolling-and-full-rollback-audit"} {
		if !r.r.Stages[stage] {
			return fmt.Errorf("rolling evidence missing %s", stage)
		}
	}
	type row struct {
		Attempt, Upstream string
		Status            int
		At                time.Time
	}
	log, e := os.Open(filepath.Join(r.c.Prefix, "logs/access.jsonl"))
	if e != nil {
		return e
	}
	defer log.Close()
	rows := map[string]row{}
	duplicates := map[string]bool{}
	scanner := bufio.NewScanner(log)
	for scanner.Scan() {
		var v row
		if json.Unmarshal(scanner.Bytes(), &v) == nil && strings.HasPrefix(v.Attempt, r.r.Run+"-") {
			if _, exists := rows[v.Attempt]; exists {
				duplicates[v.Attempt] = true
			}
			rows[v.Attempt] = v
		}
	}
	if e = scanner.Err(); e != nil {
		return e
	}
	latencies := map[string][]int64{}
	replays := []string{}
	for _, a := range r.r.Attempts {
		v, exists := rows[a.ID]
		if !exists || duplicates[a.ID] || a.Status != 200 || a.Error != "" || v.Status != 200 {
			return errors.New("rolling attempt failed, duplicated or missing from upstream logs")
		}
		node := ""
		for _, n := range r.c.Nodes {
			if v.Upstream == n.Address {
				node = n.Name
			}
		}
		if node == "" {
			return errors.New("unknown upstream or automatic retry")
		}
		latencies[node] = append(latencies[node], a.Milliseconds)
		if a.Phase == "replay" {
			replays = append(replays, node)
		}
	}
	if len(replays) < 3 || replays[0] != "A" || replays[1] != "B" {
		return errors.New("cross-version original retries did not reach A then B")
	}
	// Require actual upstream evidence during the failed candidate's exclusion window.
	operations, e := filepath.Glob(filepath.Join(filepath.Dir(r.c.Prefix), "rolling", "*", "operation-*.json"))
	if e != nil {
		return e
	}
	candidateReads := 0
	for _, path := range operations {
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var op struct {
			State                       string
			RejectedCandidate           bool
			Started, Finished, Excluded time.Time
		}
		if json.Unmarshal(b, &op) != nil || !op.RejectedCandidate || op.State != "candidate-rejected" || op.Started.Before(r.r.Started) || op.Finished.After(r.r.Finished) {
			continue
		}
		for _, v := range rows {
			if !v.At.Before(op.Excluded.Add(time.Second)) && v.At.Before(op.Finished.Add(-time.Second)) {
				if v.Upstream != r.c.Nodes[0].Address || r.c.Nodes[0].Name != "A" {
					return errors.New("failed B candidate received traffic after exclusion")
				}
				candidateReads++
			}
		}
	}
	if candidateReads == 0 {
		return errors.New("failed candidate exclusion has no upstream evidence")
	}
	metrics := map[string]any{"run": r.r.Run, "attempts": len(r.r.Attempts), "unexpected_errors": 0, "automatic_retries": 0, "first_cross_version_replays": replays[:2], "connection_sampling": r.r.Metrics}
	metrics["failed_candidate_reads_to_A"] = candidateReads
	for _, node := range []string{"A", "B"} {
		values := latencies[node]
		if len(values) == 0 {
			return errors.New("both upstreams were not observed")
		}
		sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
		metrics[node] = map[string]any{"attempts": len(values), "p95_ms": percentile(values, 95), "p99_ms": percentile(values, 99)}
	}
	if e = save(filepath.Join(filepath.Dir(abs), "rolling-route-verification.json"), metrics); e != nil {
		return e
	}
	fmt.Printf("PASS rolling routes %d attempts; original replay A then B; zero unexpected errors\n", len(r.r.Attempts))
	return nil
}
