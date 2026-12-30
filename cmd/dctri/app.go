package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os/exec"
	"slices"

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
	"github.com/minhducnguyen189/dctri/internal/selfupdate"
	"github.com/minhducnguyen189/dctri/internal/upgrade"
	"github.com/minhducnguyen189/dctri/internal/version"
	"github.com/minhducnguyen189/dctri/internal/web"
)

// app is everything that runs on one open database: the services and the
// HTTP handler. A restore (story 025) stops one app and starts another.
type app struct {
	handler  http.Handler
	conn     *sql.DB
	users    *auth.UserStore
	upgrades *upgrade.Service

	logger   *slog.Logger
	runtime  io.Closer
	cancel   context.CancelFunc
	services []service
}

// service is a background part of the app; done is closed when it has stopped.
type service struct {
	name string
	done <-chan struct{}
}

// run starts f in the background as a service that halt waits for.
func (a *app) run(name string, f func()) {
	done := make(chan struct{})
	a.services = append(a.services, service{name, done})
	go func() { defer close(done); f() }()
}

// startApp opens the database, brings it up to date and starts the services.
// They stop with ctx, or with halt.
func startApp(ctx context.Context, cfg config.Config, logger *slog.Logger, sup controls) (_ *app, err error) {
	conn, err := db.Open(ctx, cfg.DBPath())
	if err != nil {
		return nil, err
	}
	rt := engine.New(cfg.RuntimeSocket)
	ctx, cancel := context.WithCancel(ctx)
	a := &app{conn: conn, users: &auth.UserStore{DB: conn}, logger: logger, runtime: rt, cancel: cancel}
	defer func() {
		if err != nil {
			stopping, done := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
			defer done()
			a.halt(stopping)
			_ = a.close() // err says what went wrong
		}
	}()

	if err := db.Migrate(ctx, conn, db.Migrations); err != nil {
		return nil, err
	}
	schema, _ := db.CurrentVersion(ctx, conn)
	logger.Info("database ready", "path", cfg.DBPath(), "schema_version", schema)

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
		return nil, err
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
	a.run("scan worker", func() { worker.Run(ctx) })

	// Scheduled scans (story 023): runs missed while dctri was down are not
	// replayed.
	schedules := schedule.New(conn, cfg.Timezone, nil)
	runner := &schedule.Runner{Schedules: schedules, Images: rt, Scans: scans, Logger: logger}
	a.run("schedule runner", func() { runner.Run(ctx) })

	// Candidate evaluations (story 017): same restart rule as scans.
	evals := evaluate.New(conn, scans, rt, nil)
	evals.Logger, evals.ScanTimeout = logger, cfg.ScanTimeout
	if n, err := evals.RecoverInterrupted(ctx); err != nil {
		return nil, err
	} else if n > 0 {
		logger.Warn("evaluations interrupted by the restart marked failed", "count", n)
	}
	a.run("evaluator", func() { evals.Run(ctx) })

	// Pulls from the Upgrade tab (story 020): in memory, cancelled with ctx.
	actStore := &activity.Store{DB: conn}
	pulls := pull.New(ctx, rt, scans, actStore, nil)
	pulls.Logger = logger
	a.run("pulls", func() { <-ctx.Done(); pulls.Wait() })

	// Container upgrades (story 021): those a stop or crash left running are
	// rolled back before the server accepts new ones.
	a.upgrades = upgrade.New(ctx, conn, rt, scans, actStore, nil)
	a.upgrades.Logger = logger
	a.run("upgrades", func() { <-ctx.Done(); a.upgrades.Wait() })
	if n, err := a.upgrades.RecoverInterrupted(ctx); err != nil {
		return nil, err
	} else if n > 0 {
		logger.Warn("rolling back upgrades interrupted by the restart", "count", n)
	}

	// Backups (story 024): a snapshot lives in the data volume while it is
	// downloaded, so a crash can leave one behind.
	backups := backup.New(cfg.DBPath(), cfg.DataDir, version.Version, cfg.Timezone, nil)
	if err := backups.RemoveLeftovers(); err != nil {
		logger.Warn("could not remove unfinished backups", "err", err)
	}

	// Updates of dctri itself. Start-up takes up the one that brought this
	// version, or the old one back.
	tags := registry.New("dctri/" + version.Version)
	checker := &selfupdate.Checker{Registry: tags, Current: version.Version, Enabled: cfg.UpdateCheck, Logger: logger}
	updates := selfupdate.New(ctx, selfupdate.Config{
		Engine: rt, Store: selfupdate.NewStore(cfg.DataDir), Checker: checker, Activity: actStore, Pauser: sup,
		Busy:   func(ctx context.Context) (string, error) { return running(ctx, scans, evals, pulls, a.upgrades) },
		SelfID: self, ContainerIDSet: cfg.ContainerID != "", Current: version.Version, Logger: logger,
	})
	a.run("update check", func() { checker.Run(ctx) })
	updates.Recover()
	a.run("self-update", func() { <-ctx.Done(); updates.Wait() })

	sessions := &auth.SessionStore{DB: conn}
	limiter := &auth.LoginLimiter{DB: conn}
	a.run("cleanup", func() { cleanupLoop(ctx, cleanupInterval, logger, sessions, limiter) })

	a.handler = httpapi.NewServer(httpapi.Deps{
		DB: conn, Engine: rt, Version: version.Version,
		Users: a.users, Sessions: sessions, Limiter: limiter, Scans: scans,
		Registry:        tags,
		Evaluations:     evals,
		Activity:        actStore,
		Pulls:           pulls,
		Upgrades:        a.upgrades,
		Schedules:       schedules,
		Backups:         backups,
		Restores:        sup,
		SelfUpdates:     updates,
		SelfContainerID: self,
		CookieSecure:    cfg.CookieSecure,
		SPA:             web.Handler(web.Dist), Logger: logger,
	})
	return a, nil
}

// running names the kind of job that an update of dctri would cut off, or "".
// Queued ones are fine: they stay in the database.
func running(ctx context.Context, scans *scan.Queue, evals *evaluate.Service, pulls *pull.Service, upgrades *upgrade.Service) (string, error) {
	if up, err := upgrades.AnyRunning(ctx); err != nil || up {
		return "upgrade", err
	}
	if len(pulls.ActiveRefs()) > 0 {
		return "pull", nil
	}
	es, err := evals.Active(ctx)
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(es, func(e evaluate.Evaluation) bool { return e.Status == evaluate.StatusRunning }) {
		return "evaluation", nil
	}
	jobs, err := scans.Active(ctx)
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(jobs, func(j scan.JobView) bool { return j.Status == scan.StatusRunning }) {
		return "scan", nil
	}
	return "", nil
}

// halt stops the services and waits for them until ctx ends. The worker stops
// its Trivy; wait so that the database closes after it.
func (a *app) halt(ctx context.Context) {
	a.cancel()
	for _, s := range a.services {
		select {
		case <-s.done:
		case <-ctx.Done():
			a.logger.Warn(s.name + " did not stop in time")
		}
	}
}

// close closes the database and the engine connection. Call halt first.
func (a *app) close() error {
	return errors.Join(a.runtime.Close(), a.conn.Close())
}
