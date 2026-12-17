package config

import (
	"fmt"
	"time"
)

type Database struct {
	MaxOpen     int           `yaml:"max_open"`
	MaxIdle     int           `yaml:"max_idle"`
	MaxLifetime time.Duration `yaml:"max_lifetime"`
	MaxIdleTime time.Duration `yaml:"max_idle_time"`
	Timeout     time.Duration `yaml:"timeout"`
}

func (d Database) Defaults() Database {
	if d.MaxOpen == 0 {
		d.MaxOpen = 12
		d.MaxIdle = 12
	}
	if d.MaxLifetime == 0 {
		d.MaxLifetime = 3 * time.Minute
	}
	if d.MaxIdleTime == 0 {
		d.MaxIdleTime = time.Minute
	}
	if d.Timeout == 0 {
		d.Timeout = 15 * time.Second
	}
	return d
}
func (d Database) Validate() error {
	d = d.Defaults()
	if d.MaxOpen < 1 || d.MaxOpen > 1000 || d.MaxIdle < 0 || d.MaxIdle > d.MaxOpen || d.MaxLifetime < time.Second || d.MaxLifetime > 24*time.Hour || d.MaxIdleTime < time.Second || d.MaxIdleTime > d.MaxLifetime || d.Timeout < time.Millisecond || d.Timeout > time.Hour {
		return fmt.Errorf("invalid database pool limits or timeout")
	}
	return nil
}

type ConnectionBudget struct {
	Limit          int `yaml:"limit"`
	Reserved       int `yaml:"reserved"`
	APIReplicas    int `yaml:"api_replicas"`
	APISurge       int `yaml:"api_surge"`
	APIMax         int `yaml:"api_max"`
	WorkerReplicas int `yaml:"worker_replicas"`
	WorkerSurge    int `yaml:"worker_surge"`
	WorkerMax      int `yaml:"worker_max"`
	MigrationMax   int `yaml:"migration_max"`
}

func (b ConnectionBudget) Total() int {
	return (b.APIReplicas+b.APISurge)*b.APIMax + (b.WorkerReplicas+b.WorkerSurge)*b.WorkerMax + b.MigrationMax + b.Reserved
}
func (c Config) ValidateDatabase() error {
	if err := c.Database.Validate(); err != nil {
		return err
	}
	if c.APIConcurrency < 0 || c.APIConcurrency > c.Database.Defaults().MaxOpen {
		return fmt.Errorf("api_concurrency exceeds pool budget")
	}
	b := c.ConnectionBudget
	if b.Limit == 0 && c.Role == "" {
		return nil
	}
	for _, v := range []int{b.Limit, b.Reserved, b.APIReplicas, b.APISurge, b.APIMax, b.WorkerReplicas, b.WorkerSurge, b.WorkerMax, b.MigrationMax} {
		if v < 0 || v > 10000 {
			return fmt.Errorf("invalid connection_budget")
		}
	}
	if b.Limit == 0 || b.Reserved == 0 || b.APIMax == 0 || b.WorkerMax == 0 || b.MigrationMax == 0 || b.Total() > b.Limit {
		return fmt.Errorf("connection_budget exceeds limit or lacks reserves")
	}
	expected := map[string]int{"api": b.APIMax, "worker": b.WorkerMax, "migrate": b.MigrationMax}[c.Role]
	if expected != c.Database.Defaults().MaxOpen {
		return fmt.Errorf("database.max_open must match connection_budget role")
	}
	return nil
}
