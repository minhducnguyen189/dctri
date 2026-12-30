package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/backup"
	"github.com/minhducnguyen189/dctri/internal/config"
	"github.com/minhducnguyen189/dctri/internal/db"
	"github.com/minhducnguyen189/dctri/internal/evaluate"
	"github.com/minhducnguyen189/dctri/internal/httpapi"
	"github.com/minhducnguyen189/dctri/internal/scan"
	"github.com/minhducnguyen189/dctri/internal/selfupdate"
	"github.com/minhducnguyen189/dctri/internal/upgrade"
)

// controls is what an app can ask of the supervisor.
type controls interface {
	httpapi.Restores
	selfupdate.Pauser
}

// drainTimeout is how long a restore waits for other requests to finish.
const drainTimeout = 10 * time.Second

// supervisor keeps one app running and swaps its database for a backup's
// (story 025). It implements controls.
type supervisor struct {
	root     context.Context // ends when dctri shuts down
	cfg      config.Config
	logger   *slog.Logger
	gate     *gate
	restorer *backup.Restorer
	fatal    chan error // buffered(1): no app could be started again

	mu  sync.Mutex // held while the app is replaced or stopped
	app *app       // nil once stopped

	// Tests replace these.
	startApp func(context.Context, config.Config, *slog.Logger, controls) (*app, error)
	replace  func(live, staged string) (*db.Replacement, error)
	drainFor time.Duration
}

func newSupervisor(root context.Context, cfg config.Config, logger *slog.Logger) *supervisor {
	// Jobs the backup caught unfinished must not go on here: the images and
	// containers they name may be another host's.
	return &supervisor{
		root: root, cfg: cfg, logger: logger, gate: newGate(), fatal: make(chan error, 1),
		restorer: backup.NewRestorer(cfg.DataDir,
			func(ctx context.Context, conn *sql.DB) error { return scan.CloseUnfinished(ctx, conn, time.Now()) },
			func(ctx context.Context, conn *sql.DB) error { return evaluate.CloseUnfinished(ctx, conn, time.Now()) },
			func(ctx context.Context, conn *sql.DB) error { return upgrade.CloseUnfinished(ctx, conn, time.Now()) },
		),
		startApp: startApp, replace: db.Replace, drainFor: drainTimeout,
	}
}

// start starts the first app and opens the gate.
func (s *supervisor) start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.restorer.RemoveLeftovers(); err != nil {
		s.logger.Warn("could not remove uploaded backups", "err", err)
	}
	live := s.cfg.DBPath()
	if err := s.run(); err != nil {
		if _, serr := os.Stat(live + db.PreviousSuffix); serr == nil {
			s.logger.Error("the last restore was cut short; the database from before it is kept", "path", live+db.PreviousSuffix)
		}
		return err
	}
	// Left by a crash right after a swap: dctri runs on the restored data now.
	if err := db.RemovePrevious(live); err != nil {
		s.logger.Warn("could not remove the database from before the last restore", "err", err)
	}
	return nil
}

// run starts an app on the current database file and lets requests in.
func (s *supervisor) run() error {
	a, err := s.startApp(s.root, s.cfg, s.logger, s)
	if err != nil {
		return err
	}
	s.app = a
	s.gate.open(a.handler)
	return nil
}

// shutdown stops the app, after a restore in progress.
func (s *supervisor) shutdown(ctx context.Context) error {
	s.gate.close()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stop(ctx)
}

func (s *supervisor) stop(ctx context.Context) error {
	if s.app == nil {
		return nil
	}
	a := s.app
	s.app = nil
	a.halt(ctx)
	return a.close()
}

// Stage implements httpapi.Restores.
func (s *supervisor) Stage(ctx context.Context, body io.Reader) (*backup.Staged, error) {
	return s.restorer.Stage(ctx, body)
}

// Apply implements httpapi.Restores. Once it has begun it doesn't stop when
// the client goes away.
func (s *supervisor) Apply(ctx context.Context, id string, fresh bool) (*backup.Staged, error) {
	if !s.gate.close() {
		return nil, backup.ErrRestoring
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx = context.WithoutCancel(ctx)
	if s.app == nil {
		return nil, fmt.Errorf("%w: dctri is shutting down", backup.ErrNotRestored)
	}

	s.gate.drain(ctx, s.drainFor)
	staged, err := s.restorer.Take(id)
	if err == nil {
		if err = s.allowed(ctx, fresh); err != nil {
			s.restorer.Return(staged)
		}
	}
	if err != nil {
		s.gate.open(s.app.handler)
		return nil, err
	}

	s.logger.Info("restoring a backup", "app_version", staged.Manifest.AppVersion, "created_at", staged.Manifest.CreatedAt)
	err = s.swap(ctx, staged)
	if derr := staged.Discard(); derr != nil {
		s.logger.Warn("could not remove the uploaded backup", "err", derr)
	}
	if err != nil {
		return nil, err
	}
	return staged, nil
}

// Pause implements selfupdate.Pauser. No restore can run until resume is
// called, which must happen when dctri shuts down: shutdown waits for it.
func (s *supervisor) Pause(ctx context.Context) (resume func(), err error) {
	if !s.gate.closeWith(httpapi.WriteUpdating) {
		return nil, selfupdate.ErrRestoring
	}
	s.mu.Lock()
	if s.app == nil {
		s.mu.Unlock()
		return nil, errors.New("dctri is shutting down")
	}
	s.gate.drain(ctx, s.drainFor)
	return func() {
		if s.root.Err() == nil {
			s.gate.open(s.app.handler)
		}
		s.mu.Unlock()
	}, nil
}

// allowed checks what may have changed since the upload. No request can change
// it any more: the gate is closed.
func (s *supervisor) allowed(ctx context.Context, fresh bool) error {
	if fresh {
		if exists, err := s.app.users.Any(ctx); err != nil {
			return err
		} else if exists {
			return auth.ErrAlreadySetUp
		}
	}
	return s.noUpgrade(ctx, s.app)
}

func (s *supervisor) noUpgrade(ctx context.Context, a *app) error {
	if running, err := a.upgrades.AnyRunning(ctx); err != nil {
		return err
	} else if running {
		return backup.ErrUpgradeRunning
	}
	return nil
}

// swap stops the app, puts the staged database in place and starts again. On
// failure it starts on the previous data.
func (s *supervisor) swap(ctx context.Context, staged *backup.Staged) error {
	old := s.app
	s.app = nil
	stopping, cancel := context.WithTimeout(ctx, shutdownTimeout)
	defer cancel()
	old.halt(stopping)
	// Again: a request cut off by drain may just have started one.
	err := s.noUpgrade(ctx, old)
	err = errors.Join(err, old.close())

	var replaced *db.Replacement
	if err == nil {
		replaced, err = s.replace(s.cfg.DBPath(), staged.DatabasePath())
	}
	if err == nil {
		if err = s.run(); err == nil {
			if cerr := replaced.Commit(); cerr != nil {
				s.logger.Warn("could not remove the database from before the restore", "err", cerr)
			}
			return nil
		}
		if s.root.Err() != nil {
			// Shutting down: the restored data is complete and in place, and
			// the next start uses it.
			s.logger.Info("backup restored while shutting down")
			return nil
		}
		err = errors.Join(err, replaced.Undo())
	}

	s.logger.Error("restore failed; starting on the previous data", "err", err)
	if rerr := s.run(); rerr != nil && s.root.Err() == nil {
		rerr = fmt.Errorf("start again after a failed restore: %w", rerr)
		s.fatal <- rerr
		err = errors.Join(err, rerr)
	}
	if errors.Is(err, backup.ErrUpgradeRunning) {
		return err
	}
	return fmt.Errorf("%w: %w", backup.ErrNotRestored, err)
}
