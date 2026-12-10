// Package config loads config.yaml once at startup.
package config

import (
	"bytes"
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// Environment variables for secrets.
const (
	EnvRedisPassword = "REDIS_PASSWORD"
)

// Provider keys in config.yaml.
const (
	ProviderGarudaIndonesia = "garuda_indonesia"
	ProviderLionAir         = "lion_air"
	ProviderBatikAir        = "batik_air"
	ProviderAirAsia         = "airasia"
)

// Config is the whole config.yaml.
type Config struct {
	Server    ServerConfig    `yaml:"server"`
	Search    SearchConfig    `yaml:"search"`
	Cache     CacheConfig     `yaml:"cache"`
	Providers ProvidersConfig `yaml:"providers"`
}

// ms converts milliseconds to a time.Duration.
func ms(v int64) time.Duration { return time.Duration(v) * time.Millisecond }

// ServerConfig is the HTTP server config.
type ServerConfig struct {
	Addr              string `yaml:"addr"`
	ReadTimeoutMs     int64  `yaml:"read_timeout_ms"`
	WriteTimeoutMs    int64  `yaml:"write_timeout_ms"`
	ShutdownTimeoutMs int64  `yaml:"shutdown_timeout_ms"`
}

func (s ServerConfig) ReadTimeout() time.Duration     { return ms(s.ReadTimeoutMs) }
func (s ServerConfig) WriteTimeout() time.Duration    { return ms(s.WriteTimeoutMs) }
func (s ServerConfig) ShutdownTimeout() time.Duration { return ms(s.ShutdownTimeoutMs) }

// SearchConfig is the search config.
type SearchConfig struct {
	GlobalTimeoutMs int64          `yaml:"global_timeout_ms"`
	RankingWeights  RankingWeights `yaml:"ranking_weights"`
}

func (s SearchConfig) GlobalTimeout() time.Duration { return ms(s.GlobalTimeoutMs) }

// RankingWeights are the best-value score weights. They should add up to 1.
type RankingWeights struct {
	Price    float64 `yaml:"price"`
	Duration float64 `yaml:"duration"`
	Stops    float64 `yaml:"stops"`
}

// CacheConfig is the cache config.
type CacheConfig struct {
	TTLMs int64       `yaml:"ttl_ms"`
	Redis RedisConfig `yaml:"redis"`
}

func (c CacheConfig) TTL() time.Duration { return ms(c.TTLMs) }

// Enabled reports whether a Redis address is set.
func (c CacheConfig) Enabled() bool { return c.Redis.Addr != "" }

// RedisConfig is the Redis connection config.
type RedisConfig struct {
	Addr      string `yaml:"addr"`
	DB        int    `yaml:"db"`
	Protocol  int    `yaml:"protocol"`   // 2 or 3
	TimeoutMs int64  `yaml:"timeout_ms"` // per command, keep it small
	Password  string `yaml:"-"`          // from REDIS_PASSWORD
}

func (r RedisConfig) Timeout() time.Duration { return ms(r.TimeoutMs) }

// ProvidersConfig is the config of every provider.
type ProvidersConfig struct {
	GarudaIndonesia ProviderConfig `yaml:"garuda_indonesia"`
	LionAir         ProviderConfig `yaml:"lion_air"`
	BatikAir        ProviderConfig `yaml:"batik_air"`
	AirAsia         ProviderConfig `yaml:"airasia"`
}

// NamedProvider is a provider key with its config.
type NamedProvider struct {
	Name   string
	Config ProviderConfig
}

// All returns every provider in a fixed order.
func (p ProvidersConfig) All() []NamedProvider {
	return []NamedProvider{
		{ProviderGarudaIndonesia, p.GarudaIndonesia},
		{ProviderLionAir, p.LionAir},
		{ProviderBatikAir, p.BatikAir},
		{ProviderAirAsia, p.AirAsia},
	}
}

// ProviderConfig is the config of one provider.
type ProviderConfig struct {
	Enabled   bool            `yaml:"enabled"`
	BaseURL   string          `yaml:"base_url"`
	TimeoutMs int64           `yaml:"timeout_ms"` // capped by search.global_timeout_ms
	RateLimit RateLimitConfig `yaml:"rate_limit"`
	Retry     RetryConfig     `yaml:"retry"`
	UseMock   bool            `yaml:"use_mock"`
	Mock      MockConfig      `yaml:"mock"`
}

func (p ProviderConfig) Timeout() time.Duration { return ms(p.TimeoutMs) }

// RateLimitConfig caps the calls to one provider API, shared by every search.
type RateLimitConfig struct {
	RequestsPerSecond float64 `yaml:"requests_per_second"` // 0 means no limit
	Burst             int     `yaml:"burst"`               // calls allowed at once above the steady rate
}

// RetryConfig sets how a failed provider call is retried.
type RetryConfig struct {
	MaxAttempts      int   `yaml:"max_attempts"` // 1 or 0 means no retry
	InitialBackoffMs int64 `yaml:"initial_backoff_ms"`
	MaxBackoffMs     int64 `yaml:"max_backoff_ms"`
}

func (r RetryConfig) InitialBackoff() time.Duration { return ms(r.InitialBackoffMs) }
func (r RetryConfig) MaxBackoff() time.Duration     { return ms(r.MaxBackoffMs) }

// MockConfig is the mock config, used when UseMock is true.
type MockConfig struct {
	DelayMinMs int64   `yaml:"delay_min_ms"`
	DelayMaxMs int64   `yaml:"delay_max_ms"`
	FailRate   float64 `yaml:"fail_rate"` // 0..1
	Payload    string  `yaml:"payload"`   // raw JSON response body
}

func (m MockConfig) DelayMin() time.Duration { return ms(m.DelayMinMs) }
func (m MockConfig) DelayMax() time.Duration { return ms(m.DelayMaxMs) }

// Load reads the config file at path.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: read %s: %w", path, err)
	}
	return Parse(raw)
}

// Parse decodes a config document. Values are not validated.
func Parse(raw []byte) (*Config, error) {
	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true) // a typo in a key is an error
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("config: decode: %w", err)
	}

	cfg.Cache.Redis.Password = os.Getenv(EnvRedisPassword)
	return &cfg, nil
}
