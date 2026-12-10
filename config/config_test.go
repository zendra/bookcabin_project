package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func loadDefault(t *testing.T) *Config {
	t.Helper()
	cfg, err := Load("config.yaml")
	if err != nil {
		t.Fatalf("default config.yaml must load: %v", err)
	}
	return cfg
}

func TestLoad_DefaultConfig(t *testing.T) {
	cfg := loadDefault(t)

	if cfg.Cache.Enabled() {
		t.Error("default config must run without Redis (empty cache.redis.addr)")
	}
	for _, p := range cfg.Providers.All() {
		if !p.Config.Enabled || !p.Config.UseMock {
			t.Errorf("%s: want enabled mock provider by default", p.Name)
		}
	}

	// Delays and failure rates from the brief.
	want := map[string]MockConfig{
		ProviderGarudaIndonesia: {DelayMinMs: 50, DelayMaxMs: 100, FailRate: 0},
		ProviderLionAir:         {DelayMinMs: 100, DelayMaxMs: 200, FailRate: 0},
		ProviderBatikAir:        {DelayMinMs: 200, DelayMaxMs: 400, FailRate: 0},
		ProviderAirAsia:         {DelayMinMs: 50, DelayMaxMs: 150, FailRate: 0.1},
	}
	for _, p := range cfg.Providers.All() {
		got, w := p.Config.Mock, want[p.Name]
		if got.DelayMinMs != w.DelayMinMs || got.DelayMaxMs != w.DelayMaxMs || got.FailRate != w.FailRate {
			t.Errorf("%s mock = {%d %d %g}, want {%d %d %g}",
				p.Name, got.DelayMinMs, got.DelayMaxMs, got.FailRate, w.DelayMinMs, w.DelayMaxMs, w.FailRate)
		}
	}

	// Rate limit and retry: the same defaults for every provider.
	wantLimit := RateLimitConfig{RequestsPerSecond: 10, Burst: 5}
	wantRetry := RetryConfig{MaxAttempts: 3, InitialBackoffMs: 50, MaxBackoffMs: 200}
	for _, p := range cfg.Providers.All() {
		if p.Config.RateLimit != wantLimit || p.Config.Retry != wantRetry {
			t.Errorf("%s rate_limit = %+v, retry = %+v; want %+v, %+v", p.Name, p.Config.RateLimit, p.Config.Retry, wantLimit, wantRetry)
		}
	}
}

// The mock payloads in config.yaml start with the flights of sample_response/, unchanged.
// The return flights for round-trip searches come after them.
func TestDefaultConfig_PayloadsStartWithSamples(t *testing.T) {
	cfg := loadDefault(t)
	files := map[string]string{
		ProviderGarudaIndonesia: "garuda_indonesia_search_response.json",
		ProviderLionAir:         "lion_air_search_response.json",
		ProviderBatikAir:        "batik_air_search_response.json",
		ProviderAirAsia:         "airasia_search_response.json",
	}
	for _, p := range cfg.Providers.All() {
		sample, err := os.ReadFile(filepath.Join("..", "sample_response", files[p.Name]))
		if err != nil {
			t.Fatal(err)
		}
		sampleFlights := flightList(t, sample)
		configFlights := flightList(t, []byte(p.Config.Mock.Payload))
		if len(sampleFlights) == 0 || len(configFlights) < len(sampleFlights) {
			t.Errorf("%s: config has %d flights, sample has %d", p.Name, len(configFlights), len(sampleFlights))
			continue
		}
		for i := range sampleFlights {
			if compact(t, sampleFlights[i]) != compact(t, configFlights[i]) {
				t.Errorf("%s: config flight %d differs from sample_response/%s", p.Name, i+1, files[p.Name])
			}
		}
	}
}

// flightList returns the flights of a provider response, whatever the provider calls the list.
func flightList(t *testing.T, payload []byte) []json.RawMessage {
	t.Helper()
	var doc struct {
		Flights []json.RawMessage `json:"flights"` // Garuda Indonesia, AirAsia
		Results []json.RawMessage `json:"results"` // Batik Air
		Data    struct {
			AvailableFlights []json.RawMessage `json:"available_flights"` // Lion Air
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &doc); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	list := append(doc.Flights, doc.Results...)
	return append(list, doc.Data.AvailableFlights...)
}

func compact(t *testing.T, b []byte) string {
	t.Helper()
	var buf bytes.Buffer
	if err := json.Compact(&buf, b); err != nil {
		t.Fatalf("compact: %v", err)
	}
	return buf.String()
}

func TestParse_UnknownKeyIsError(t *testing.T) {
	raw, err := os.ReadFile("config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte("  read_timeout_ms:"), []byte("  read_timeuot_ms:"), 1)
	if _, err := Parse(raw); err == nil || !strings.Contains(err.Error(), "read_timeuot_ms") {
		t.Fatalf("want unknown-field error, got: %v", err)
	}
}

func TestParse_RedisPasswordFromEnv(t *testing.T) {
	t.Setenv(EnvRedisPassword, "s3cret")
	cfg := loadDefault(t)
	if cfg.Cache.Redis.Password != "s3cret" {
		t.Errorf("password = %q, want from env", cfg.Cache.Redis.Password)
	}
}

func TestLoad_MissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.yaml")); err == nil {
		t.Fatal("want error for missing file")
	}
}

// Durations are integers in milliseconds; a Go duration string like "5s" is rejected.
func TestParse_DurationStringIsError(t *testing.T) {
	raw, err := os.ReadFile("config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	raw = regexp.MustCompile(`(?m)^  read_timeout_ms: \d+`).ReplaceAll(raw, []byte("  read_timeout_ms: 5s"))
	if _, err := Parse(raw); err == nil || !strings.Contains(err.Error(), "5s") {
		t.Fatalf("want a type error for a duration string, got: %v", err)
	}
}

func TestDurationAccessors(t *testing.T) {
	c := Config{
		Server: ServerConfig{ReadTimeoutMs: 5000, WriteTimeoutMs: 10000, ShutdownTimeoutMs: 1500},
		Search: SearchConfig{GlobalTimeoutMs: 2000},
		Cache:  CacheConfig{TTLMs: 120000},
	}
	p := ProviderConfig{
		TimeoutMs: 800,
		Retry:     RetryConfig{InitialBackoffMs: 50, MaxBackoffMs: 200},
		Mock:      MockConfig{DelayMinMs: 50, DelayMaxMs: 150},
	}

	checks := []struct {
		name      string
		got, want time.Duration
	}{
		{"server.read_timeout_ms", c.Server.ReadTimeout(), 5 * time.Second},
		{"server.write_timeout_ms", c.Server.WriteTimeout(), 10 * time.Second},
		{"server.shutdown_timeout_ms", c.Server.ShutdownTimeout(), 1500 * time.Millisecond},
		{"search.global_timeout_ms", c.Search.GlobalTimeout(), 2 * time.Second},
		{"cache.ttl_ms", c.Cache.TTL(), 2 * time.Minute},
		{"provider.timeout_ms", p.Timeout(), 800 * time.Millisecond},
		{"provider.retry.initial_backoff_ms", p.Retry.InitialBackoff(), 50 * time.Millisecond},
		{"provider.retry.max_backoff_ms", p.Retry.MaxBackoff(), 200 * time.Millisecond},
		{"provider.mock.delay_min_ms", p.Mock.DelayMin(), 50 * time.Millisecond},
		{"provider.mock.delay_max_ms", p.Mock.DelayMax(), 150 * time.Millisecond},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %s, want %s", c.name, c.got, c.want)
		}
	}
}
