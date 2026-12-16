package testdb

import (
	"net"
	"os"
	"testing"
)

func RedisAddr(t *testing.T) string {
	t.Helper()
	addr := os.Getenv("SLG_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("SLG_TEST_REDIS_ADDR unset")
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		t.Fatal("Redis tests require a loopback address")
	}
	return addr
}
