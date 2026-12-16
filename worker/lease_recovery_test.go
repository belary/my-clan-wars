package worker

import (
	"bufio"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
	"my-clan-wars/internal/testdb"
	"my-clan-wars/services"
)

// Exercise the server-side comparison even when the local deadline would
// already have rejected a paused caller. These commands model delayed packets.
func verifySuccessor(t *testing.T, old, current *scanLease) {
	t.Helper()
	ctx := t.Context()
	s := current.store
	defer s.client.do(ctx, "DEL", s.progress)
	if err := current.save(ctx, services.QueueID{World: 7, City: 91}); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"renew", "save", "complete", "release"} {
		err := s.compareAndApply(ctx, old.token, op, 10*time.Second, services.QueueID{World: 1, City: 2}, 0)
		if !errors.Is(err, errLeaseLost) {
			t.Fatalf("old %s: %v", op, err)
		}
		owner, err := redis.String(s.client.do(ctx, "GET", s.key))
		if err != nil || owner != current.token {
			t.Fatalf("%s changed ownership", op)
		}
		ttl, err := redis.Int64(s.client.do(ctx, "PTTL", s.key))
		if err != nil || ttl <= 0 || ttl > s.ttl.Milliseconds() {
			t.Fatalf("%s changed TTL: %d", op, ttl)
		}
		checkProgress(t, s, "7", "91", "")
	}
	if err := current.complete(ctx, services.QueueID{World: 7, City: 91}); err != nil {
		t.Fatal(err)
	}
	checkProgress(t, s, "7", "91", current.token)
	if err := current.release(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestLeasePausedOwner(t *testing.T) {
	addr, scope := testdb.RedisAddr(t), rand.Text()
	a, b := testLeaseStore(t, addr, scope), testLeaseStore(t, addr, scope)
	old := mustAcquire(t, a)
	start := time.Now()
	time.Sleep(a.ttl + 150*time.Millisecond)
	pause := time.Since(start)
	current := mustAcquire(t, b)
	t.Logf("ttl=%s pause=%s takeover call=%s", a.ttl, pause, time.Since(start)-pause)
	if old.canDispatch() {
		t.Fatal("expired owner still dispatching")
	}
	verifySuccessor(t, old, current)
}

func TestLeaseProcessExit(t *testing.T) {
	addr := testdb.RedisAddr(t)
	if scope := os.Getenv("SLG_LEASE_EXIT_CHILD"); scope != "" {
		s := testLeaseStore(t, addr, scope)
		mustAcquire(t, s)
		os.Exit(73) // no release or pool cleanup
	}
	scope := rand.Text()
	s := testLeaseStore(t, addr, scope)
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestLeaseProcessExit$")
	cmd.Env = append(os.Environ(), "SLG_LEASE_EXIT_CHILD="+scope)
	var exit *exec.ExitError
	if err := cmd.Run(); !errors.As(err, &exit) || exit.ExitCode() != 73 {
		t.Fatalf("child exit: %v", err)
	}
	start := time.Now()
	if lease, err := s.acquire(t.Context()); lease != nil || err != nil {
		t.Fatal("expected busy after exit", err)
	}
	for time.Since(start) < s.ttl+time.Second {
		time.Sleep(20 * time.Millisecond)
		next, err := s.acquire(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if next != nil {
			t.Logf("ttl=%s takeover after child exit=%s", s.ttl, time.Since(start))
			if err := next.release(t.Context()); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatal("no takeover")
}

// Forward one real Redis command but withhold its reply until the client
// times out. Observe the server response separately to prove it was applied.
func dropLeaseReply(t *testing.T, addr, scope string) (*scanLeaseStore, <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	back, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { back.Close() })
	replies := make(chan string, 1)
	go func() {
		defer close(replies)
		front, err := listener.Accept()
		if err != nil {
			return
		}
		defer front.Close()
		defer back.Close()
		back.SetDeadline(time.Now().Add(2 * time.Second))
		go io.Copy(back, front)
		reply, _ := bufio.NewReader(back).ReadString('\n')
		replies <- reply
		<-t.Context().Done()
	}()
	return testLeaseStore(t, listener.Addr().String(), scope), replies
}

func TestLeaseUnknownOutcome(t *testing.T) {
	ctx := t.Context()
	addr, scope := testdb.RedisAddr(t), rand.Text()
	s := testLeaseStore(t, addr, scope)
	proxy, reply := dropLeaseReply(t, addr, scope)
	if l, err := proxy.acquire(ctx); l != nil || !errors.Is(err, errLeaseUnavailable) {
		t.Fatal("unknown acquire", err)
	}
	if <-reply != "+OK\r\n" {
		t.Fatal("SET not applied")
	}
	if l, err := s.acquire(ctx); l != nil || err != nil {
		t.Fatal("unconfirmed lease not respected")
	}
	time.Sleep(s.ttl)
	next := mustAcquire(t, s)
	// Force a timeout after a successful progress write.
	proxy, reply = dropLeaseReply(t, addr, scope)
	next.store = proxy
	defer s.client.do(ctx, "DEL", s.progress)
	if err := next.save(ctx, services.QueueID{World: 4, City: 8}); !errors.Is(err, errLeaseUnavailable) {
		t.Fatal("unknown write", err)
	}
	if <-reply != ":1\r\n" || next.canDispatch() {
		t.Fatal("unconfirmed write allowed dispatch")
	}
	if err := next.complete(ctx, services.QueueID{}); !errors.Is(err, errLeaseLost) {
		t.Fatal("late completion", err)
	}
	checkProgress(t, s, "4", "8", "")
}

func TestLeaseRedisRestart(t *testing.T) {
	exe := os.Getenv("SLG_TEST_REDIS_SERVER")
	if exe == "" {
		t.Skip("SLG_TEST_REDIS_SERVER unset: disposable Redis restart not exercised")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	_, port, err := net.SplitHostPort(addr)
	listener.Close()
	if err != nil || port == "6379" {
		t.Fatal("expected a disposable port")
	}
	launch := func() *exec.Cmd {
		cmd := exec.CommandContext(t.Context(), exe, "--bind", "127.0.0.1", "--port", port, "--appendonly", "no", "--daemonize", "no", "--logfile", "trial.log")
		cmd.Dir = t.TempDir()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if cmd.ProcessState == nil {
				cmd.Process.Kill()
				cmd.Wait()
			}
		})
		end := time.Now().Add(5 * time.Second)
		for time.Now().Before(end) {
			conn, err := net.DialTimeout("tcp", addr, 50*time.Millisecond)
			if err == nil {
				conn.Close()
				return cmd
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("temporary Redis startup failed")
		return nil
	}
	first := launch()
	scope := rand.Text()
	a := testLeaseStore(t, addr, scope)
	old := mustAcquire(t, a)
	start := time.Now()
	if err := first.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	first.Wait()
	launch()
	b := testLeaseStore(t, addr, scope)
	current := mustAcquire(t, b)
	t.Logf("temporary port=%s restart and takeover=%v", port, time.Since(start))
	if err := old.renew(t.Context()); err == nil || old.canDispatch() {
		t.Fatal("pre-restart lease still valid")
	}
	verifySuccessor(t, old, current)
}
