package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func (r *runner) ssh(command string) error {
	work := filepath.Dir(r.c.Prefix)
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ssh", "-i", filepath.Join(work, "ssh/id_ed25519"), "-o", "UserKnownHostsFile="+filepath.Join(work, "ssh/known_hosts"), "-o", "StrictHostKeyChecking=yes", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "d6@172.20.178.134", command)
	if b, e := cmd.CombinedOutput(); e != nil {
		return fmt.Errorf("owned VM command failed: %w (%s)", e, strings.TrimSpace(string(b)))
	}
	return nil
}
func (r *runner) hostAction(action string) error {
	repo, e := os.Getwd()
	if e != nil {
		return e
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-File", filepath.Join(repo, "scripts/d6-fault-host.ps1"), "-Action", action)
	log, e := os.OpenFile(filepath.Join(r.out, "host-actions.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer log.Close()
	cmd.Stdout = log
	cmd.Stderr = log
	if e := cmd.Run(); e != nil {
		return fmt.Errorf("owned host action failed: %w", e)
	}
	return nil
}
func (r *runner) reserveFault(count int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tx, e := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return e
	}
	defer tx.Rollback()
	r.m.InitialCounts, e = counts(ctx, tx, r.m.World)
	if e != nil {
		return e
	}
	r.m.Signature, e = signature(ctx, tx, r.f.Legacy)
	if e != nil {
		return e
	}
	for _, a := range r.f.Players {
		var orders, level int
		cmd := expected{Player: a.Player, City: a.City}
		e = tx.QueryRowContext(ctx, "SELECT c.world_player_id,(SELECT COUNT(*) FROM game_order WHERE city_id=c.id),(SELECT level FROM city_building WHERE city_id=c.id AND slot_no=2),COALESCE((SELECT MAX(id) FROM resource_ledger WHERE city_id=c.id),0) FROM city c JOIN world_player wp ON wp.id=c.world_player_id WHERE c.world_id=? AND c.id=? AND wp.player_id=?", r.m.World, a.City, a.Player).Scan(&cmd.Before.Member, &orders, &level, &cmd.Before.Ledger)
		if e != nil {
			return e
		}
		if orders != 0 || level != 0 {
			continue
		}
		cmd.Before.Economy, e = loadEconomy(ctx, tx, a.City)
		if e != nil {
			return e
		}
		cmd.Before.Carry = cmd.Before.Economy.Carry
		r.m.Commands = append(r.m.Commands, cmd)
		if len(r.m.Commands) == count {
			return r.persist()
		}
	}
	return errors.New("not enough idle fault cities")
}
func (r *runner) actorIndex(city int64) int {
	for i, a := range r.f.Players {
		if a.City == city {
			return i
		}
	}
	return -1
}
func (r *runner) faultOrder(which int, phase string) error {
	c := &r.m.Commands[which]
	c.Request = r.m.Run + "-" + phase
	c.Phase = phase
	if e := r.persist(); e != nil {
		return e
	}
	b, code, _, e := r.request(context.Background(), r.actorIndex(c.City), phase, "new_write", body(c.Request, 1), false, time.Time{})
	if e != nil || code != 200 {
		return fmt.Errorf("%s create returned %d", phase, code)
	}
	c.Order, e = order(b)
	if e != nil {
		return e
	}
	return r.persist()
}
func (r *runner) faultReplay(which int) error {
	c := r.m.Commands[which]
	b, code, _, e := r.request(context.Background(), r.actorIndex(c.City), "replay", "replay", body(c.Request, 1), false, time.Time{})
	if e != nil || code != 200 {
		return errors.New("survivor original request retry failed")
	}
	o, e := order(b)
	if e != nil || o != c.Order {
		return errors.New("survivor retry changed result")
	}
	return nil
}
func (r *runner) isolate(node string) error {
	other := "A"
	if node == "A" {
		other = "B"
	}
	if e := r.controlChange(other, true); e != nil {
		return e
	}
	if e := r.controlChange(node, false); e != nil {
		return e
	}
	return r.waitRoute(node)
}
func (r *runner) restore(node string) error {
	if node == "A" {
		return r.hostAction("Start")
	}
	return r.ssh("sudo rm -f /run/systemd/system/slg-api.service.d/d6fault.conf /run/systemd/system/slg-worker.service.d/d6fault.conf; sudo systemctl daemon-reload; sudo systemctl reset-failed slg-api slg-worker; sudo systemctl start slg-worker; sudo systemctl start slg-api")
}
func (r *runner) survivorRoute(want string) error {
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		resp, e := r.control.Get("http://" + r.c.ControlListen + "/status")
		if e == nil {
			var s struct {
				Applied   string
				Confirmed bool
			}
			e = json.NewDecoder(resp.Body).Decode(&s)
			resp.Body.Close()
			if e == nil && s.Confirmed && s.Applied == want {
				return nil
			}
		}
		_, _, _, _ = r.request(context.Background(), 0, "transition", "read", "", false, time.Time{})
		time.Sleep(200 * time.Millisecond)
	}
	return errors.New("survivor route not confirmed")
}
func (r *runner) faultAwait(which []int) error {
	deadline := time.Now().Add(4 * time.Minute)
	ticks := 0
	for time.Now().Before(deadline) {
		pending := 0
		for _, i := range which {
			c := r.m.Commands[i]
			var status int
			var processed sql.NullTime
			if e := r.db.QueryRow("SELECT status,processed_at FROM world_event WHERE world_id=? AND city_id=? AND subject_id=?", r.m.World, c.City, c.Order.ID).Scan(&status, &processed); e != nil {
				return e
			}
			if status != 1 {
				pending++
			} else if !processed.Valid || processed.Time.Before(c.Order.FinishAt) {
				return errors.New("early completion")
			}
		}
		if pending == 0 {
			return nil
		}
		_, code, _, e := r.request(context.Background(), 0, "steady", "read", "", false, time.Time{})
		if e != nil || code != 200 {
			return fmt.Errorf("survivor read failed %d", code)
		}
		if ticks%20 == 0 {
			if e := r.faultReplay(which[0]); e != nil {
				return e
			}
		}
		if ticks%10 == 0 {
			if e := r.persist(); e != nil {
				return e
			}
		}
		ticks++
		time.Sleep(500 * time.Millisecond)
	}
	return errors.New("fault orders did not finish naturally")
}
func (r *runner) faultLogs(survivor, failed string) error {
	b, e := os.ReadFile(filepath.Join(r.c.Prefix, "logs/access.jsonl"))
	if e != nil {
		return e
	}
	rows := map[string]struct {
		Upstream string
		Status   int
	}{}
	for _, line := range bytes.Split(b, []byte("\n")) {
		var row struct {
			Attempt, Upstream string
			Status            int
		}
		if json.Unmarshal(line, &row) == nil && strings.HasPrefix(row.Attempt, r.m.Run+"-") {
			rows[row.Attempt] = struct {
				Upstream string
				Status   int
			}{row.Upstream, row.Status}
		}
	}
	failedAddr, survivorAddr := "", ""
	for _, n := range r.c.Nodes {
		if n.Name == failed {
			failedAddr = n.Address
		} else if n.Name == survivor {
			survivorAddr = n.Address
		}
	}
	counts := map[string]int{}
	for _, a := range r.r.Attempts {
		row, ok := rows[a.ID]
		if !ok {
			return errors.New("fault attempt missing from log")
		}
		if a.Phase == "transition" {
			counts["transition_attempts"]++
			if a.Status != 200 {
				counts["transition_errors"]++
			}
			continue
		}
		if a.Status != 200 || row.Status != 200 {
			return errors.New("unexpected steady fault error")
		}
		expected := survivorAddr
		if a.Phase == "old" {
			expected = failedAddr
		}
		if row.Upstream != expected {
			return errors.New("post-removal misroute")
		}
		counts[a.Phase]++
	}
	r.r.Metrics["requests"] = counts
	return nil
}
func executeFault(config, phase string) (ret error) {
	if phase != "F1A" && phase != "F1B" && phase != "F2A" && phase != "F2B" && phase != "F3" {
		return errors.New("unknown fault phase")
	}
	r, e := open(config)
	if e != nil {
		return e
	}
	defer r.db.Close()
	defer r.client.CloseIdleConnections()
	defer r.control.CloseIdleConnections()
	if e = r.waitRoute("AB"); e != nil {
		return e
	}
	r.m = manifest{Mode: "d6-fault", Run: fmt.Sprintf("d6f%d", time.Now().UnixNano()), World: r.f.World, Legacy: r.f.Legacy}
	r.r.Run = r.m.Run
	r.out = filepath.Join(r.c.Prefix, "fault-"+r.m.Run)
	if e = os.Mkdir(r.out, 0700); e != nil {
		return e
	}
	node := "A"
	if strings.HasSuffix(phase, "B") || phase == "F3" {
		node = "B"
	}
	survivor := "A"
	if node == "A" {
		survivor = "B"
	}
	defer func() {
		if phase == "F3" {
			_ = r.hostAction("VMStart")
		}
		_ = r.restore(node)
		_ = r.controlChange("A", false)
		_ = r.controlChange("B", false)
		r.r.Finished = time.Now().UTC()
		if ret != nil {
			r.r.State = "failed"
			r.r.Error = ret.Error()
		} else {
			r.r.State = "passed"
		}
		_ = r.persist()
		fmt.Println("Fault report", r.out)
	}()
	if e = r.reserveFault(2); e != nil {
		return e
	}
	if e = r.isolate(node); e != nil {
		return e
	}
	if e = r.faultOrder(0, "old"); e != nil {
		return e
	}
	if e = r.controlChange("A", false); e != nil {
		return e
	}
	if e = r.controlChange("B", false); e != nil {
		return e
	}
	if e = r.waitRoute("AB"); e != nil {
		return e
	}
	start := time.Now()
	if strings.HasPrefix(phase, "F1") {
		if e = r.controlChange(node, true); e != nil {
			return e
		}
		if e = r.waitRoute(survivor); e != nil {
			return e
		}
		if node == "A" {
			e = r.hostAction("Drain")
		} else {
			e = r.ssh("sudo systemctl stop slg-api slg-worker")
		}
	} else if phase == "F3" {
		e = r.hostAction("VMStop")
	} else if node == "A" {
		e = r.hostAction("Kill")
	} else {
		e = r.ssh("sudo mkdir -p /run/systemd/system/slg-api.service.d /run/systemd/system/slg-worker.service.d; printf '[Service]\\nRestart=no\\n' | sudo tee /run/systemd/system/slg-api.service.d/d6fault.conf >/dev/null; sudo cp /run/systemd/system/slg-api.service.d/d6fault.conf /run/systemd/system/slg-worker.service.d/d6fault.conf; sudo systemctl daemon-reload; sudo systemctl kill --signal=SIGKILL --kill-who=main slg-api slg-worker")
	}
	if e != nil {
		return e
	}
	if e = r.survivorRoute(survivor); e != nil {
		return e
	}
	r.r.Metrics["remove_observed_ms"] = time.Since(start).Milliseconds()
	if e = r.faultReplay(0); e != nil {
		return e
	}
	if e = r.faultOrder(1, "new"); e != nil {
		return e
	}
	if e = r.faultAwait([]int{0, 1}); e != nil {
		return e
	}
	if e = r.audit(); e != nil {
		return e
	}
	if e = r.faultLogs(survivor, node); e != nil {
		return e
	}
	restoreStart := time.Now()
	if phase == "F3" {
		if e = r.hostAction("VMStart"); e != nil {
			return e
		}
		time.Sleep(12 * time.Second)
	}
	if e = r.restore(node); e != nil {
		return e
	}
	if e = r.controlChange(node, false); e != nil {
		return e
	}
	if e = r.waitRoute("AB"); e != nil {
		return e
	}
	r.r.Metrics["restore_observed_ms"] = time.Since(restoreStart).Milliseconds()
	return r.stage(phase)
}
