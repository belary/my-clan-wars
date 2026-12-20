package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"my-clan-wars/models"
)

type e1Attempt struct {
	Trial                                      int
	Phase, Kind, Request                       string
	World, Player, City                        int64
	Planned, Started, Finished                 time.Time
	DispatchLagMS, LatencyMS, OfferedLatencyMS float64
	Status                                     int
	Error                                      string
	ErrorDetail                                string `json:",omitempty"`
	ResponseErrorCode                          string `json:",omitempty"`
	Bytes                                      int
	Order                                      *models.Order `json:",omitempty"`
}
type e1Series struct {
	Planned, Started, Successful, Unexpected, Timeouts, DriverOmitted int
	AchievedRPS, SuccessRPS, ErrorRate                                float64
	P50MS, P95MS, P99MS, MaxMS, OfferedP95MS, LagP95MS, LagMaxMS      float64
	Statuses                                                          map[int]int
}

func e1Quantile(values []float64, p int) float64 {
	if len(values) == 0 {
		return 0
	}
	sort.Float64s(values)
	i := (len(values)*p+99)/100 - 1
	if i < 0 {
		i = 0
	}
	return values[i]
}
func e1Summarize(attempts []e1Attempt, seconds int) e1Series {
	out := e1Series{Statuses: map[int]int{}}
	var lat, off, lag []float64
	for _, a := range attempts {
		out.Planned++
		out.Statuses[a.Status]++
		if a.Error == "driver_capacity" {
			out.DriverOmitted++
			out.Unexpected++
			continue
		}
		out.Started++
		lat = append(lat, a.LatencyMS)
		off = append(off, a.OfferedLatencyMS)
		lag = append(lag, a.DispatchLagMS)
		if a.Status == 200 && a.Error == "" {
			out.Successful++
		} else {
			out.Unexpected++
		}
		if a.Error == "timeout" {
			out.Timeouts++
		}
	}
	out.AchievedRPS = float64(out.Started) / float64(seconds)
	out.SuccessRPS = float64(out.Successful) / float64(seconds)
	if out.Planned > 0 {
		out.ErrorRate = float64(out.Unexpected) / float64(out.Planned)
	}
	out.P50MS = e1Quantile(lat, 50)
	out.P95MS = e1Quantile(lat, 95)
	out.P99MS = e1Quantile(lat, 99)
	out.MaxMS = e1Quantile(lat, 100)
	out.OfferedP95MS = e1Quantile(off, 95)
	out.LagP95MS = e1Quantile(lag, 95)
	out.LagMaxMS = e1Quantile(lag, 100)
	return out
}

func runE1(config, dataset string) (ret error) {
	r, e := open(config)
	if e != nil {
		return e
	}
	defer r.db.Close()
	defer r.client.CloseIdleConnections()
	dataset, e = closureOwned(filepath.Dir(r.c.Prefix), dataset)
	if e != nil {
		return e
	}
	var d e1Dataset
	if e = closureRead(dataset, &d); e != nil {
		return e
	}
	if d.State != "prepared_retained" || len(d.Actors) != 3 || filepath.Dir(dataset) != d.Directory {
		return fmt.Errorf("E1 requires owned prepared fixture")
	}
	if e = validateE1Dataset(r, d); e != nil {
		return e
	}
	receipt := filepath.Join(d.Directory, "run-started.json")
	file, e := os.OpenFile(receipt, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return fmt.Errorf("E1 already attempted; preserve results, do not replay")
	}
	_ = json.NewEncoder(file).Encode(map[string]any{"utc": time.Now().UTC(), "run": d.Run})
	file.Close()
	result := map[string]any{"run": d.Run, "state": "running", "read_rate": d.ReadRate, "write_rate": d.WriteRate, "warmup_seconds": 120, "steady_seconds": 600, "repetitions": 3, "driver_max_inflight": 64, "timeout_seconds": 5, "cleanup": false, "started": time.Now().UTC()}
	defer func() {
		if ret != nil {
			result["state"] = "failed"
			result["error"] = ret.Error()
		}
		result["finished"] = time.Now().UTC()
		_ = save(filepath.Join(d.Directory, "result.json"), result)
		_ = save(filepath.Join(d.Directory, "run-finished.json"), map[string]any{"utc": time.Now().UTC(), "error": ret != nil})
	}()
	raw, e := os.OpenFile(filepath.Join(d.Directory, "attempts.jsonl"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer raw.Close()
	encoder := json.NewEncoder(raw)
	samples, e := os.Create(filepath.Join(d.Directory, "mysql-samples.jsonl"))
	if e != nil {
		return e
	}
	defer samples.Close()
	sampleCtx, stopSamples := context.WithCancel(context.Background())
	var sampleWG sync.WaitGroup
	sampleWG.Add(1)
	go func() { defer sampleWG.Done(); e1SampleMySQL(sampleCtx, r, d, samples) }()
	defer func() { stopSamples(); sampleWG.Wait() }()
	// No transparent retries and no mutation of the ordinary application client.
	base := r.client.Transport.(*http.Transport).Clone()
	base.MaxIdleConns = 128
	base.MaxIdleConnsPerHost = 64
	client := &http.Client{Transport: base, Timeout: 5 * time.Second, CheckRedirect: r.client.CheckRedirect}
	defer client.CloseIdleConnections()
	var all []e1Attempt
	var mu sync.Mutex
	slots := make(chan struct{}, 64)
	summaries := []map[string]any{}
	record := func(a e1Attempt) { mu.Lock(); all = append(all, a); _ = encoder.Encode(a); mu.Unlock() }
	for trial := 0; trial < 3; trial++ {
		actors := d.Actors[trial]
		if len(actors) != d.WriteRate*720 {
			return fmt.Errorf("fixture size mismatch")
		}
		writeIndex := 0
		for _, phase := range []struct {
			name    string
			seconds int
		}{{"warmup", 120}, {"steady", 600}} {
			start := time.Now()
			var streams sync.WaitGroup
			var requests sync.WaitGroup
			for _, stream := range []struct {
				kind string
				rate int
			}{{"read", d.ReadRate}, {"build", d.WriteRate}} {
				streams.Add(1)
				go func(kind string, rate int) {
					defer streams.Done()
					for i := 0; i < phase.seconds*rate; i++ {
						planned := start.Add(time.Duration(i) * time.Second / time.Duration(rate))
						time.Sleep(time.Until(planned))
						index := i % len(actors)
						if kind == "build" {
							index = writeIndex
							writeIndex++
						}
						a := actors[index]
						attempt := e1Attempt{Trial: trial + 1, Phase: phase.name, Kind: kind, Request: fmt.Sprintf("%s-r%d-%s-%s-%d", d.Run, trial+1, phase.name, kind, i), World: a.World, Player: a.Actor.Player, City: a.Actor.City, Planned: planned.UTC()}
						select {
						case slots <- struct{}{}:
							requests.Add(1)
							go func(a e1Actor, attempt e1Attempt) {
								defer requests.Done()
								defer func() { <-slots }()
								began := time.Now()
								attempt.Started = began.UTC()
								attempt.DispatchLagMS = float64(began.Sub(planned)) / float64(time.Millisecond)
								method, path, bodyText := "GET", fmt.Sprintf("/api/v1/worlds/%d/cities/%d", a.World, a.Actor.City), ""
								if kind == "build" {
									method = "POST"
									path += "/buildings"
									bodyText = body(attempt.Request, 1)
								}
								req, err := http.NewRequest(method, "https://localhost:"+strings.Split(r.c.Listen, ":")[1]+path, strings.NewReader(bodyText))
								if err != nil {
									attempt.Error = "request"
								} else {
									req.Header.Set("Authorization", "Bearer "+a.Actor.Token)
									req.Header.Set("X-D6-Attempt", attempt.Request)
									if kind == "build" {
										req.Header.Set("Content-Type", "application/json")
									}
									response, err := client.Do(req)
									if err != nil {
										attempt.Error = "transport"
										attempt.ErrorDetail = err.Error()
										if os.IsTimeout(err) {
											attempt.Error = "timeout"
										}
									} else {
										attempt.Status = response.StatusCode
										data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
										response.Body.Close()
										attempt.Bytes = len(data)
										if err != nil {
											attempt.Error = "body_read"
										} else if response.StatusCode != 200 {
											attempt.Error = "http"
											var reason struct {
												ErrorCode string `json:"error_code"`
											}
											if json.Unmarshal(data, &reason) == nil && len(reason.ErrorCode) <= 64 {
												attempt.ResponseErrorCode = reason.ErrorCode
											}
										} else if kind == "build" {
											o, err := order(data)
											if err != nil || o.ID <= 0 {
												attempt.Error = "invalid_order"
											} else {
												attempt.Order = &o
											}
										} else {
											var v struct{ Data models.City }
											if json.Unmarshal(data, &v) != nil || v.Data.ID != a.Actor.City {
												attempt.Error = "invalid_city"
											}
										}
									}
								}
								finished := time.Now()
								attempt.Finished = finished.UTC()
								attempt.LatencyMS = float64(finished.Sub(began)) / float64(time.Millisecond)
								attempt.OfferedLatencyMS = float64(finished.Sub(planned)) / float64(time.Millisecond)
								record(attempt)
							}(a, attempt)
						default:
							attempt.Error = "driver_capacity"
							attempt.Finished = time.Now().UTC()
							record(attempt)
						}
					}
				}(stream.kind, stream.rate)
			}
			streams.Wait()
			requests.Wait()
			time.Sleep(time.Until(start.Add(time.Duration(phase.seconds) * time.Second)))
			_ = raw.Sync()
			row := map[string]any{"trial": trial + 1, "phase": phase.name, "seconds": phase.seconds}
			for _, kind := range []string{"read", "build"} {
				var group []e1Attempt
				for _, a := range all {
					if a.Trial == trial+1 && a.Phase == phase.name && a.Kind == kind {
						group = append(group, a)
					}
				}
				row[kind] = e1Summarize(group, phase.seconds)
			}
			summaries = append(summaries, row)
			result["phases"] = summaries
			if e = save(filepath.Join(d.Directory, "result.json"), result); e != nil {
				return e
			}
			fmt.Printf("E1 trial=%d phase=%s finished: %v\n", trial+1, phase.name, row)
		}
	}
	result["state"] = "measurement_complete_audit_pending"
	if e = save(filepath.Join(d.Directory, "result.json"), result); e != nil {
		return e
	}
	audit, e := e1Audit(r, d, all)
	result["audit"] = audit
	if e != nil {
		return e
	}
	after, e := e1Preservation(context.Background(), r.db, d.Limits)
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(d.Limits, after) {
		return fmt.Errorf("original primary-key prefixes changed")
	}
	result["original_tables_unchanged"] = len(after)
	if e = verifyE1Watermarks(r, d); e != nil {
		return e
	}
	result["original_watermarks_monotonic"] = true
	pass := true
	for _, row := range summaries {
		if row["phase"] != "steady" {
			continue
		}
		read, write := row["read"].(e1Series), row["build"].(e1Series)
		if read.P95MS > 100 || write.P95MS > 200 || float64(read.Unexpected+write.Unexpected)/float64(read.Planned+write.Planned) >= 0.001 || read.DriverOmitted+write.DriverOmitted > 0 {
			pass = false
		}
	}
	result["suggested_first_tier_targets_passed"] = pass
	result["state"] = "passed_with_limits"
	if !pass {
		result["state"] = "targets_not_met"
	}
	return nil
}

func e1SampleMySQL(ctx context.Context, r *runner, d e1Dataset, file *os.File) {
	enc := json.NewEncoder(file)
	var marks []string
	var args []any
	for _, world := range d.Worlds {
		marks = append(marks, "?")
		args = append(args, world)
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		sample := map[string]any{"utc": time.Now().UTC()}
		q, cancel := context.WithTimeout(ctx, 3*time.Second)
		rows, e := r.db.QueryContext(q, "SHOW GLOBAL STATUS WHERE Variable_name IN ('Queries','Threads_connected','Threads_running','Connections','Slow_queries','Innodb_row_lock_current_waits','Innodb_row_lock_waits','Innodb_row_lock_time','Innodb_buffer_pool_reads','Innodb_buffer_pool_read_requests','Innodb_data_reads','Innodb_data_writes','Innodb_os_log_written')")
		if e != nil {
			sample["error"] = "mysql_sample_failed"
		} else {
			values := map[string]string{}
			for rows.Next() {
				var k, v string
				if rows.Scan(&k, &v) == nil {
					values[k] = v
				}
			}
			rows.Close()
			sample["status"] = values
		}
		var total, completed, due, terminal int64
		var lag sql.NullFloat64
		if err := r.db.QueryRowContext(q, "SELECT COUNT(*),COALESCE(SUM(status=1),0),COALESCE(SUM(status=0 AND due_at<=UTC_TIMESTAMP()),0),COALESCE(SUM(status=2),0),MAX(TIMESTAMPDIFF(MICROSECOND,due_at,processed_at))/1000 FROM world_event WHERE world_id IN ("+strings.Join(marks, ",")+")", args...).Scan(&total, &completed, &due, &terminal, &lag); err != nil {
			sample["event_sample_error"] = "owned_event_query_failed"
		} else {
			sample["owned_events"] = map[string]any{"total": total, "unique_completed": completed, "due_pending": due, "terminal_failed": terminal, "max_processed_delay_ms": lag}
		}
		cancel()
		_ = enc.Encode(sample)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
