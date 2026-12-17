package config

import (
	"testing"
	"time"
)

func TestDatabaseBudget(t *testing.T) {
	c := Config{Role: "api", Database: Database{MaxOpen: 6, MaxIdle: 3}, ConnectionBudget: ConnectionBudget{Limit: 80, Reserved: 10, APIReplicas: 2, APISurge: 1, APIMax: 6, WorkerReplicas: 2, WorkerSurge: 1, WorkerMax: 12, MigrationMax: 2}}
	if c.ConnectionBudget.Total() != 66 || c.ValidateDatabase() != nil {
		t.Fatal(c)
	}
	for _, change := range []func(*Config){
		func(c *Config) { c.ConnectionBudget.Limit = 65 },
		func(c *Config) { c.ConnectionBudget.APISurge = 100 },
		func(c *Config) { c.ConnectionBudget.Reserved = 0 },
		func(c *Config) { c.Database.MaxOpen = 7 },
		func(c *Config) { c.Database.MaxIdle = 7 },
		func(c *Config) { c.Database.Timeout = -time.Second },
		func(c *Config) { c.APIConcurrency = 7 },
		func(c *Config) { c.Database.MaxLifetime = -time.Second },
	} {
		bad := c
		change(&bad)
		if bad.ValidateDatabase() == nil {
			t.Fatal("accepted invalid budget")
		}
	}
	if (Config{}).ValidateDatabase() != nil {
		t.Fatal("development defaults")
	}
	c.Role = "worker"
	c.Database.MaxOpen = 6
	if c.ValidateWorker() == nil {
		t.Fatal("worker concurrency exceeded pool")
	}
}
