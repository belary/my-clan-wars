package config

import (
	"fmt"
	"gopkg.in/yaml.v3"
	"net"
	"os"
	"strings"
	"time"
)

type Config struct {
	CityActors       bool             `yaml:"city_actors"`
	ActorFencing     bool             `yaml:"actor_fencing"`
	HealthAddr       string           `yaml:"health_addr"`
	ControlToken     string           `yaml:"-"`
	ShutdownTimeout  time.Duration    `yaml:"shutdown_timeout"`
	Database         Database         `yaml:"database"`
	ConnectionBudget ConnectionBudget `yaml:"connection_budget"`
	APIConcurrency   int              `yaml:"api_concurrency"`
	Role             string           `yaml:"role"`
	InstanceID       string           `yaml:"-"`
	MaxProcs         int              `yaml:"max_procs"`
	MemoryMiB        int              `yaml:"memory_mib"`
	AuthMode         string           `yaml:"auth_mode"`
	IdentitiesFile   string           `yaml:"-"`
	Redis            RedisConfig      `yaml:"redis"`

	WorldNoticesEnabled bool `yaml:"world_notices_enabled"`
	EncyclopediaEnabled bool `yaml:"encyclopedia_enabled"`

	Consumers          int    `yaml:"consumers"`
	Prefetch           int    `yaml:"prefetch"`
	Direct             bool   `yaml:"direct_consume"`
	Shards             int    `yaml:"shards"`
	QueueDepth         int    `yaml:"queue_depth"`
	ScanDynamic        bool   `yaml:"scan_dynamic"`
	ScanBurst          bool   `yaml:"scan_burst"`
	ScanWorkers        int    `yaml:"scan_workers"`
	ScanPage           int    `yaml:"scan_page"`
	ScanEvents         int    `yaml:"scan_events"`
	Publishers         int    `yaml:"publishers"`
	Addr               string `yaml:"addr"`
	DSN                string `yaml:"-"`
	DevToken           string `yaml:"-"`
	Worker             bool   `yaml:"worker"`
	PulsarToken        string `yaml:"-"`
	PulsarURL          string `yaml:"-"`
	PulsarTopic        string `yaml:"-"`
	PulsarSubscription string `yaml:"-"`
}

func Load(path string) (Config, error) {
	c := Config{Addr: "127.0.0.1:8081", Worker: true, AuthMode: Development}
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	d := yaml.NewDecoder(f)
	d.KnownFields(true)
	if err = d.Decode(&c); err != nil {
		return c, err
	}
	c.DSN = os.Getenv("SLG_DSN")
	c.InstanceID = os.Getenv("SLG_INSTANCE_ID")
	c.ControlToken = os.Getenv("SLG_CONTROL_TOKEN")
	if c.ShutdownTimeout == 0 {
		c.ShutdownTimeout = 10 * time.Second
	}
	if c.ShutdownTimeout < time.Millisecond || c.ShutdownTimeout > time.Minute {
		return c, fmt.Errorf("invalid shutdown_timeout")
	}
	if c.ControlToken != "" && len(c.ControlToken) < 24 {
		return c, fmt.Errorf("SLG_CONTROL_TOKEN requires at least 24 bytes")
	}
	if c.HealthAddr != "" {
		host, _, err := net.SplitHostPort(c.HealthAddr)
		if err != nil || !net.ParseIP(host).IsLoopback() {
			return c, fmt.Errorf("health_addr must use loopback IP")
		}
	}
	if c.Role == "" || c.Role == "worker" {
		c.Redis.Addr = os.Getenv("SLG_REDIS_ADDR")
		c.Redis.Username = os.Getenv("SLG_REDIS_USERNAME")
		c.Redis.Password = os.Getenv("SLG_REDIS_PASSWORD")
		c.PulsarToken = os.Getenv("SLG_PULSAR_TOKEN")
		c.PulsarURL = os.Getenv("SLG_PULSAR_URL")
		c.PulsarTopic = os.Getenv("SLG_PULSAR_TOPIC")
		c.PulsarSubscription = os.Getenv("SLG_PULSAR_SUBSCRIPTION")
	}
	c.DevToken = os.Getenv("SLG_DEV_TOKEN")
	if c.Role == "" || c.Role == "api" {
		c.IdentitiesFile = os.Getenv("SLG_TEST_IDENTITIES_FILE")
	}
	if c.PulsarSubscription == "" {
		c.PulsarSubscription = DefaultSubscription
	}
	if c.PulsarTopic == "" {
		c.PulsarTopic = "persistent://public/default/mist-city-event-v1"
	}
	if c.DSN == "" {
		return c, fmt.Errorf("SLG_DSN is required")
	}
	host, _, err := net.SplitHostPort(c.Addr)
	if err != nil {
		return c, err
	}
	ip := net.ParseIP(host)
	switch c.AuthMode {
	case Development:
		if !ip.IsLoopback() {
			return c, fmt.Errorf("development server requires a loopback listen address")
		}
	case Deployment:
		if !ip.IsLoopback() && !ip.IsPrivate() {
			return c, fmt.Errorf("deployment requires a loopback or private listen IP")
		}
	default:
		return c, fmt.Errorf("invalid auth_mode")
	}
	if strings.Contains(c.DSN, "\n") {
		return c, fmt.Errorf("invalid DSN")
	}
	if err := c.ValidateDatabase(); err != nil {
		return c, err
	}
	if c.Role == "api" || c.Role == "migrate" {
		return c, nil
	}
	return c, c.ValidateWorker()
}

const (
	Development = "development"
	Deployment  = "deployment"
)

// ValidateAction runs before opening the database or starting any listeners.
func (c Config) ValidateAction(action string, playerID int64) error {
	if c.ActorFencing && !c.CityActors {
		return fmt.Errorf("actor_fencing requires city_actors")
	}
	if c.Role != "" && (c.Role != action || c.AuthMode != Deployment || (action != "api" && action != "worker" && action != "migrate")) {
		return fmt.Errorf("deployment role must be api, worker or migrate and match -action")
	}
	if c.InstanceID != "" && (len(c.InstanceID) > 64 || !simpleName.MatchString(c.InstanceID)) {
		return fmt.Errorf("invalid SLG_INSTANCE_ID")
	}
	if c.MaxProcs < 0 || c.MaxProcs > 1024 || c.MemoryMiB < 0 || c.MemoryMiB > 1<<20 {
		return fmt.Errorf("invalid max_procs or memory_mib")
	}
	if c.AuthMode == Deployment {
		switch action {
		case "serve", "init", "init-mist":
			return fmt.Errorf("development action disabled in deployment mode")
		case "api":
			if c.IdentitiesFile == "" || c.DevToken != "" || playerID != 0 {
				return fmt.Errorf("deployment API requires SLG_TEST_IDENTITIES_FILE without SLG_DEV_TOKEN or -player-id")
			}
		}
	} else if (action == "serve" || action == "api") && (len(c.DevToken) < 24 || playerID <= 0) {
		return fmt.Errorf("development HTTP requires SLG_DEV_TOKEN (at least 24 bytes) and -player-id")
	}
	return nil
}

// A packaged binary must not fall back to the local combined server.
func (c Config) ValidateRelease() error {
	if c.AuthMode != Deployment || c.Role == "" || c.InstanceID == "" || c.MaxProcs == 0 || c.MemoryMiB == 0 {
		return fmt.Errorf("release requires deployment mode, role, SLG_INSTANCE_ID, max_procs and memory_mib")
	}
	if c.DevToken != "" {
		return fmt.Errorf("release does not accept SLG_DEV_TOKEN")
	}
	return nil
}
