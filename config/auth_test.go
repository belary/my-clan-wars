package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAuthConfig(t *testing.T) {
	t.Setenv("SLG_DSN", "root@tcp(127.0.0.1:13316)/slg_test_config")
	t.Setenv("SLG_DEV_TOKEN", "")
	t.Setenv("SLG_TEST_IDENTITIES_FILE", "")
	path := filepath.Join(t.TempDir(), "config.yaml")
	for _, tc := range []struct {
		yaml string
		ok   bool
	}{
		{"{}", true}, {"addr: '0.0.0.0:8081'", false}, {"addr: '10.1.1.5:8081'", false},
		{"auth_mode: typo", false}, {"auth_mode: deployment\naddr: '10.1.1.5:8081'", true},
		{"auth_mode: deployment\naddr: '[::1]:8081'", true},
		{"auth_mode: deployment\naddr: ':8081'", false}, {"auth_mode: deployment\naddr: 'example.org:80'", false},
		{"auth_mode: deployment\naddr: '203.0.113.1:8081'", false},
	} {
		if err := os.WriteFile(path, []byte(tc.yaml), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(path)
		if (err == nil) != tc.ok {
			t.Fatalf("%s: %v", tc.yaml, err)
		}
		if err != nil {
			continue
		}
		if cfg.AuthMode == Development {
			cfg.DevToken = "123456789012345678901234"
			if cfg.ValidateAction("serve", 1) != nil || cfg.ValidateAction("api", 0) == nil {
				t.Fatal("dev player")
			}
			cfg.DevToken = "short"
			if cfg.ValidateAction("serve", 1) == nil {
				t.Fatal("short dev token")
			}
			continue
		}
		if cfg.ValidateAction("api", 0) == nil || cfg.ValidateAction("worker", 0) != nil {
			t.Fatal("missing file")
		}
		cfg.IdentitiesFile = "test"
		if cfg.ValidateAction("api", 0) != nil || cfg.ValidateAction("api", 2) == nil {
			t.Fatal("fixed player")
		}
		for _, action := range []string{"init", "init-mist", "serve"} {
			if cfg.ValidateAction(action, 0) == nil {
				t.Fatal(action)
			}
		}
		cfg.DevToken = "123456789012345678901234"
		if cfg.ValidateAction("api", 0) == nil {
			t.Fatal("mixed credentials")
		}
	}
}
