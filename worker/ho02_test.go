//go:build hc03

package worker

import (
	"crypto/rand"
	"errors"
	"os"
	"testing"
	"time"

	"my-clan-wars/internal/testdb"
	"my-clan-wars/services"
)

// Hard exit only in the disposable hc03 child, leaving the lease behind.
type hoCrash struct {
	*services.HCRecord
	point string
}

func (o *hoCrash) ObserveMarch(m services.MarchSample) {
	if o.point == "mid" && m.Outcome == "committed" {
		os.Exit(73)
	}
	o.HCRecord.ObserveMarch(m)
}
func (o *hoCrash) Count(name string) {
	if o.point == "cursor" && name == "redis_scan_precommit" {
		os.Exit(73)
	}
	o.HCRecord.Count(name)
}

func TestHO02ReplyLoss(t *testing.T) {
	for _, op := range []string{"renew", "complete"} {
		t.Run(op, func(t *testing.T) {
			ctx := t.Context()
			addr, scope := testdb.RedisAddr(t), rand.Text()
			store := testLeaseStore(t, addr, scope)
			lease := mustAcquire(t, store)
			proxy, reply := dropLeaseReply(t, addr, scope)
			lease.store = proxy
			err := lease.mutate(ctx, op, services.QueueID{World: 7, City: 23})
			if !errors.Is(err, errLeaseUnavailable) || lease.canDispatch() {
				t.Fatalf("unsafe unknown %s: %v", op, err)
			}
			if <-reply != ":1\r\n" {
				t.Fatal("server did not apply operation")
			}
			if op == "complete" {
				checkProgress(t, store, "7", "23", lease.token)
			}
			time.Sleep(store.ttl)
			verifySuccessor(t, lease, mustAcquire(t, store))
		})
	}
}
