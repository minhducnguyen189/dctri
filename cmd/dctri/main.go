// Command dctri is the dctri server.
//
// Usage:
//
//	dctri [serve]     start the HTTP server (default)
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
	"os/exec"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // zone names for TZ, whatever the base image holds

	"github.com/minhducnguyen189/dctri/internal/activity"
	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/backup"
	"github.com/minhducnguyen189/dctri/internal/config"
	"github.com/minhducnguyen189/dctri/internal/db"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/evaluate"
	"github.com/minhducnguyen189/dctri/internal/httpapi"
	"github.com/minhducnguyen189/dctri/internal/pull"
	"github.com/minhducnguyen189/dctri/internal/registry"
	"github.com/minhducnguyen189/dctri/internal/scan"
	"github.com/minhducnguyen189/dctri/internal/schedule"
	"github.com/minhducnguyen189/dctri/internal/selfid"
	"github.com/minhducnguyen189/dctri/internal/upgrade"
	"github.com/minhducnguyen189/dctri/internal/version"
	"github.com/minhducnguyen189/dctri/internal/web"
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

	conn, err := db.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := db.Migrate(ctx, conn, db.Migrations); err != nil {
		return err
	}
	schema, _ := db.CurrentVersion(ctx, conn)
	logger.Info("database ready", "path", cfg.DBPath(), "schema_version", schema)

	rt := engine.New(cfg.RuntimeSocket)
	defer rt.Close()
	if info, err := rt.Info(ctx); err != nil {
		logger.Warn("container runtime unavailable; the UI still works", "socket", socketSetting(cfg.RuntimeSocket), "reason", err.Error())
	} else {
		logger.Info("container runtime connected", "runtime", info.Kind, "version", info.Version, "api_version", info.APIVersion, "socket", info.Socket)
	}

	self := detectSelf(cfg.ContainerID)
	if self == "" {
		logger.Info("dctri container not detected; every container can be stopped from the UI (set DCTRI_CONTAINER_ID if dctri runs in one)")
	} else {
		logger.Info("dctri container detected", "id", self[:12])
	}

	// Scans: jobs a stop or crash left running are failed before the worker
	// starts, so it only ever sees queued jobs.
	scans := scan.NewQueue(&scan.Store{DB: conn}, nil)
	if n, err := scans.RecoverInterrupted(ctx); err != nil {
		return err
	} else if n > 0 {
		logger.Warn("scans interrupted by the restart marked failed", "count", n)
	}
	if _, err := exec.LookPath("trivy"); err != nil {
		logger.Warn("trivy not found on PATH; scans will fail until it is installed")
	}
	worker := &scan.Worker{
		Queue: scans, Engine: rt, Logger: logger, Timeout: cfg.ScanTimeout,
		Runner: &scan.TrivyRunner{CacheDir: cfg.TrivyCacheDir},
	}
	workerDone := make(chan struct{})
	go func() { defer close(workerDone); worker.Run(ctx) }()

	// Scheduled scans (story 023): runs missed while dctri was down are not
	// replayed.
	schedules := schedule.New(conn, cfg.Timezone, nil)
	runner := &schedule.Runner{Schedules: schedules, Images: rt, Scans: scans, Logger: logger}
	schedulesDone := make(chan struct{})
	go func() { defer close(schedulesDone); runner.Run(ctx) }()

	// Candidate evaluations (story 017): same restart rule as scans.
	evals := evaluate.New(conn, scans, rt, nil)
	evals.Logger, evals.ScanTimeout = logger, cfg.ScanTimeout
	if n, err := evals.RecoverInterrupted(ctx); err != nil {
		return err
	} else if n > 0 {
		logger.Warn("evaluations interrupted by the restart marked failed", "count", n)
	}
	evalsDone := make(chan struct{})
	go func() { defer close(evalsDone); evals.Run(ctx) }()

	// Pulls from the Upgrade tab (story 020): in memory, cancelled with ctx.
	actStore := &activity.Store{DB: conn}
	pulls := pull.New(ctx, rt, scans, actStore, nil)
	pulls.Logger = logger

	// Container upgrades (story 021): those a stop or crash left running are
	// rolled back before the server accepts new ones.
	upgrades := upgrade.New(ctx, conn, rt, scans, actStore, nil)
	upgrades.Logger = logger
	if n, err := upgrades.RecoverInterrupted(ctx); err != nil {
		return err
	} else if n > 0 {
		logger.Warn("rolling back upgrades interrupted by the restart", "count", n)
	}

	// Backups (story 024): a snapshot lives in the data volume while it is
	// downloaded, so a crash can leave one behind.
	backups := backup.New(cfg.DBPath(), cfg.DataDir, version.Version, cfg.Timezone, nil)
	if err := backups.RemoveLeftovers(); err != nil {
		logger.Warn("could not remove unfinished backups", "err", err)
	}

	sessions := &auth.SessionStore{DB: conn}
	limiter := &auth.LoginLimiter{DB: conn}
	go cleanupLoop(ctx, cleanupInterval, logger, sessions, limiter)

	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: httpapi.NewServer(httpapi.Deps{
			DB: conn, Engine: rt, Version: version.Version,
			Users: &auth.UserStore{DB: conn}, Sessions: sessions, Limiter: limiter, Scans: scans,
			Registry:        registry.New("dctri/" + version.Version),
			Evaluations:     evals,
			Activity:        actStore,
			Pulls:           pulls,
			Upgrades:        upgrades,
			Schedules:       schedules,
			Backups:         backups,
			SelfContainerID: self,
			CookieSecure:    cfg.CookieSecure,
			SPA:             web.Handler(web.Dist), Logger: logger,
		}),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()

	select {
	case err := <-errc:
		return fmt.Errorf("listen on %s: %w", cfg.Addr, err)
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("shutdown: %w", err)
	}
	// The worker stops its Trivy on ctx; wait so the database closes after it.
	select {
	case <-workerDone:
	case <-shutdownCtx.Done():
		logger.Warn("scan worker did not stop in time")
	}
	select {
	case <-evalsDone:
	case <-shutdownCtx.Done():
		logger.Warn("evaluator did not stop in time")
	}
	select {
	case <-schedulesDone:
	case <-shutdownCtx.Done():
		logger.Warn("schedule runner did not stop in time")
	}
	pullsDone := make(chan struct{})
	go func() { defer close(pullsDone); pulls.Wait() }()
	select {
	case <-pullsDone:
	case <-shutdownCtx.Done():
		logger.Warn("pulls did not stop in time")
	}
	upgradesDone := make(chan struct{})
	go func() { defer close(upgradesDone); upgrades.Wait() }()
	select {
	case <-upgradesDone:
	case <-shutdownCtx.Done():
		logger.Warn("upgrades did not stop in time")
	}
	return nil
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
