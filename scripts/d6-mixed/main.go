// d6-mixed exercises only the existing owned D6 rehearsal database and entry.
package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-sql-driver/mysql"
	"my-clan-wars/internal/entry"
	"my-clan-wars/models"
)

type actor struct {
	Player, City int64
	Token        string
}
type fixture struct {
	World, Legacy int64
	Players       []actor
}
type before struct {
	Economy models.MistEconomy
	Carry   [4]int64
	Member  int64
	Ledger  int64
}
type expected struct {
	Player, City   int64
	Request, Phase string
	Before         before
	Order          models.Order
}
type manifest struct {
	Mode          string
	Run           string
	World, Legacy int64
	InitialCounts [3]int64
	Signature     string
	Commands      []expected
}
type attempt struct {
	Phase, Kind, ID               string
	Status                        int
	Milliseconds, LagMilliseconds int64
	Error                         string
}
type report struct {
	Run, State, Error                  string
	Started, Finished                  time.Time
	WarmReads, MixedReads, MixedWrites int
	Stages                             map[string]bool
	Attempts                           []attempt
	Metrics                            map[string]any
	Audit                              map[string]any
}
type runner struct {
	c               entry.Config
	f               fixture
	db              *sql.DB
	client, control *http.Client
	key             []byte
	out             string
	m               manifest
	r               report
	mu              sync.Mutex
	sequence        atomic.Int64
}
type lostSuccess struct{ base http.RoundTripper }

func (l lostSuccess) RoundTrip(req *http.Request) (*http.Response, error) {
	r, e := l.base.RoundTrip(req)
	if e != nil {
		return r, e
	}
	if r.StatusCode == 200 {
		_, _ = io.Copy(io.Discard, r.Body)
		r.Body.Close()
		return nil, io.ErrUnexpectedEOF
	}
	return r, nil
}
func checkDSN(value string) error {
	c, e := mysql.ParseDSN(value)
	if e != nil {
		return errors.New("invalid local rehearsal DSN")
	}
	host, port, e := net.SplitHostPort(c.Addr)
	if e != nil || host != "127.0.0.1" || port != "13326" || !regexp.MustCompile("^slg_test_[0-9a-f]{16}$").MatchString(c.DBName) {
		return errors.New("requires owned loopback 13326 random database")
	}
	return nil
}
func save(path string, v any) error {
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	return entry.Atomic(path, b)
}
func (r *runner) persist() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e := save(filepath.Join(r.out, "manifest.json"), r.m); e != nil {
		return e
	}
	return save(filepath.Join(r.out, "result.json"), r.r)
}
func (r *runner) stage(name string) error {
	r.r.Stages[name] = true
	fmt.Println("PASS", name)
	return r.persist()
}
func (r *runner) request(ctx context.Context, index int, phase, kind, body string, drop bool, planned time.Time) ([]byte, int, string, error) {
	a := r.f.Players[index]
	method := "GET"
	path := fmt.Sprintf("/api/v1/worlds/%d/cities/%d", r.f.World, a.City)
	if body != "" {
		method = "POST"
		path += "/buildings"
	}
	id := fmt.Sprintf("%s-%s-%d", r.m.Run, phase, r.sequence.Add(1))
	req, e := http.NewRequestWithContext(ctx, method, "https://localhost:"+strings.Split(r.c.Listen, ":")[1]+path, strings.NewReader(body))
	if e != nil {
		return nil, 0, id, e
	}
	req.Header.Set("Authorization", "Bearer "+a.Token)
	req.Header.Set("X-D6-Attempt", id)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	client := r.client
	if drop {
		client = &http.Client{Timeout: 5 * time.Second, Transport: lostSuccess{r.client.Transport}}
	}
	start := time.Now()
	var lag int64
	if !planned.IsZero() {
		lag = start.Sub(planned).Milliseconds()
	}
	resp, e := client.Do(req)
	var b []byte
	code := 0
	category := ""
	if e != nil {
		category = "transport"
		var timed net.Error
		if errors.As(e, &timed) && timed.Timeout() {
			category = "timeout"
		}
		if drop && errors.Is(e, io.ErrUnexpectedEOF) {
			category = "intentional_response_loss"
		}
	} else {
		code = resp.StatusCode
		b, e = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if e != nil {
			category = "body_read"
		} else if code != 200 {
			category = "http"
		}
	}
	r.mu.Lock()
	r.r.Attempts = append(r.r.Attempts, attempt{phase, kind, id, code, time.Since(start).Milliseconds(), lag, category})
	r.mu.Unlock()
	return b, code, id, e
}
func body(key string, level int) string {
	return fmt.Sprintf("{\"slot\":2,\"code\":\"crop\",\"target_level\":%d,\"request_id\":%q}", level, key)
}
func order(b []byte) (models.Order, error) {
	var e struct {
		Code int
		Data models.Order
	}
	err := json.Unmarshal(b, &e)
	if err != nil || e.Code != 200 || e.Data.ID <= 0 {
		return e.Data, errors.New("invalid order response")
	}
	return e.Data, nil
}

func conflict(code int, b []byte) bool {
	var envelope struct {
		ErrorCode string `json:"error_code"`
	}
	return code == 409 && json.Unmarshal(b, &envelope) == nil && envelope.ErrorCode == "request_id_conflict"
}

// Nearest-rank percentiles keep the convention explicit for small write samples.
func percentile(sorted []int64, p int) int64 {
	if len(sorted) == 0 {
		return 0
	}
	index := (len(sorted)*p+99)/100 - 1
	if index < 0 {
		index = 0
	}
	if index >= len(sorted) {
		index = len(sorted) - 1
	}
	return sorted[index]
}
func (r *runner) controlChange(node string, disabled bool) error {
	b, _ := json.Marshal(map[string]any{"Node": node, "Disabled": disabled})
	req, _ := http.NewRequest("POST", "http://"+r.c.ControlListen+"/control", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+string(r.key))
	resp, e := r.control.Do(req)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 204 {
		return fmt.Errorf("control status %d", resp.StatusCode)
	}
	return nil
}
func (r *runner) waitRoute(want string) error {
	end := time.Now().Add(12 * time.Second)
	for time.Now().Before(end) {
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
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("route %s not confirmed", want)
}
func (r *runner) place(index int, key, phase string) (*expected, error) {
	a := r.f.Players[index]
	var cmd *expected
	for i := range r.m.Commands {
		if r.m.Commands[i].City == a.City {
			cmd = &r.m.Commands[i]
			break
		}
	}
	if cmd == nil {
		return nil, errors.New("city not reserved")
	}
	cmd.Request, cmd.Phase = key, phase
	if e := r.persist(); e != nil {
		return nil, e
	}
	return cmd, nil
}
func (r *runner) oracle(index int, key string) (models.Order, error) {
	var b []byte
	a := r.f.Players[index]
	e := r.db.QueryRow("SELECT r.result FROM command_request r JOIN city c ON c.world_id=r.world_id AND c.world_player_id=r.world_player_id WHERE c.world_id=? AND c.id=? AND r.request_id=? AND r.command_type=1", r.f.World, a.City, key).Scan(&b)
	var got models.Order
	if e != nil {
		return got, e
	}
	e = json.Unmarshal(b, &got)
	return got, e
}
func (r *runner) idem() error {
	defer func() { _ = r.controlChange("A", false); _ = r.controlChange("B", false) }()
	if !r.r.Stages["M2"] {
		for _, tc := range []struct {
			index         int
			first, second string
		}{{19, "A", "B"}, {20, "B", "A"}} {
			key := r.m.Run + "-" + strings.ToLower(tc.first+tc.second)
			cmd, e := r.place(tc.index, key, tc.first+tc.second)
			if e != nil {
				return e
			}
			if e = r.controlChange(tc.second, true); e != nil {
				return e
			}
			if e = r.waitRoute(tc.first); e != nil {
				return e
			}
			_, code, _, e := r.request(context.Background(), tc.index, cmd.Phase, "lost_write", body(key, 1), true, time.Time{})
			if !errors.Is(e, io.ErrUnexpectedEOF) || code != 0 {
				return errors.New("response was not intentionally lost after 200")
			}
			recovered, e := r.oracle(tc.index, key)
			if e != nil {
				return e
			}
			cmd.Order = recovered
			if e = r.persist(); e != nil {
				return e
			}
			if e = r.controlChange(tc.first, true); e != nil {
				return e
			}
			if e = r.controlChange(tc.second, false); e != nil {
				return e
			}
			if e = r.waitRoute(tc.second); e != nil {
				return e
			}
			b, code, _, e := r.request(context.Background(), tc.index, cmd.Phase, "replay", body(key, 1), false, time.Time{})
			if e != nil || code != 200 {
				return errors.New("cross-node retry failed")
			}
			got, e := order(b)
			if e != nil || got != recovered {
				return errors.New("cross-node result mismatch")
			}
			if e = r.controlChange(tc.first, false); e != nil {
				return e
			}
			if e = r.waitRoute("AB"); e != nil {
				return e
			}
		}
		var group sync.WaitGroup
		failures := make(chan error, 12)
		for i := 0; i < 12; i++ {
			group.Add(1)
			go func() {
				defer group.Done()
				cmd := r.m.Commands[18]
				b, code, _, e := r.request(context.Background(), 19, "concurrent", "replay", body(cmd.Request, 1), false, time.Time{})
				if e != nil || code != 200 {
					failures <- errors.New("concurrent replay failed")
					return
				}
				got, e := order(b)
				if e != nil || got != cmd.Order {
					failures <- errors.New("concurrent replay changed result")
				}
			}()
		}
		group.Wait()
		close(failures)
		for e := range failures {
			return e
		}
		if e := r.stage("M2"); e != nil {
			return e
		}
	}
	cmd := r.m.Commands[18]
	b, code, _, e := r.request(context.Background(), 19, "conflict", "expected_rejection", body(cmd.Request, 2), false, time.Time{})
	if e != nil || !conflict(code, b) {
		return errors.New("changed-payload conflict not enforced")
	}
	shared := r.m.Run + "-shared"
	for _, index := range []int{21, 22} {
		cmd, e := r.place(index, shared, "isolation")
		if e != nil {
			return e
		}
		b, code, _, e := r.request(context.Background(), index, "isolation", "new_write", body(shared, 1), false, time.Time{})
		if e != nil || code != 200 {
			return errors.New("per-player request key failed")
		}
		cmd.Order, e = order(b)
		if e != nil {
			return e
		}
		if e = r.persist(); e != nil {
			return e
		}
	}
	if r.m.Commands[20].Order.ID == r.m.Commands[21].Order.ID {
		return errors.New("players shared one order")
	}
	return r.stage("M3")
}
func (r *runner) load() error {
	// Absolute planned times avoid request-duration drift. Requests may overlap.
	for _, phase := range []struct {
		name    string
		seconds int
		writes  bool
	}{{"warm", 60, false}, {"mixed", 180, true}} {
		start := time.Now()
		var group sync.WaitGroup
		failures := make(chan error, 400)
		for i := 0; i < phase.seconds*2; i++ {
			planned := start.Add(time.Duration(i) * 500 * time.Millisecond)
			time.Sleep(time.Until(planned))
			group.Add(1)
			go func(planned time.Time) {
				defer group.Done()
				_, code, _, e := r.request(context.Background(), 0, phase.name, "read", "", false, planned)
				if e != nil || code != 200 {
					failures <- errors.New("scheduled read failed")
				}
			}(planned)
			if phase.writes && i%20 == 0 {
				index := i/20 + 1
				cmd, e := r.place(index, fmt.Sprintf("%s-m%02d", r.m.Run, index), "mixed")
				if e != nil {
					return e
				}
				group.Add(1)
				go func(index int, cmd *expected, planned time.Time) {
					defer group.Done()
					b, code, _, e := r.request(context.Background(), index, "mixed", "new_write", body(cmd.Request, 1), false, planned)
					if e != nil || code != 200 {
						failures <- errors.New("scheduled build failed")
						return
					}
					got, e := order(b)
					if e != nil {
						failures <- e
						return
					}
					r.mu.Lock()
					cmd.Order = got
					r.mu.Unlock()
				}(index, cmd, planned)
			}
		}
		group.Wait()
		time.Sleep(time.Until(start.Add(time.Duration(phase.seconds) * time.Second)))
		close(failures)
		for e := range failures {
			return e
		}
		if phase.writes {
			r.r.MixedReads = 360
			r.r.MixedWrites = 18
		} else {
			r.r.WarmReads = 120
		}
		if e := r.persist(); e != nil {
			return e
		}
		fmt.Println("PASS", phase.name, "scheduled window completed")
	}
	return r.stage("M4")
}
func (r *runner) await() error {
	last := time.Time{}
	for _, c := range r.m.Commands {
		if c.Order.ID == 0 {
			return errors.New("manifest order missing")
		}
		if c.Order.FinishAt.After(last) {
			last = c.Order.FinishAt
		}
	}
	end := last.Add(60 * time.Second)
	for time.Now().Before(end) {
		remaining := 0
		for _, c := range r.m.Commands {
			var status int
			var due, processed sql.NullTime
			if e := r.db.QueryRow("SELECT status,due_at,processed_at FROM world_event WHERE world_id=? AND city_id=? AND subject_id=?", r.m.World, c.City, c.Order.ID).Scan(&status, &due, &processed); e != nil {
				return e
			}
			if status != 1 {
				remaining++
			} else if !processed.Valid || processed.Time.Before(c.Order.FinishAt) {
				return errors.New("early completion observed")
			}
		}
		if remaining == 0 {
			return nil
		}
		if e := r.persist(); e != nil {
			return e
		}
		time.Sleep(time.Second)
	}
	return errors.New("natural completion deadline exceeded")
}
func (r *runner) metrics() error {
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
	groups := map[string][]int64{}
	errorsByGroup := map[string]int{}
	timeoutsByGroup := map[string]int{}
	lossesByGroup := map[string]int{}
	rejectionsByGroup := map[string]int{}
	dist := map[string]int{}
	lags := map[string]int64{}
	for _, a := range r.r.Attempts {
		row, ok := rows[a.ID]
		if !ok {
			return errors.New("attempt missing from upstream log")
		}
		name := ""
		for _, n := range r.c.Nodes {
			if n.Address == row.Upstream {
				name = n.Name
			}
		}
		if name == "" || strings.Contains(row.Upstream, ",") {
			return errors.New("unexpected route or automatic retry")
		}
		if a.Phase == "AB" || a.Phase == "BA" {
			want := a.Phase[:1]
			if a.Kind == "replay" {
				want = a.Phase[1:]
			}
			if name != want || row.Status != 200 {
				return errors.New("lost-response retry did not cross the required upstreams")
			}
		}
		dist[a.Phase+"-"+name]++
		key := a.Phase + "/" + a.Kind + "/" + name
		if a.Error == "intentional_response_loss" {
			lossesByGroup[key]++
		} else if a.Kind == "expected_rejection" && a.Status == 409 {
			rejectionsByGroup[key]++
		} else if a.Error != "" || a.Status != 200 {
			errorsByGroup[key]++
		}
		if a.Error == "timeout" {
			timeoutsByGroup[key]++
		}
		groups[key] = append(groups[key], a.Milliseconds)
		if a.LagMilliseconds > lags[key] {
			lags[key] = a.LagMilliseconds
		}
		if a.Phase == "mixed" || a.Phase == "warm" {
			if a.Status != 200 || a.Error != "" {
				return errors.New("unexpected load failure")
			}
		}
	}
	if dist["mixed-A"] == 0 || dist["mixed-B"] == 0 || dist["concurrent-A"] == 0 || dist["concurrent-B"] == 0 {
		return errors.New("both upstreams not observed")
	}
	for key, values := range groups {
		sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
		r.r.Metrics[key] = map[string]any{"attempts": len(values), "p95_ms": percentile(values, 95), "p99_ms": percentile(values, 99), "max_dispatch_lag_ms": lags[key], "unexpected_errors": errorsByGroup[key], "timeouts": timeoutsByGroup[key], "intentional_losses": lossesByGroup[key], "expected_rejections": rejectionsByGroup[key]}
	}
	r.r.Metrics["distribution"] = dist
	return nil
}
func main() {
	e1Prepare := flag.String("e1-prepare", "", "prepare retained E1 worlds in owned existing test database")
	e1Run := flag.String("e1-run", "", "run once against a prepared E1 dataset")
	e1Audit := flag.String("e1-audit", "", "read-only audit of an existing finished E1 measurement")
	e1Reads := flag.Int("e1-reads", 50, "fixed offered read requests per second")
	e1Writes := flag.Int("e1-writes", 5, "fixed offered new build requests per second")
	config := flag.String("config", "", "owned D6 entry config")
	auditPath := flag.String("audit", "", "existing manifest to audit without new writes")
	resumePath := flag.String("resume", "", "resume owned run after M2 and before load")
	faultPhase := flag.String("fault-phase", "", "F1A | F1B | F2A | F2B | F3")
	faultAggregate := flag.Bool("fault-aggregate", false, "read-only aggregate all owned fault manifests, including failed orchestration")
	rollingPackages := flag.String("rolling-packages", "", "owned V1/V2 package manifest for D6.4")
	rollingRoutes := flag.Bool("rolling-routes", false, "read-only D6.4 routing transition check")
	rollingReport := flag.String("rolling-report", "", "verify completed D6.4 report against entry logs")
	closurePlan := flag.String("closure-plan", "", "read-only D6.5 manifest reconciliation plan")
	closureArchive := flag.String("closure-archive", "", "seal sanitized D6.5 report, never raw fixtures or credentials")
	backlogDirectory := flag.String("backlog-directory", "", "owned persistent broker backlog recovery evidence directory")
	backlogRecoverManifest := flag.String("backlog-recover-manifest", "", "consume only existing recorded probe messages, no republishing or reset")
	backlogSettleManifest := flag.String("backlog-settle-manifest", "", "verify recorded ACK replays then test cursor after a 15-second stable interval")
	backlogFinishManifest := flag.String("backlog-finish-manifest", "", "ACK only the last two known probe replays, no more crash or reset")
	flag.Parse()
	if *e1Audit != "" {
		if e := auditRecordedE1(*config, *e1Audit); e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		return
	}
	if *e1Prepare != "" || *e1Run != "" {
		var e error
		if *e1Prepare != "" {
			e = prepareE1(*config, *e1Prepare, *e1Reads, *e1Writes)
		} else {
			e = runE1(*config, *e1Run)
		}
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		return
	}
	if *backlogFinishManifest != "" {
		if e := finishBacklogKnown(*backlogFinishManifest); e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		return
	}
	if *backlogSettleManifest != "" {
		if e := settleBacklogManifest(*backlogSettleManifest); e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		return
	}
	if *backlogRecoverManifest != "" {
		if e := recoverBacklogManifest(*backlogRecoverManifest); e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		return
	}
	if *backlogDirectory != "" {
		if e := executeBacklog(*config, *backlogDirectory); e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		return
	}
	if *closureArchive != "" {
		if e := archiveClosure(*closureArchive); e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		return
	}
	if *closurePlan != "" {
		if e := executeClosure(*config, *closurePlan); e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		return
	}
	if *rollingReport != "" {
		if e := verifyRollingReport(*config, *rollingReport); e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		return
	}
	if *rollingRoutes {
		if e := checkRollingRoutes(*config); e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		return
	}
	if *rollingPackages != "" {
		if e := executeRolling(*config, *rollingPackages); e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		return
	}
	if *faultAggregate {
		if e := aggregateFaults(*config); e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		return
	}
	if *faultPhase != "" {
		if *faultPhase == "F4P" || *faultPhase == "F4A" || *faultPhase == "F5" {
			if e := executeInstrumented(*config, *faultPhase); e != nil {
				fmt.Fprintln(os.Stderr, e)
				os.Exit(1)
			}
			return
		}
		if e := executeFault(*config, *faultPhase); e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		return
	}
	if e := execute(*config, *auditPath, *resumePath); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
