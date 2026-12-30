// Package config loads runtime settings from environment variables.
package config

import (
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/selfid"
)

// Config holds every setting the server needs at startup.
type Config struct {
	Addr          string                // DCTRI_ADDR, listen address
	DataDir       string                // DCTRI_DATA_DIR, holds the SQLite database
	TrivyCacheDir string                // TRIVY_CACHE_DIR, Trivy DB and cache
	RuntimeSocket string                // DCTRI_RUNTIME_SOCKET, Docker-compatible API socket; "" = auto-detect
	LogLevel      slog.Level            // DCTRI_LOG_LEVEL: debug | info | warn | error
	CookieSecure  auth.CookieSecureMode // DCTRI_COOKIE_SECURE: auto | true | false
	ScanTimeout   time.Duration         // DCTRI_SCAN_TIMEOUT, limit for one scan job, DB update included
	ContainerID   string                // DCTRI_CONTAINER_ID, dctri's own container; "" = auto-detect (internal/selfid)
	Timezone      *time.Location        // TZ, the timezone scan schedules run in; default UTC
	UpdateCheck   bool                  // DCTRI_UPDATE_CHECK, look for new dctri releases; default true
}

// Defaults used when an environment variable is unset or empty.
const (
	DefaultAddr          = ":8080"
	DefaultDataDir       = "/data"
	DefaultTrivyCacheDir = "/cache/trivy"
	DefaultScanTimeout   = 15 * time.Minute
)

// Load reads the configuration from the environment.
func Load() (Config, error) {
	return load(os.Getenv)
}

func load(getenv func(string) string) (Config, error) {
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}

	cfg := Config{
		Addr:          get("DCTRI_ADDR", DefaultAddr),
		DataDir:       get("DCTRI_DATA_DIR", DefaultDataDir),
		TrivyCacheDir: get("TRIVY_CACHE_DIR", DefaultTrivyCacheDir),
		RuntimeSocket: get("DCTRI_RUNTIME_SOCKET", ""), // unset: engine auto-detects
	}

	if _, _, err := net.SplitHostPort(cfg.Addr); err != nil {
		return Config{}, fmt.Errorf("DCTRI_ADDR %q: %w", cfg.Addr, err)
	}
	if err := cfg.LogLevel.UnmarshalText([]byte(get("DCTRI_LOG_LEVEL", "info"))); err != nil {
		return Config{}, fmt.Errorf("DCTRI_LOG_LEVEL: %w", err)
	}
	mode, err := auth.ParseCookieSecureMode(get("DCTRI_COOKIE_SECURE", string(auth.SecureAuto)))
	if err != nil {
		return Config{}, fmt.Errorf("DCTRI_COOKIE_SECURE: %w", err)
	}
	cfg.CookieSecure = mode
	if v := get("DCTRI_SCAN_TIMEOUT", ""); v == "" {
		cfg.ScanTimeout = DefaultScanTimeout
	} else if cfg.ScanTimeout, err = time.ParseDuration(v); err != nil || cfg.ScanTimeout <= 0 {
		return Config{}, fmt.Errorf("DCTRI_SCAN_TIMEOUT %q: want a positive duration such as 15m or 1h", v)
	}
	cfg.ContainerID = strings.ToLower(get("DCTRI_CONTAINER_ID", ""))
	if cfg.ContainerID != "" && !selfid.IsID(cfg.ContainerID) {
		return Config{}, fmt.Errorf("DCTRI_CONTAINER_ID %q: want the container ID (12 to 64 hex characters)", cfg.ContainerID)
	}
	switch v := strings.ToLower(get("DCTRI_UPDATE_CHECK", "true")); v {
	case "true", "false":
		cfg.UpdateCheck = v == "true"
	default:
		return Config{}, fmt.Errorf("DCTRI_UPDATE_CHECK %q: want true or false", v)
	}
	// Not time.Local: Go silently uses UTC when TZ names no known timezone.
	tz := get("TZ", "UTC")
	if cfg.Timezone, err = time.LoadLocation(tz); err != nil || tz == "Local" {
		return Config{}, fmt.Errorf("TZ %q: want an IANA timezone such as Europe/Berlin", tz)
	}
	return cfg, nil
}

// DBPath is the SQLite database file inside DataDir.
func (c Config) DBPath() string {
	return filepath.Join(c.DataDir, "dctri.db")
}

// HealthURL is the local URL the healthcheck subcommand calls.
func (c Config) HealthURL() string {
	host, port, _ := net.SplitHostPort(c.Addr)
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1" // listening on every address
	}
	return "http://" + net.JoinHostPort(host, port) + "/api/health"
}
