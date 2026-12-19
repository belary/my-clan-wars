package health

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClockAdmission(t *testing.T) {
	c := &Clock{}
	a := time.Now()
	ref := a
	s := &State{Clock: c, BrokerEnabled: true, Probe: func(context.Context) error { return c.Check(a, ref, a) }}
	s.Broker.Store(true)
	h := s.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	check := func(path string, code int, key string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != code || !strings.Contains(w.Body.String(), key) {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}
	check("/status", 200, "degraded")
	c.updateBroker(Sample{State: "skew", at: a})
	check("/readyz", 503, "unready")
	check("/write", 503, "not_ready")
	check("/livez", 200, "live")
	c.updateBroker(Sample{State: "ok", at: a})
	check("/write", 204, "")
	ref = a.Add(4 * time.Second)
	check("/status", 503, "skew")
	ref = a
	check("/status", 200, "node_vs_db")
	s.Draining.Store(true)
	check("/status", 503, "draining")
}
func TestClockBounds(t *testing.T) {
	var c Clock
	a := time.Now()
	for _, v := range []struct {
		delta, rtt time.Duration
		ok         bool
	}{
		{0, 0, true}, {-2 * time.Second, 0, true}, {2 * time.Second, 0, true},
		{-3 * time.Second, 0, false}, {3 * time.Second, 0, false}, {-2 * time.Second, time.Millisecond, false},
		{0, -time.Millisecond, false}, {0, maxRTT, true}, {0, maxRTT + 1, false},
	} {
		if (c.Check(a, a.UTC().Add(v.delta), a.Add(v.rtt)) == nil) != v.ok {
			t.Fatal(v)
		}
	}
}

func TestClockStatusRecoversAfterFutureSample(t *testing.T) {
	var c Clock
	real := time.Now()
	fast := real.Add(5 * time.Minute)
	if c.Check(fast, real, fast) == nil {
		t.Fatal("fast node accepted")
	}
	if c.Check(real, real, real) != nil {
		t.Fatal("corrected node refused")
	}
	n, _, _ := c.Snapshot()
	if n.State != "ok" {
		t.Fatal("status retained future skew sample")
	}
}
func TestBrokerClock(t *testing.T) {
	var c Clock
	a := time.Now()
	db := a.UTC().Truncate(time.Second)
	for _, v := range []struct {
		delta   int
		state   string
		blocked bool
	}{
		{4, "skew", true}, {99, "unknown", true}, {-4, "skew", true}, {0, "ok", false}, {99, "unknown", false},
	} {
		date := db.Add(time.Duration(v.delta) * time.Second)
		if v.delta == 99 {
			date = time.Time{}
		}
		c.updateBroker(brokerSample(a, db, a, a, date, a.Add(10*time.Millisecond)))
		_, b, blocked := c.Snapshot()
		if b.State != v.state || blocked != v.blocked || (c.Check(a, db, a) != nil) != blocked {
			t.Fatal(v, b)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/", 302)
			return
		}
		w.Header().Set("Date", db.Format(http.TimeFormat))
	}))
	defer server.Close()
	if !brokerDate(context.Background(), server.URL).Equal(db) || !brokerDate(context.Background(), server.URL+"/redirect").IsZero() {
		t.Fatal("direct Date only")
	}
}
