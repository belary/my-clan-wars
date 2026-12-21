// Package testredis launches a private Redis process for a single test.
// No helper accepts an existing Redis endpoint.
package testredis

import (
	"crypto/rand"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
)

type Server struct {
	Address, RunID, Password, Admin string
	cmd                             *exec.Cmd
	retired                         string
	Root                            redis.Conn
}

func Start(t *testing.T) *Server {
	t.Helper()
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	s := &Server{Address: l.Addr().String(), Password: rand.Text(), Admin: rand.Text()}
	l.Close()
	s.Restart(t)
	return s
}

func (s *Server) Stop() {
	if s.Root != nil {
		s.Root.Close()
		s.Root = nil
	}
	if s.cmd != nil {
		s.cmd.Process.Kill()
		s.cmd.Wait()
		if s.cmd.ProcessState != nil {
			s.retired = s.RunID
		}
		s.cmd = nil
	}
}

// Only children started with save disabled and disposable working directories
// can be certified. Wait returned, and no other process will reuse their data.
func (s *Server) ConfirmRetired(run string) error {
	if run == "" || run != s.retired {
		return fmt.Errorf("not a stopped test child")
	}
	return nil
}

func (s *Server) Restart(t *testing.T) {
	t.Helper()
	s.Stop()
	exe := os.Getenv("SLG_CITY_TEST_SERVER")
	if exe == "" {
		t.Skip("SLG_CITY_TEST_SERVER unset: requires disposable Redis executable")
	}
	_, port, err := net.SplitHostPort(s.Address)
	if err != nil || port == "6379" {
		t.Fatal("invalid disposable address")
	}
	dir := t.TempDir()
	root := rand.Text()
	conf := fmt.Sprintf(`bind 127.0.0.1
port %s
save ""
appendonly no
maxmemory-policy noeviction
daemonize no
logfile redis.log
user default on >%s ~* +@all
user city_admin on >%s ~mcw:* +info +eval +get +exists +mset +set +config|get
user city on >%s +info +eval +get ~mcw:* (+set +incr +del ~mcw:*:sequence ~mcw:*:mirror ~mcw:*:c[0-9]*)
`, port, root, s.Admin, s.Password)
	if err = os.WriteFile(filepath.Join(dir, "trial.conf"), []byte(conf), 0600); err != nil {
		t.Fatal(err)
	}
	s.cmd = exec.Command(exe, "trial.conf")
	s.cmd.Dir = dir
	if err = s.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); {
		conn, e := redis.Dial("tcp", s.Address, redis.DialPassword(root), redis.DialConnectTimeout(50*time.Millisecond), redis.DialReadTimeout(time.Second))
		if e == nil {
			s.Root = conn
			info, e := redis.String(conn.Do("INFO", "server"))
			if e != nil {
				t.Fatal(e)
			}
			for _, line := range strings.Split(info, "\r\n") {
				if strings.HasPrefix(line, "run_id:") {
					s.RunID = strings.TrimPrefix(line, "run_id:")
					return
				}
			}
			t.Fatal("missing run id")
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatal("disposable Redis startup failed")
}
