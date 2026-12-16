package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedisConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("SLG_DSN", "root@tcp(127.0.0.1:13316)/slg_test_config")
	t.Setenv("SLG_REDIS_USERNAME", "")
	t.Setenv("SLG_REDIS_PASSWORD", "")
	for _, tc := range []struct{ yaml, addr, problem string }{
		{"{}", "", ""},
		{"{enabled: false}", "unused", ""},
		{"{scan_enabled: true}", "", "redis.scan_enabled"},
		{"{enabled: true, scan_enabled: true}", "127.0.0.1:6379", ""},
		{"{enabled: true}", "", "SLG_REDIS_ADDR"},
		{"{enabled: true}", "secret@host:6379", "SLG_REDIS_ADDR"},
		{"{enabled: true}", "127.0.0.1:65536", "SLG_REDIS_ADDR"},
		{"{enabled: true, pool_size: 17}", "127.0.0.1:6379", "redis.pool_size"},
		{"{enabled: true, environment: 'prod:test'}", "127.0.0.1:6379", "redis.environment"},
		{"{enabled: true, dial_timeout: 300ms}", "127.0.0.1:6379", "redis timeouts"},
		{"{enabled: true, io_timeout: -1ms}", "127.0.0.1:6379", "redis timeouts"},
		{"{enabled: true, pool_size: 1, acquire_timeout: 120ms}", "127.0.0.1:6379", ""},
		{"{enabled: true}", "127.0.0.1:6379", ""},
	} {
		t.Setenv("SLG_REDIS_ADDR", tc.addr)
		if err := os.WriteFile(path, []byte("redis: "+tc.yaml), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(path)
		if tc.problem != "" {
			if err == nil || !strings.Contains(err.Error(), tc.problem) || strings.Contains(err.Error(), "secret") {
				t.Fatalf("%s: %v", tc.yaml, err)
			}
		} else if err != nil || cfg.Redis.Enabled != (tc.addr == "127.0.0.1:6379") || cfg.Redis.ScanEnabled != strings.Contains(tc.yaml, "scan_enabled: true") {
			t.Fatalf("%s: unexpected switches or error: %v", tc.yaml, err)
		}
	}
}

func TestRedisNamespace(t *testing.T) {
	prefix := func(env, dsn string) string {
		t.Helper()
		key, err := (RedisConfig{Environment: env}).ScanPrefix(dsn)
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	const dsn = "user:secret@tcp(127.0.0.1:13316)/slg_test_a"
	a := prefix("test", dsn)
	if !strings.HasPrefix(a, "my-clan-wars:test:") || !strings.HasSuffix(a, ":scan:v1:") || strings.Contains(a, "secret") ||
		a != prefix("test", "other@tcp(127.0.0.1:13316)/slg_test_a") ||
		a == prefix("local", dsn) || a == prefix("test", dsn+"b") || a == prefix("test", strings.Replace(dsn, "13316", "3308", 1)) {
		t.Fatal("wrong Redis namespace isolation")
	}
}
