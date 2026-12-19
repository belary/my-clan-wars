package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"time"
)

type controlState struct {
	Point        string
	Entered      bool
	Counts       map[string]int64
	Trace        []deliveryTrace
	Held         int
	ScanDisabled bool        `json:"scan_disabled"`
	DBStats      sql.DBStats `json:"db_stats"`
}
type deliveryTrace struct {
	Stage      string
	ID         string `json:"message_id"`
	Event      int64
	Redelivery uint32
}

func (r *runner) testControl(port int, path string, input any, output any) error {
	key, e := os.ReadFile(filepath.Join(filepath.Dir(r.c.Prefix), "fault.key"))
	if e != nil {
		return e
	}
	method := "GET"
	var b []byte
	if input != nil {
		method = "POST"
		b, e = json.Marshal(input)
		if e != nil {
			return e
		}
	}
	req, e := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), bytes.NewReader(b))
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(key)))
	client := &http.Client{Timeout: 15 * time.Second}
	resp, e := client.Do(req)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("test control %d %s returned %d", port, path, resp.StatusCode)
	}
	if output != nil {
		return json.NewDecoder(resp.Body).Decode(output)
	}
	_, e = io.Copy(io.Discard, resp.Body)
	return e
}
func (r *runner) state(port int) (controlState, error) {
	var s controlState
	e := r.testControl(port, "/state", nil, &s)
	return s, e
}
func (r *runner) waitControl(port int, max time.Duration, predicate func(controlState) bool) (controlState, error) {
	until := time.Now().Add(max)
	for time.Now().Before(until) {
		s, e := r.state(port)
		if e == nil && predicate(s) {
			return s, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return controlState{}, fmt.Errorf("control predicate timed out on %d", port)
}
func (r *runner) gate(point string) error {
	return r.testControl(19702, "/arm", map[string]any{"Point": point}, nil)
}
func (r *runner) workerA(action string) error {
	log, e := os.OpenFile(filepath.Join(r.out, "host-actions.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer log.Close()
	cmd := exec.Command("powershell.exe", "-NoProfile", "-File", "scripts/d6-fault-host.ps1", "-Action", action, "-TargetRole", "worker", "-Faults")
	cmd.Stdout = log
	cmd.Stderr = log
	return cmd.Run()
}
func (r *runner) workerB(start bool) error {
	if !start {
		return r.ssh("sudo systemctl stop slg-worker")
	}
	if e := r.ssh("sudo systemctl start slg-worker"); e != nil {
		return e
	}
	if _, e := r.waitControl(19712, 10*time.Second, func(controlState) bool { return true }); e != nil {
		return e
	}
	return r.testControl(19712, "/scan", map[string]bool{"Disabled": true}, nil)
}
func (r *runner) startA() error {
	if e := r.workerA("Start"); e != nil {
		return e
	}
	if _, e := r.waitControl(19702, 10*time.Second, func(controlState) bool { return true }); e != nil {
		return e
	}
	return r.testControl(19702, "/scan", map[string]bool{"Disabled": true}, nil)
}

type receipt struct {
	Attempts  int
	Published sql.NullTime
	After     sql.NullTime
}

func (r *runner) receipt(i int) (receipt, error) {
	var v receipt
	c := r.m.Commands[i]
	e := r.db.QueryRow("SELECT publish_attempts,published_at,publish_after FROM world_event WHERE world_id=? AND city_id=? AND subject_id=?", r.m.World, c.City, c.Order.ID).Scan(&v.Attempts, &v.Published, &v.After)
	return v, e
}
func (r *runner) awaitReceipt(i int, minimum int) (receipt, error) {
	until := time.Now().Add(45 * time.Second)
	for time.Now().Before(until) {
		v, e := r.receipt(i)
		if e != nil {
			return v, e
		}
		if v.Attempts >= minimum && v.Published.Valid && !v.After.Valid {
			return v, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return receipt{}, errors.New("real publish lease was not reclaimed")
}
func (r *runner) publishFault() error {
	if e := r.workerB(false); e != nil {
		return e
	}
	if e := r.gate("publish_claim"); e != nil {
		return e
	}
	if e := r.faultOrder(0, "claimed_before_crash"); e != nil {
		return e
	}
	if _, e := r.waitControl(19702, 8*time.Second, func(s controlState) bool { return s.Entered }); e != nil {
		return e
	}
	claimed, e := r.receipt(0)
	if e != nil {
		return e
	}
	if claimed.Attempts != 1 || claimed.Published.Valid || !claimed.After.Valid {
		return errors.New("claim window not reached")
	}
	start := time.Now()
	if e = r.workerA("Kill"); e != nil {
		return e
	}
	if e = r.workerB(true); e != nil {
		return e
	}
	reclaimed, e := r.awaitReceipt(0, 2)
	if e != nil {
		return e
	}
	r.r.Metrics["lease_reclaim_ms"] = time.Since(start).Milliseconds()
	r.r.Metrics["crash_claim"] = claimed
	r.r.Metrics["crash_reclaimed"] = reclaimed
	if e = r.workerB(false); e != nil {
		return e
	}
	if e = r.startA(); e != nil {
		return e
	}
	if e = r.gate("publish_confirmed"); e != nil {
		return e
	}
	if e = r.faultOrder(1, "sent_before_receipt"); e != nil {
		return e
	}
	if _, e = r.waitControl(19702, 8*time.Second, func(s controlState) bool { return s.Entered }); e != nil {
		return e
	}
	sent, e := r.receipt(1)
	if e != nil {
		return e
	}
	if sent.Attempts != 1 || sent.Published.Valid || !sent.After.Valid {
		return errors.New("sent/receipt window not reached")
	}
	if e = r.workerB(true); e != nil {
		return e
	}
	newer, e := r.awaitReceipt(1, 2)
	if e != nil {
		return e
	}
	if e = r.testControl(19702, "/release", map[string]bool{}, nil); e != nil {
		return e
	}
	old, e := r.waitControl(19702, 5*time.Second, func(s controlState) bool {
		return s.Counts["publish_receipt_failed"]+s.Counts["publish_stale_receipt"] > 0
	})
	if e != nil {
		return e
	}
	after, e := r.receipt(1)
	if e != nil {
		return e
	}
	if after.Attempts != newer.Attempts || !after.Published.Time.Equal(newer.Published.Time) || after.After.Valid {
		return errors.New("late sender overwrote newer receipt")
	}
	r.r.Metrics["late_receipt"] = map[string]any{"before": sent, "newer": newer, "after": after, "sender": old, "note": "expired SQL context rejects delayed receipt; no lifetime extension"}
	if e = r.faultAwait([]int{0, 1}); e != nil {
		return e
	}
	return r.audit()
}
func (r *runner) ackFault() error {
	if e := r.workerB(false); e != nil {
		return e
	}
	if e := r.gate("completion_consumer"); e != nil {
		return e
	}
	if e := r.faultOrder(0, "before_ack"); e != nil {
		return e
	}
	before, e := r.waitControl(19702, 180*time.Second, func(s controlState) bool { return s.Entered })
	if e != nil {
		return e
	}
	if e = r.audit(); e != nil {
		return e
	}
	event := int64(0)
	if e = r.db.QueryRow("SELECT id FROM world_event WHERE world_id=? AND city_id=? AND subject_id=?", r.m.World, r.m.Commands[0].City, r.m.Commands[0].Order.ID).Scan(&event); e != nil {
		return e
	}
	id := ""
	for _, t := range before.Trace {
		if t.Event == event && t.Stage == "received" {
			id = t.ID
		}
	}
	if id == "" {
		return errors.New("no original broker message ID")
	}
	if e = r.workerA("Kill"); e != nil {
		return e
	}
	if e = r.workerB(true); e != nil {
		return e
	}
	start := time.Now()
	after, e := r.waitControl(19712, 60*time.Second, func(s controlState) bool {
		for _, t := range s.Trace {
			if t.Event == event && t.ID == id && t.Stage == "acked" {
				return true
			}
		}
		return false
	})
	if e != nil {
		return e
	}
	receipt, e := r.receipt(0)
	if e != nil {
		return e
	}
	if receipt.Attempts != 1 {
		return errors.New("ACK replay confounded by republish")
	}
	r.r.Metrics["broker_replay"] = map[string]any{"message_id": id, "event": event, "before": before, "after": after, "redispatch_ms": time.Since(start).Milliseconds(), "receipt": receipt}
	return r.audit()
}
func (r *runner) stock(city int64) (modelsState any, e error) {
	var value string
	e = r.db.QueryRow("SELECT CAST(JSON_ARRAY(wood,clay,iron,crop,settled_at,wood_carry,clay_carry,iron_carry,crop_carry) AS CHAR) FROM city_mist_stock WHERE city_id=?", city).Scan(&value)
	return value, e
}
func (r *runner) faultCounts() ([3]int64, error) {
	tx, e := r.db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return [3]int64{}, e
	}
	defer tx.Rollback()
	return counts(context.Background(), tx, r.m.World)
}
func (r *runner) directReject(which int, key string) error {
	c := r.m.Commands[which]
	a := r.f.Players[r.actorIndex(c.City)]
	req, e := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:18081/api/v1/worlds/%d/cities/%d/buildings", r.m.World, c.City), strings.NewReader(body(key, 1)))
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+a.Token)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 3 * time.Second}
	resp, e := client.Do(req)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != 503 {
		return fmt.Errorf("unsafe direct write status %d", resp.StatusCode)
	}
	return nil
}
func (r *runner) clockFault() error {
	city := r.m.Commands[0].City
	modes := []struct {
		Name     string
		Offset   int64
		Rollback bool
	}{{"fast", 300000, false}, {"slow", -300000, false}, {"rollback", 0, true}}
	observations := map[string]any{}
	for _, m := range modes {
		before, e := r.stock(city)
		if e != nil {
			return e
		}
		countBefore, e := r.faultCounts()
		if e != nil {
			return e
		}
		if e = r.testControl(19701, "/clock", map[string]any{"OffsetMS": m.Offset, "Rollback": m.Rollback}, nil); e != nil {
			return e
		}
		start := time.Now()
		if e = r.survivorRoute("B"); e != nil {
			return e
		}
		key := r.m.Run + "-" + m.Name
		if m.Name == "fast" {
			key = r.m.Run + "-clock_recovered"
		}
		if e = r.directReject(0, key); e != nil {
			return e
		}
		after, e := r.stock(city)
		if e != nil {
			return e
		}
		countAfter, e := r.faultCounts()
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(before, after) || countBefore != countAfter {
			return errors.New("rejected clock write changed balance, watermark or commands")
		}
		observations[m.Name] = map[string]any{"remove_ms": time.Since(start).Milliseconds(), "stock_unchanged": true, "counts": countAfter}
		if e = r.testControl(19701, "/clock", map[string]any{"OffsetMS": 0, "Rollback": false}, nil); e != nil {
			return e
		}
		if e = r.waitRoute("AB"); e != nil {
			return e
		}
		if m.Name == "fast" {
			if e = r.faultOrder(0, "clock_recovered"); e != nil {
				return e
			}
		}
	}
	r.r.Metrics["clock"] = observations
	// Probe the actual settlement service on the faulty Worker as well as API intake.
	var event int64
	if e := r.db.QueryRow("SELECT id FROM world_event WHERE world_id=? AND city_id=? AND subject_id=?", r.m.World, city, r.m.Commands[0].Order.ID).Scan(&event); e != nil {
		return e
	}
	workerObservations := map[string]any{}
	for _, m := range modes {
		if e := r.testControl(19702, "/clock", map[string]any{"OffsetMS": m.Offset, "Rollback": m.Rollback}, nil); e != nil {
			return e
		}
		var probe struct {
			Unavailable      bool
			ClockUnavailable bool `json:"clock_unavailable"`
		}
		if e := r.testControl(19702, "/wake-probe", map[string]string{"world_id": fmt.Sprint(r.m.World), "city_id": fmt.Sprint(city), "event_id": fmt.Sprint(event)}, &probe); e != nil {
			return e
		}
		if !probe.ClockUnavailable {
			return errors.New("clock-faulty worker did not reject settlement")
		}
		workerObservations[m.Name] = probe
		if e := r.testControl(19702, "/clock", map[string]any{"OffsetMS": 0, "Rollback": false}, nil); e != nil {
			return e
		}
	}
	r.r.Metrics["worker_clock"] = workerObservations
	before, e := r.stock(city)
	if e != nil {
		return e
	}
	if e = r.testControl(19701, "/pool-hold", map[string]bool{}, nil); e != nil {
		return e
	}
	held, e := r.state(19701)
	if e != nil {
		return e
	}
	if held.Held != 6 {
		return fmt.Errorf("expected six held API connections got %d", held.Held)
	}
	if e = r.survivorRoute("B"); e != nil {
		return e
	}
	if e = r.directReject(0, r.m.Run+"-pool_rejected"); e != nil {
		return e
	}
	var probe struct {
		Deadline bool
		Elapsed  int64 `json:"elapsed_ms"`
	}
	if e = r.testControl(19701, "/pool-probe", map[string]int64{"World": r.m.World, "Player": r.m.Commands[0].Player, "City": city}, &probe); e != nil {
		return e
	}
	if !probe.Deadline || probe.Elapsed < 4500 || probe.Elapsed > 7000 {
		return fmt.Errorf("pool deadline failed %+v", probe)
	}
	waited, e := r.state(19701)
	if e != nil {
		return e
	}
	if waited.DBStats.WaitCount <= held.DBStats.WaitCount {
		return errors.New("no pool wait observed")
	}
	after, e := r.stock(city)
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(before, after) {
		return errors.New("pool rejection changed stock")
	}
	if e = r.faultReplay(0); e != nil {
		return e
	}
	if e = r.faultOrder(1, "survivor_during_pool_wait"); e != nil {
		return e
	}
	if e = r.testControl(19701, "/pool-release", map[string]bool{}, nil); e != nil {
		return e
	}
	if e = r.waitRoute("AB"); e != nil {
		return e
	}
	r.r.Metrics["pool"] = map[string]any{"before": held, "after": waited, "probe": probe, "stock_unchanged": true}
	workerBefore, e := r.state(19702)
	if e != nil {
		return e
	}
	if e = r.testControl(19702, "/clock", map[string]any{"OffsetMS": 300000, "Rollback": false}, nil); e != nil {
		return e
	}
	if e = r.faultAwait([]int{0, 1}); e != nil {
		return e
	}
	workerAfter, e := r.state(19702)
	if e != nil {
		return e
	}
	if workerBefore.Counts["completion_consumer"] != workerAfter.Counts["completion_consumer"] {
		return errors.New("clock-faulty worker completed an event")
	}
	r.r.Metrics["worker_survivor"] = map[string]any{"before": workerBefore, "after": workerAfter, "faulty_completions": 0}
	if e = r.testControl(19702, "/clock", map[string]any{"OffsetMS": 0, "Rollback": false}, nil); e != nil {
		return e
	}
	return r.audit()
}
func executeInstrumented(config, phase string) (ret error) {
	r, e := open(config)
	if e != nil {
		return e
	}
	defer r.db.Close()
	defer r.client.CloseIdleConnections()
	defer r.control.CloseIdleConnections()
	r.m = manifest{Mode: "d6-fault", Run: fmt.Sprintf("d6x%d", time.Now().UnixNano()), World: r.f.World, Legacy: r.f.Legacy}
	r.r.Run = r.m.Run
	r.out = filepath.Join(r.c.Prefix, "fault-"+r.m.Run)
	if e = os.Mkdir(r.out, 0700); e != nil {
		return e
	}
	defer func() {
		_ = r.testControl(19702, "/clock", map[string]any{"OffsetMS": 0, "Rollback": false}, nil)
		_ = r.testControl(19701, "/clock", map[string]any{"OffsetMS": 0, "Rollback": false}, nil)
		_ = r.testControl(19701, "/pool-release", map[string]bool{}, nil)
		_ = r.testControl(19702, "/release", map[string]bool{}, nil)
		_ = r.startA()
		_ = r.workerB(true)
		_ = r.controlChange("A", false)
		_ = r.controlChange("B", false)
		r.r.Finished = time.Now().UTC()
		r.r.State = "passed"
		if ret != nil {
			r.r.State = "failed"
			r.r.Error = ret.Error()
		}
		_ = r.persist()
		fmt.Println("Instrumented report", r.out)
	}()
	if e = r.waitRoute("AB"); e != nil {
		return e
	}
	for _, port := range []int{19702, 19712} {
		if e = r.testControl(port, "/scan", map[string]bool{"Disabled": !(phase == "F5" && port == 19712)}, nil); e != nil {
			return e
		}
	}
	n := 2
	if phase == "F4A" {
		n = 1
	}
	if e = r.reserveFault(n); e != nil {
		return e
	}
	switch phase {
	case "F4P":
		e = r.publishFault()
	case "F4A":
		e = r.ackFault()
	case "F5":
		e = r.clockFault()
	default:
		return errors.New("unknown instrumented fault")
	}
	if e != nil {
		return e
	}
	return r.stage(phase)
}
