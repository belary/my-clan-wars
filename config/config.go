package config

import (
	"fmt"
	"gopkg.in/yaml.v3"
	"net"
	"os"
	"strings"
)

type Config struct {
	Redis RedisConfig `yaml:"redis"`

	Consumers          int    `yaml:"consumers"`
	Prefetch           int    `yaml:"prefetch"`
	Direct             bool   `yaml:"direct_consume"`
	Shards             int    `yaml:"shards"`
	QueueDepth         int    `yaml:"queue_depth"`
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
	c := Config{Addr: "127.0.0.1:8081", Worker: true}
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
	c.Redis.Addr = os.Getenv("SLG_REDIS_ADDR")
	c.Redis.Username = os.Getenv("SLG_REDIS_USERNAME")
	c.Redis.Password = os.Getenv("SLG_REDIS_PASSWORD")
	c.DevToken = os.Getenv("SLG_DEV_TOKEN")
	c.PulsarToken = os.Getenv("SLG_PULSAR_TOKEN")
	c.PulsarURL = os.Getenv("SLG_PULSAR_URL")
	c.PulsarTopic = os.Getenv("SLG_PULSAR_TOPIC")
	c.PulsarSubscription = os.Getenv("SLG_PULSAR_SUBSCRIPTION")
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
	if ip == nil || !ip.IsLoopback() {
		return c, fmt.Errorf("development server requires a loopback listen address")
	}
	if strings.Contains(c.DSN, "\n") {
		return c, fmt.Errorf("invalid DSN")
	}
	return c, c.ValidateWorker()
}
