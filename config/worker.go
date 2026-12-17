package config

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
)

const DefaultSubscription = "mist-city-worker-v1"

var persistentTopic = regexp.MustCompile(`^persistent://[A-Za-z0-9_-][A-Za-z0-9_.-]*/[A-Za-z0-9_-][A-Za-z0-9_.-]*/[A-Za-z0-9_-][A-Za-z0-9_.-]*$`)
var simpleName = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]*$`)

func (c Config) WorkerDefaults() Config {
	setDefault := func(field *int, value int) {
		if *field == 0 {
			*field = value
		}
	}
	setDefault(&c.Publishers, 1)
	setDefault(&c.Consumers, 4)
	setDefault(&c.Prefetch, 64)
	setDefault(&c.Shards, 32)
	setDefault(&c.QueueDepth, 8)
	setDefault(&c.ScanWorkers, 2)
	setDefault(&c.ScanPage, 64)
	setDefault(&c.ScanEvents, 64)
	return c
}

func (c Config) ValidateWorker() error {
	if err := c.Redis.validate(); err != nil {
		return err
	}
	if c.Redis.ScanEnabled {
		if _, err := c.Redis.ScanPrefix(c.DSN); err != nil {
			return err
		}
	}
	c = c.WorkerDefaults()
	if c.Consumers < 1 || c.Consumers > 8 || c.Prefetch < 1 || c.Prefetch > 1024 || c.Shards < 1 || c.Shards > 64 || c.QueueDepth < 1 || c.QueueDepth > 64 {
		return fmt.Errorf("invalid consumer, prefetch or shard limits")
	}
	if c.ScanWorkers < 1 || c.ScanWorkers > 8 || c.ScanPage < 1 || c.ScanPage > 1024 || c.ScanEvents < 1 || c.ScanEvents > 64 {
		return fmt.Errorf("invalid scan limits")
	}
	if c.Publishers < 0 || c.Publishers > 4 {
		return fmt.Errorf("publishers must be 0..4")
	}
	// Reserve one connection for the legacy scan and one for other requests.
	if c.Publishers+c.Consumers+c.ScanWorkers+2 > c.Database.Defaults().MaxOpen {
		return fmt.Errorf("worker concurrency exceeds pool budget")
	}
	if c.PulsarURL == "" {
		return nil
	}
	u, err := url.Parse(c.PulsarURL)
	if err != nil || (u.Scheme != "pulsar" && u.Scheme != "pulsar+ssl") || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("invalid SLG_PULSAR_URL")
	}
	if u.Port() != "" {
		if port, err := strconv.ParseUint(u.Port(), 10, 16); err != nil || port == 0 {
			return fmt.Errorf("invalid Pulsar port")
		}
	}
	if !persistentTopic.MatchString(c.PulsarTopic) {
		return fmt.Errorf("expected persistent://tenant/namespace/topic in SLG_PULSAR_TOPIC")
	}
	if !simpleName.MatchString(c.PulsarSubscription) {
		return fmt.Errorf("invalid SLG_PULSAR_SUBSCRIPTION")
	}
	return nil
}
