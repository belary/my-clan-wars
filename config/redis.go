package config

import (
	"crypto/sha256"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

type RedisConfig struct {
	Enabled        bool          `yaml:"enabled"`
	ScanEnabled    bool          `yaml:"scan_enabled"`
	Addr           string        `yaml:"-"`
	Username       string        `yaml:"-"`
	Password       string        `yaml:"-"`
	Environment    string        `yaml:"environment"`
	PoolSize       int           `yaml:"pool_size"`
	AcquireTimeout time.Duration `yaml:"acquire_timeout"`
	DialTimeout    time.Duration `yaml:"dial_timeout"`
	IOTimeout      time.Duration `yaml:"io_timeout"`
}

func (r RedisConfig) Defaults() RedisConfig {
	if r.Environment == "" {
		r.Environment = "local"
	}
	if r.PoolSize == 0 {
		r.PoolSize = 2
	}
	if r.AcquireTimeout == 0 {
		r.AcquireTimeout = 200 * time.Millisecond
	}
	if r.DialTimeout == 0 {
		r.DialTimeout = 100 * time.Millisecond
	}
	if r.IOTimeout == 0 {
		r.IOTimeout = 100 * time.Millisecond
	}
	return r
}

// ScanPrefix excludes credentials and session settings so all workers using
// the same database and environment can share the next scan position.
func (r RedisConfig) ScanPrefix(dsn string) (string, error) {
	db, err := mysql.ParseDSN(dsn)
	if err != nil || db.DBName == "" {
		return "", fmt.Errorf("Redis scan namespace requires a database in SLG_DSN")
	}
	env := r.Defaults().Environment
	if !simpleName.MatchString(env) {
		return "", fmt.Errorf("invalid redis.environment")
	}
	id := sha256.Sum256([]byte(db.Net + "\x00" + db.Addr + "\x00" + db.DBName))
	return fmt.Sprintf("my-clan-wars:%s:%x:scan:v1:", env, id[:16]), nil
}

func (r RedisConfig) validate() error {
	if r.ScanEnabled && !r.Enabled {
		return fmt.Errorf("redis.scan_enabled requires redis.enabled")
	}
	if !r.Enabled {
		return nil
	}
	r = r.Defaults()
	if !simpleName.MatchString(r.Environment) {
		return fmt.Errorf("invalid redis.environment")
	}
	if r.PoolSize < 1 || r.PoolSize > 16 {
		return fmt.Errorf("redis.pool_size must be 1..16")
	}
	if r.AcquireTimeout < time.Millisecond || r.AcquireTimeout > time.Second ||
		r.DialTimeout < time.Millisecond || r.DialTimeout > r.AcquireTimeout ||
		r.IOTimeout < time.Millisecond || r.IOTimeout > time.Second {
		return fmt.Errorf("redis timeouts must be 1ms..1s and dial_timeout must not exceed acquire_timeout")
	}
	host, port, err := net.SplitHostPort(r.Addr)
	n, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || host == "" || strings.ContainsAny(host, "@/ \t\r\n") || portErr != nil || n == 0 {
		return fmt.Errorf("SLG_REDIS_ADDR must be host:port")
	}
	if r.Username != "" && r.Password == "" {
		return fmt.Errorf("SLG_REDIS_USERNAME requires SLG_REDIS_PASSWORD")
	}
	return nil
}
