package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"time"
)

// Bring the destination back into AB before excluding the previous upstream.
// Disabling the old upstream first creates a transient empty route.
func (r *runner) rollingRoute(node string) error {
	if e := r.controlChange(node, false); e != nil {
		return e
	}
	if e := r.waitRoute("AB"); e != nil {
		return e
	}
	other := "A"
	if node == "A" {
		other = "B"
	}
	if e := r.controlChange(other, true); e != nil {
		return e
	}
	return r.waitRoute(node)
}

func checkRollingRoutes(config string) (ret error) {
	r, e := open(config)
	if e != nil {
		return e
	}
	defer r.db.Close()
	defer r.client.CloseIdleConnections()
	defer r.control.CloseIdleConnections()
	r.m.Run = fmt.Sprintf("routecheck%d", time.Now().UnixNano())
	done := make(chan struct{})
	stop := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
				_, _, _, _ = r.request(context.Background(), 0, "routecheck", "read", "", false, time.Time{})
			}
		}
	}()
	defer func() {
		_ = r.controlChange("A", false)
		_ = r.controlChange("B", false)
		_ = r.waitRoute("AB")
		close(stop)
		<-done
		for _, a := range r.r.Attempts {
			if a.Status != 200 || a.Error != "" {
				ret = errors.New("read-only routing transition check failed")
			}
		}
		_ = save(filepath.Join(r.c.Prefix, r.m.Run+".json"), r.r.Attempts)
		fmt.Printf("Routing transition check: %d reads, error=%v\n", len(r.r.Attempts), ret)
	}()
	for _, node := range []string{"A", "B", "A", "B"} {
		if e = r.rollingRoute(node); e != nil {
			return e
		}
		time.Sleep(500 * time.Millisecond)
	}
	return nil
}

// Every command keeps its original request ID and due time. No fixture initialization.
func executeRolling(config, packages string) (ret error) {
	r, e := open(config)
	if e != nil {
		return e
	}
	defer r.db.Close()
	defer r.client.CloseIdleConnections()
	defer r.control.CloseIdleConnections()
	r.m = manifest{Mode: "d6-fault", Run: fmt.Sprintf("d6r%d", time.Now().UnixNano()), World: r.f.World, Legacy: r.f.Legacy}
	r.out = filepath.Join(r.c.Prefix, "fault-"+r.m.Run)
	if e = os.Mkdir(r.out, 0700); e != nil {
		return e
	}
	r.r.Run = r.m.Run
	defer func() {
		r.r.Finished = time.Now().UTC()
		r.r.State = "passed"
		if ret != nil {
			r.r.State = "failed"
			r.r.Error = ret.Error()
		}
		_ = r.persist()
		fmt.Println("Rolling report", r.out)
	}()
	if e = r.reserveFault(3); e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var failures, samples, peak atomic.Int64
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			_, code, _, err := r.request(context.Background(), 0, "rolling-probe", "read", "", false, time.Time{})
			samples.Add(1)
			if err != nil || code != 200 {
				failures.Add(1)
			}
			var name string
			var connections int64
			if err = r.db.QueryRowContext(context.Background(), "SHOW GLOBAL STATUS LIKE 'Threads_connected'").Scan(&name, &connections); err != nil {
				failures.Add(1)
			} else if connections > peak.Load() {
				peak.Store(connections)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(250 * time.Millisecond):
			}
		}
	}()
	defer func() {
		cancel()
		<-done
		r.r.Metrics["read_samples"] = samples.Load()
		r.r.Metrics["unexpected_failures"] = failures.Load()
		r.r.Metrics["sampled_connections_peak"] = peak.Load()
		if ret == nil && failures.Load() != 0 {
			ret = errors.New("continuous rolling probes failed")
		}
	}()
	step := func(node, role, version string, reject bool) error {
		args := []string{"-NoProfile", "-File", "scripts/d6-roll.ps1", "-Packages", packages, "-Node", node, "-Role", role, "-Generation", version}
		if reject {
			args = append(args, "-RejectCandidate")
		}
		cmd := exec.Command("pwsh", args...)
		log, err := os.OpenFile(filepath.Join(r.out, "operations.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		cmd.Stdout, cmd.Stderr = log, log
		err = cmd.Run()
		log.Close()
		if err != nil {
			return fmt.Errorf("rolling %s %s %s failed; inspect operations.log", node, role, version)
		}
		if failures.Load() != 0 {
			return errors.New("probe or connection sampling failed; stop further replacements")
		}
		return r.stage(fmt.Sprintf("%s-%s-%s-reject-%t", node, role, version, reject))
	}
	awaitNatural := func(index int) error {
		c := r.m.Commands[index]
		deadline := c.Order.FinishAt.Add(2 * time.Minute)
		for time.Now().Before(deadline) {
			var status int
			var processed sql.NullTime
			if err := r.db.QueryRow("SELECT status,processed_at FROM world_event WHERE world_id=? AND city_id=? AND subject_id=?", r.m.World, c.City, c.Order.ID).Scan(&status, &processed); err != nil {
				return err
			}
			if status == 1 {
				if !processed.Valid || processed.Time.Before(c.Order.FinishAt) {
					return errors.New("early completion during rolling")
				}
				return r.stage(fmt.Sprintf("natural-completion-%d", index))
			}
			if failures.Load() != 0 {
				return errors.New("probe failed while awaiting natural completion")
			}
			time.Sleep(500 * time.Millisecond)
		}
		return errors.New("natural completion timeout")
	}
	if e = r.faultOrder(0, "v1-before-roll"); e != nil {
		return e
	}
	if e = step("B", "worker", "v2", false); e != nil {
		return e
	}
	if e = r.faultOrder(1, "mixed-worker"); e != nil {
		return e
	}
	if e = step("B", "api", "v2", false); e != nil {
		return e
	}
	for _, node := range []string{"A", "B"} {
		if e = r.rollingRoute(node); e != nil {
			return e
		}
		if e = r.faultReplay(0); e != nil {
			return e
		}
	}
	if e = r.controlChange("A", false); e != nil {
		return e
	}
	if e = r.waitRoute("AB"); e != nil {
		return e
	}
	if e = r.stage("cross-version-original-replay"); e != nil {
		return e
	}
	// City 1 receives no writes or replays after creation; only Workers can finish it.
	if e = awaitNatural(1); e != nil {
		return e
	}
	if e = step("A", "worker", "v2", false); e != nil {
		return e
	}
	if e = step("A", "api", "v2", false); e != nil {
		return e
	}
	if e = r.faultOrder(2, "v2-before-rollback"); e != nil {
		return e
	}
	if e = step("B", "api", "v2", true); e != nil {
		return e
	}
	for _, node := range []string{"B", "A"} {
		roles := []string{"worker", "api"}
		if node == "B" {
			roles = []string{"api", "worker"} // Restore API immediately after rejecting its candidate.
		}
		for _, role := range roles {
			if e = step(node, role, "v1", false); e != nil {
				return e
			}
		}
	}
	if e = r.faultReplay(0); e != nil {
		return e
	}
	if e = awaitNatural(2); e != nil {
		return e
	}
	if e = r.audit(); e != nil {
		return e
	}
	return r.stage("rolling-and-full-rollback-audit")
}
