// Command dctri is the dctri server.
//
// Usage:
//
//	dctri [serve]     start the HTTP server (default)
//	dctri self-update replace the dctri container (started by dctri itself)
//	dctri healthcheck exit 0 if the local server's /api/health returns 200
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // zone names for TZ, whatever the base image holds

	"github.com/minhducnguyen189/dctri/internal/config"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/selfid"
	"github.com/minhducnguyen189/dctri/internal/selfupdate"
	"github.com/minhducnguyen189/dctri/internal/version"
)

const (
	shutdownTimeout    = 10 * time.Second
	healthcheckTimeout = 4 * time.Second
	cleanupInterval    = time.Hour
)

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "dctri:", err)
		os.Exit(2)
	}

	switch cmd {
	case "serve":
		logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
		slog.SetDefault(logger)
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		if err := serve(ctx, cfg, logger); err != nil {
			logger.Error("dctri stopped", "err", err)
			os.Exit(1)
		}
	case selfupdate.Command:
		logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		rt := engine.New(cfg.RuntimeSocket)
		defer rt.Close()
		if err := selfupdate.NewHelper(rt, selfupdate.NewStore(cfg.DataDir), cfg.DBPath(), logger).Run(ctx); err != nil {
			logger.Error("update helper stopped", "err", err)
			os.Exit(1)
		}
	case "healthcheck":
		os.Exit(healthcheck(cfg.HealthURL(), healthcheckTimeout, os.Stderr))
	case "version", "--version":
		fmt.Println(version.Version)
	default:
		fmt.Fprintf(os.Stderr, "dctri: unknown command %q (want serve, healthcheck or version)\n", cmd)
		os.Exit(2)
	}
}

func serve(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	logger.Info("starting dctri", "version", version.Version, "addr", cfg.Addr, "data_dir", cfg.DataDir, "timezone", cfg.Timezone.String())

	if err := os.MkdirAll(cfg.TrivyCacheDir, 0o750); err != nil {
		return fmt.Errorf("create trivy cache dir %s: %w", cfg.TrivyCacheDir, err)
	}
	sup := newSupervisor(ctx, cfg, logger)
	if err := sup.start(); err != nil {
		return err
	}

	srv := &http.Server{Addr: cfg.Addr, Handler: sup.gate, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 2 * time.Minute}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()

	var failed error
	select {
	case err := <-errc:
		failed = fmt.Errorf("listen on %s: %w", cfg.Addr, err)
	case failed = <-sup.fatal:
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		failed = errors.Join(failed, fmt.Errorf("shutdown: %w", err))
	}
	return errors.Join(failed, sup.shutdown(shutdownCtx))
}

// socketSetting describes DCTRI_RUNTIME_SOCKET for logs.
func socketSetting(path string) string {
	if path == "" {
		return "auto-detect"
	}
	return path
}

type expiredSessionDeleter interface {
	DeleteExpired(ctx context.Context) (int64, error)
}

type loginPruner interface {
	Prune(ctx context.Context) (int64, error)
}

// cleanupLoop deletes expired sessions and stale login failures and lockouts,
// once at startup and then every interval, until ctx is cancelled.
func cleanupLoop(ctx context.Context, interval time.Duration, logger *slog.Logger, s expiredSessionDeleter, l loginPruner) {
	run := func() {
		if n, err := s.DeleteExpired(ctx); err != nil {
			logger.Warn("cleanup: expired sessions", "err", err)
		} else {
			logger.Debug("cleanup: expired sessions", "deleted", n)
		}
		if n, err := l.Prune(ctx); err != nil {
			logger.Warn("cleanup: login limits", "err", err)
		} else {
			logger.Debug("cleanup: login limits", "deleted", n)
		}
	}
	run()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}

// healthcheck returns the process exit code: 0 when url answers 200.
func healthcheck(url string, timeout time.Duration, stderr io.Writer) int {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(url)
	if err != nil {
		fmt.Fprintln(stderr, "healthcheck:", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(stderr, "healthcheck: HTTP", resp.StatusCode)
		return 1
	}
	return 0
}

// detectSelf finds the container dctri runs in (story 019): the configured
// ID, else /proc/self/mountinfo, else the hostname. "" when not in one.
func detectSelf(override string) string {
	var mountinfo io.Reader
	if f, err := os.Open("/proc/self/mountinfo"); err == nil {
		defer f.Close()
		mountinfo = f
	}
	host, _ := os.Hostname()
	return selfid.Detect(override, mountinfo, host)
}
