package config

import (
	"path/filepath"
	"testing"
)

func TestLoadAppliesUpstreamDefaults(t *testing.T) {
	cfg, err := LoadFile(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if cfg.Upstream.TimeoutSeconds != DefaultUpstreamTimeoutSeconds {
		t.Fatalf("timeout seconds = %d", cfg.Upstream.TimeoutSeconds)
	}
	if cfg.Upstream.UserAgent != DefaultUpstreamUserAgent {
		t.Fatalf("user agent = %q", cfg.Upstream.UserAgent)
	}
	if !cfg.Pricing.Enabled || cfg.Pricing.RemoteURL != DefaultPricingRemoteURL {
		t.Fatalf("pricing = %#v", cfg.Pricing)
	}
}

func TestUpstreamConfigWithDefaultsKeepsCustomUserAgent(t *testing.T) {
	cfg := UpstreamConfig{
		TimeoutSeconds: 0,
		UserAgent:      "custom-agent",
	}.WithDefaults()
	if cfg.TimeoutSeconds != DefaultUpstreamTimeoutSeconds {
		t.Fatalf("timeout seconds = %d", cfg.TimeoutSeconds)
	}
	if cfg.UserAgent != "custom-agent" {
		t.Fatalf("user agent = %q", cfg.UserAgent)
	}
}

func TestGatewayConfigWithDefaults(t *testing.T) {
	cfg := GatewayConfig{}.WithDefaults()
	if cfg.TempPauseSeconds != DefaultGatewayTempPauseSeconds {
		t.Fatalf("temp pause = %d", cfg.TempPauseSeconds)
	}
	if cfg.ForwardTimeoutSeconds != DefaultGatewayForwardTimeoutSeconds {
		t.Fatalf("forward timeout = %d", cfg.ForwardTimeoutSeconds)
	}
	if cfg.RouteBatchConcurrency != DefaultGatewayRouteBatchConcurrency {
		t.Fatalf("batch concurrency = %d", cfg.RouteBatchConcurrency)
	}
	if got := cfg.FirstTokenMaxTimeout().Seconds(); got != DefaultGatewayFirstTokenMaxTimeoutSeconds {
		t.Fatalf("first token max timeout = %v", got)
	}
	if got := (GatewayConfig{FirstTokenMaxTimeoutSeconds: 999}).FirstTokenMaxTimeout().Seconds(); got != 300 {
		t.Fatalf("first token max timeout should clamp to 300, got %v", got)
	}
	custom := GatewayConfig{RouteBatchConcurrency: 16, ForwardTimeoutSeconds: 120}.WithDefaults()
	if custom.RouteBatchConcurrency != 16 || custom.ForwardTimeoutSeconds != 120 {
		t.Fatalf("custom = %#v", custom)
	}
	if custom.ModelsCacheTTLSeconds != DefaultGatewayModelsCacheTTLSeconds {
		t.Fatalf("models cache ttl = %d", custom.ModelsCacheTTLSeconds)
	}
}

func TestServerShutdownTimeoutDefaultAndEnv(t *testing.T) {
	cfg, err := LoadFile(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if got := cfg.Server.ShutdownTimeout(); got.Seconds() != DefaultServerShutdownTimeoutSeconds {
		t.Fatalf("default shutdown timeout = %v, want %ds", got, DefaultServerShutdownTimeoutSeconds)
	}
	if got := (ServerConfig{}).ShutdownTimeout(); got.Seconds() != DefaultServerShutdownTimeoutSeconds {
		t.Fatalf("zero-value shutdown timeout = %v, want %ds", got, DefaultServerShutdownTimeoutSeconds)
	}

	t.Setenv("SERVER_SHUTDOWN_TIMEOUT_SECONDS", "120")
	envCfg, err := Load(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := envCfg.Server.ShutdownTimeout(); got.Seconds() != 120 {
		t.Fatalf("env shutdown timeout = %v, want 120s", got)
	}
}
