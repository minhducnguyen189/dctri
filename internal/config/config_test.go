package config

import (
	"log/slog"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoad_Defaults(t *testing.T) {
	cfg, err := load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != ":8080" || cfg.DataDir != "/data" || cfg.TrivyCacheDir != "/cache/trivy" ||
		cfg.RuntimeSocket != "/var/run/docker.sock" || cfg.LogLevel != slog.LevelInfo {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if got := cfg.DBPath(); got != "/data/dctri.db" {
		t.Errorf("DBPath = %q", got)
	}
	if got := cfg.HealthURL(); got != "http://127.0.0.1:8080/api/health" {
		t.Errorf("HealthURL = %q", got)
	}
}

func TestLoad_Overrides(t *testing.T) {
	cfg, err := load(env(map[string]string{
		"DCTRI_ADDR":           "127.0.0.1:9090",
		"DCTRI_DATA_DIR":       "/tmp/d",
		"TRIVY_CACHE_DIR":      "/tmp/c",
		"DCTRI_RUNTIME_SOCKET": "/run/podman/podman.sock",
		"DCTRI_LOG_LEVEL":      "debug",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != "127.0.0.1:9090" || cfg.DataDir != "/tmp/d" || cfg.TrivyCacheDir != "/tmp/c" ||
		cfg.RuntimeSocket != "/run/podman/podman.sock" || cfg.LogLevel != slog.LevelDebug {
		t.Fatalf("overrides not applied: %+v", cfg)
	}
	if got := cfg.HealthURL(); got != "http://127.0.0.1:9090/api/health" {
		t.Errorf("HealthURL = %q", got)
	}
}

func TestLoad_InvalidValues(t *testing.T) {
	for name, m := range map[string]map[string]string{
		"addr without port": {"DCTRI_ADDR": "localhost"},
		"bad log level":     {"DCTRI_LOG_LEVEL": "loud"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := load(env(m)); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
