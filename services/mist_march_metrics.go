package services

import (
	"errors"
	"time"

	"github.com/go-sql-driver/mysql"
)

// MarchSample is one attempt at the two-city arrival transaction. The first
// attempt in a dependency chain owns the probe. IDs are for offline joins only.
// End is sampled immediately after Commit returns, before any observer callback.
// Only confirmed commits on a validated, unscaled clock have a latency sample.
type MarchSample struct {
	World, Event, March, Attacker, Defender int64
	Source, Outcome                         string
	Retrying                                bool
	Due, Start, End                         time.Time
	Probe                                   time.Duration
	Stages                                  []MarchStage
	ClockValid                              bool
}

type MarchStage struct {
	Name    string
	Elapsed time.Duration
}

// MarchObserver optionally receives per-attempt detail under the same
// concurrency contract as Observer. The service retains no history.
type MarchObserver interface {
	ObserveMarch(MarchSample)
}

func marchSource(source string) string {
	switch source {
	case "consumer", "scan", "manual":
		return source
	case "catchup", "march":
		return "catchup"
	default:
		return "other"
	}
}

type marchTimer struct {
	sample MarchSample
	stage  string
	since  time.Time
}

func (s *GameService) startMarch(world int64, e event, source string, probe time.Duration) *marchTimer {
	if s.Observer == nil {
		return nil
	}
	start := time.Now()
	return &marchTimer{
		sample: MarchSample{World: world, Event: e.ID, March: e.Subject, Attacker: e.Peer, Defender: e.City,
			Source: marchSource(source), Due: e.Due.UTC(), Start: start.UTC(), Probe: probe,
			ClockValid: s.CheckUTC != nil && s.PlayWorld == 0, Stages: make([]MarchStage, 0, 16)},
		stage: "connection", since: start,
	}
}

// Use the process monotonic clock for elapsed times. Do not call GameService.Now
// or an external recorder while timing a locked phase.
func (m *marchTimer) step(next string) {
	if m == nil {
		return
	}
	now := time.Now()
	m.sample.Stages = append(m.sample.Stages, MarchStage{m.stage, now.Sub(m.since)})
	m.since, m.stage = now, next
}

func (m *marchTimer) stop(outcome string) {
	if m == nil || !m.sample.End.IsZero() {
		return
	}
	m.step("")
	m.sample.End = m.since.UTC()
	m.sample.Outcome = outcome
}

func marchError(err error) string {
	var db *mysql.MySQLError
	if errors.As(err, &db) {
		switch db.Number {
		case 1205:
			return "lock_timeout"
		case 1213:
			return "deadlock"
		}
	}
	switch {
	case errors.Is(err, ErrBlocked):
		return "blocked"
	case errors.Is(err, ErrBacklog):
		return "backlog"
	case errors.Is(err, ErrCacheGuard):
		return "cache_error"
	case errors.Is(err, ErrClock):
		return "clock_error"
	case Transient(err):
		return "transient"
	default:
		return "failed"
	}
}

func (m *marchTimer) publish(o Observer, err error) {
	if m.sample.End.IsZero() {
		m.stop(marchError(err))
	}
	v := m.sample
	o.Count("march_attempt_" + v.Source)
	if v.Retrying {
		o.Count("march_retry_" + v.Source)
	}
	o.Count("march_result_" + v.Source + "_" + v.Outcome)
	var elapsed time.Duration
	group := "incomplete"
	if v.Outcome == "committed" {
		group = "committed"
	}
	for _, x := range v.Stages {
		elapsed += x.Elapsed
		o.Duration("march_stage_"+v.Source+"_"+group+"_"+x.Name, x.Elapsed)
	}
	o.Duration("march_tx_"+v.Source+"_"+group, elapsed)
	if v.Outcome == "committed" && v.ClockValid {
		o.Duration("march_completion_"+v.Source, v.End.Sub(v.Due))
	}
	if detail, ok := o.(MarchObserver); ok {
		detail.ObserveMarch(v)
	}
}
