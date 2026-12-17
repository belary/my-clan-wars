package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHealthConfig(t *testing.T) {
	t.Setenv("SLG_DSN", "root@tcp(127.0.0.1:13316)/slg_test_config")
	path := filepath.Join(t.TempDir(), "config.yaml")
	for _, bad := range []string{"health_addr: '0.0.0.0:1234'", "shutdown_timeout: -1s", "shutdown_timeout: 2m"} {
		if os.WriteFile(path, []byte(bad), 0600) != nil {
			t.Fatal("fixture")
		}
		if _, err := Load(path); err == nil {
			t.Fatal(bad)
		}
	}
	os.WriteFile(path, []byte("health_addr: '127.0.0.1:18082'\nshutdown_timeout: 1s"), 0600)
	t.Setenv("SLG_CONTROL_TOKEN", "short")
	if _, err := Load(path); err == nil {
		t.Fatal("short control token")
	}
	t.Setenv("SLG_CONTROL_TOKEN", "123456789012345678901234")
	if _, err := Load(path); err != nil {
		t.Fatal(err)
	}
}
