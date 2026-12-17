package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseConfig(t *testing.T) {
	t.Setenv("SLG_DSN", "root@tcp(127.0.0.1:13316)/slg_test_config")
	t.Setenv("SLG_DEV_TOKEN", "")
	t.Setenv("SLG_TEST_IDENTITIES_FILE", "api-only")
	t.Setenv("SLG_INSTANCE_ID", "office-a.1")
	t.Setenv("SLG_PULSAR_URL", "pulsar://127.0.0.1:6650")
	t.Setenv("SLG_PULSAR_TOKEN", "worker-only")
	path := filepath.Join(t.TempDir(), "config.yaml")
	for _, role := range []string{"api", "worker", "migrate"} {
		data, readErr := os.ReadFile("../deploy/" + role + ".yaml")
		if readErr != nil {
			t.Fatal(readErr)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		c, err := Load(path)
		if err != nil || c.ValidateRelease() != nil || c.ValidateAction(role, 0) != nil {
			t.Fatalf("bad %s config: %v", role, err)
		}
		if (c.PulsarToken != "") != (role == "worker") || (c.IdentitiesFile != "") != (role == "api") {
			t.Fatal("wrong credentials for role", role)
		}
		for _, action := range []string{"api", "worker", "migrate", "serve", "init", "init-mist", "gold-enable-grants"} {
			if action != role && c.ValidateAction(action, 0) == nil {
				t.Fatal(role, action)
			}
		}
		for _, change := range []func(*Config){
			func(x *Config) { x.AuthMode = Development },
			func(x *Config) { x.Role = "" },
			func(x *Config) { x.MaxProcs = 0 },
			func(x *Config) { x.MemoryMiB = -1 },
			func(x *Config) { x.MemoryMiB = 0 },
			func(x *Config) { x.DevToken = "dev" },
			func(x *Config) { x.InstanceID = "" },
			func(x *Config) { x.InstanceID = "test\nrole=api" },
			func(x *Config) { x.InstanceID = strings.Repeat("x", 65) },
		} {
			invalid := c
			change(&invalid)
			if invalid.ValidateRelease() == nil && invalid.ValidateAction(role, 0) == nil {
				t.Fatal("unsafe configuration", role)
			}
		}
	}
}
