package health

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sync"
	"time"
)

const maxRTT = 500 * time.Millisecond

var ErrClock = errors.New("untrusted clock")

type Sample struct {
	State  string `json:"state"`
	Offset int64  `json:"offset_ms"`
	Error  int64  `json:"uncertainty_ms"`
	at     time.Time
}

type Clock struct {
	Now          func() time.Time
	mu           sync.Mutex
	node, broker Sample
	blocked      bool
}

func (c *Clock) LocalNow() time.Time {
	if c != nil && c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Use monotonic elapsed time for the round trip and wall time for UTC.
func window(a, b time.Time) (time.Duration, bool) {
	d := b.Sub(a)
	wall := b.UTC().Sub(a.UTC())
	return d, d >= 0 && d <= maxRTT && wall >= 0 && (wall-d).Abs() <= 50*time.Millisecond
}

func measure(at time.Time, offset, uncertainty time.Duration) Sample {
	s := Sample{"ok", offset.Milliseconds(), uncertainty.Milliseconds(), at}
	if offset.Abs() > 2*time.Second-uncertainty {
		s.State = "skew"
	}
	return s
}

func (c *Clock) Check(a, db, b time.Time) error {
	d, ok := window(a, b)
	s := Sample{State: "unknown", at: b}
	if ok && !db.IsZero() {
		s = measure(b, a.UTC().Add(d/2).Sub(db), d/2)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// Keep the latest completed sample even after a corrected fast wall clock.
	s.at = time.Now()
	c.node = s
	if s.State != "ok" || c.blocked {
		return ErrClock
	}
	return nil
}

func (c *Clock) Snapshot() (Sample, Sample, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n, b := c.node, c.broker
	if n.State == "" {
		n.State = "unknown"
	}
	if b.State == "" || time.Since(b.at) > 15*time.Second {
		b = Sample{State: "unknown"}
	}
	return n, b, c.blocked
}

func brokerSample(a, db, b, start, date, end time.Time) Sample {
	d, ok := window(a, b)
	h, valid := window(start, end)
	if !ok || !valid || db.IsZero() || date.IsZero() || start.Before(b) {
		return Sample{State: "unknown", at: end}
	}
	expected := db.Add(start.Sub(a) - d/2 + h/2)
	return measure(end, date.Add(time.Second/2).Sub(expected), d/2+h/2+time.Second/2)
}

var direct = &http.Client{Timeout: maxRTT, Transport: &http.Transport{DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func brokerDate(ctx context.Context, endpoint string) time.Time {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return time.Time{}
	}
	resp, err := direct.Do(r)
	if err != nil {
		return time.Time{}
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return time.Time{}
	}
	t, _ := http.ParseTime(resp.Header.Get("Date"))
	return t
}

func (c *Clock) updateBroker(s Sample) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.broker = s
	if s.State != "unknown" {
		c.blocked = s.State == "skew"
	}
}

// Sample separately so that a blocked broker can recover without admitting work.
func (c *Clock) ProbeBroker(ctx context.Context, db *sql.DB, endpoint string) {
	call, cancel := context.WithTimeout(ctx, maxRTT)
	defer cancel()
	a := time.Now()
	var ref time.Time
	err := db.QueryRowContext(call, "SELECT UTC_TIMESTAMP(6)").Scan(&ref)
	b := time.Now()
	if err != nil {
		c.updateBroker(Sample{State: "unknown", at: b})
		return
	}
	start := time.Now()
	date := brokerDate(ctx, endpoint)
	c.updateBroker(brokerSample(a, ref, b, start, date, time.Now()))
}
