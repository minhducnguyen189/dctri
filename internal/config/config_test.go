package config

import (
	"log/slog"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/auth"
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
		cfg.RuntimeSocket != "" || cfg.LogLevel != slog.LevelInfo || cfg.CookieSecure != auth.SecureAuto ||
		cfg.ScanTimeout != 15*time.Minute || cfg.ContainerID != "" || cfg.Timezone.String() != "UTC" {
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
		"DCTRI_COOKIE_SECURE":  "true",
		"DCTRI_SCAN_TIMEOUT":   "1h30m",
		"DCTRI_CONTAINER_ID":   "A1B2C3D4E5F6",
		"TZ":                   "Europe/Berlin",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != "127.0.0.1:9090" || cfg.DataDir != "/tmp/d" || cfg.TrivyCacheDir != "/tmp/c" ||
		cfg.RuntimeSocket != "/run/podman/podman.sock" || cfg.LogLevel != slog.LevelDebug || cfg.CookieSecure != auth.SecureAlways ||
		cfg.ScanTimeout != 90*time.Minute || cfg.ContainerID != "a1b2c3d4e5f6" ||
		cfg.Timezone.String() != "Europe/Berlin" {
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
		"bad cookie secure": {"DCTRI_COOKIE_SECURE": "yes"},
		"bad scan timeout":  {"DCTRI_SCAN_TIMEOUT": "15"},
		"zero scan timeout": {"DCTRI_SCAN_TIMEOUT": "0s"},
		"negative timeout":  {"DCTRI_SCAN_TIMEOUT": "-5m"},
		"bad container id":  {"DCTRI_CONTAINER_ID": "dctri"},
		"unknown timezone":  {"TZ": "Europe/Berln"},
		"Local timezone":    {"TZ": "Local"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := load(env(m)); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestHealthURL(t *testing.T) {
	for addr, want := range map[string]string{
		":8080":             "http://127.0.0.1:8080/api/health",
		"0.0.0.0:8080":      "http://127.0.0.1:8080/api/health",
		"[::]:8080":         "http://127.0.0.1:8080/api/health",
		"192.168.1.10:8080": "http://192.168.1.10:8080/api/health",
		"[fd00::1]:8080":    "http://[fd00::1]:8080/api/health",
		"localhost:8080":    "http://localhost:8080/api/health",
	} {
		if got := (Config{Addr: addr}).HealthURL(); got != want {
			t.Errorf("%s: HealthURL = %q, want %q", addr, got, want)
		}
	}
}

func TestLoad_UpdateCheck(t *testing.T) {
	for v, want := range map[string]bool{"": true, "true": true, "FALSE": false} {
		if cfg, err := load(env(map[string]string{"DCTRI_UPDATE_CHECK": v})); err != nil || cfg.UpdateCheck != want {
			t.Errorf("%q: UpdateCheck = %v, err = %v", v, cfg.UpdateCheck, err)
		}
	}
	if _, err := load(env(map[string]string{"DCTRI_UPDATE_CHECK": "daily"})); err == nil {
		t.Error("daily: want an error")
	}
}
