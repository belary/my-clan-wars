//go:build hc03

package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"hash/fnv"
	"my-clan-wars/internal/citycache"
	"os"
	"sync"
	"time"
)

func HCShard(c MarchTarget) int {
	h := fnv.New32a()
	h.Write([]byte((Wake{World: c.World, City: c.City}).Key()))
	return int(h.Sum32() % 32)
}

type HCConfig struct {
	ScanMode, ScanAddr, ScanEnv string
	ScanCrash                   string
	DependencyTime              int64
	Legal                       []HCAction
	LongWindow, PrivateReads    bool
	Trial                       string
	YieldMS                     int
	Start                       time.Time
	World                       int64
	Role, Dir, Topic            string
	Actors                      []MarchTarget
	Tokens                      []string
	Binding                     citycache.Binding
	Redis                       string
	Reads                       int
	ExpectedAcks                int
}

type HCPoint struct {
	At    time.Time
	Name  string
	Value int64
}
type HCRecord struct {
	TrackPages bool
	mu         sync.Mutex
	Role       string
	PID        int
	Points     []HCPoint
	Battles    []MarchSample
	Pool       sql.DBStats
}

func (r *HCRecord) Point(k string, n int64) {
	at := time.Now().UTC()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Points = append(r.Points, HCPoint{at, k, n})
}
func (r *HCRecord) CountValue(k string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, p := range r.Points {
		if p.Name == k {
			n++
		}
	}
	return n
}
func (r *HCRecord) Count(k string)                     { r.Point(k, 1) }
func (r *HCRecord) Duration(k string, d time.Duration) { r.Point(k, int64(d)) }
func (r *HCRecord) ObserveMarch(m MarchSample) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Battles = append(r.Battles, m)
}
func (r *HCRecord) Scanned(_ context.Context, _ *sql.Conn, q []QueueID) {
	r.Point("discovered", int64(len(q)))
	if r.TrackPages && len(q) > 0 && q[0].City > 0 {
		r.Point("page_first", q[0].City)
		r.Point("page_last", q[len(q)-1].City)
		r.Point("page_size", int64(len(q)))
	}
}
func (r *HCRecord) Save(file string, db *sql.DB) error {
	r.Pool = db.Stats()
	r.PID = os.Getpid()
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return os.WriteFile(file, b, 0600)
}

func HCScan(ctx context.Context, s *GameService, r *HCRecord, start time.Time, interval time.Duration) error {
	scanner := NewScanner(s, 64, 64, 2)
	select {
	case <-ctx.Done():
		return nil
	case <-time.After(time.Until(start)):
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		r.Count("scan_start")
		err := scanner.Cities(ctx)
		r.Count("scan_stop")
		if err != nil && ctx.Err() == nil {
			return err
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return nil
		}
	}
}

// HCAction is sent only to the isolated test child, never a deployed API.
type HCAction struct {
	Actor                              int
	Kind, Path, Body, Changed, Request string
}
