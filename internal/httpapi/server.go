// Package httpapi wires the HTTP routes: the JSON API under /api and the
// embedded single-page app for everything else.
package httpapi

import (
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/engine"
)

// Deps are the collaborators the handlers need.
type Deps struct {
	DB          *sql.DB
	Engine      engine.Runtime
	Users       UserStore
	Sessions    SessionStore
	Limiter     LoginLimiter
	Scans       ScanQueue        // scan.Queue in production
	Registry    RegistryTags     // registry.Service in production
	Evaluations Evaluations      // evaluate.Service in production
	Activity    ActivityRecorder // activity.Store in production
	Pulls       Pulls            // pull.Service in production
	Upgrades    Upgrades         // upgrade.Service in production
	Schedules   Schedules        // schedule.Service in production
	Backups     Backups          // backup.Service in production
	Restores    Restores         // the supervisor in cmd/dctri
	SelfUpdates SelfUpdates      // selfupdate.Service in production
	// SelfContainerID is dctri's own container (selfid.Detect), "" when
	// unknown. It is marked in the list and refused by the action routes.
	SelfContainerID string
	CookieSecure    auth.CookieSecureMode
	Version         string
	SPA             http.Handler
	Logger          *slog.Logger
	Now             func() time.Time // defaults to time.Now; tests pin it
}

// NewServer returns the root handler. Only health, setup and login are
// reachable without a session, plus restoring a backup until the first account
// exists; every other /api route sits behind
// requireSession, and a user who still has their initial password is limited
// to session, logout and password change. User and schedule management and
// backups are admin-only.
// All API writes must be same-origin.
func NewServer(d Deps) http.Handler {
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	mux := http.NewServeMux()
	mux.Handle("GET /api/health", &healthHandler{deps: d})
	setup := &setupHandler{deps: d}
	mux.HandleFunc("GET /api/setup", setup.status)
	mux.HandleFunc("POST /api/setup", setup.create)
	rs := &restoreHandler{deps: d}
	mux.HandleFunc("POST /api/setup/restore", rs.freshOnly(rs.upload))
	mux.HandleFunc("POST /api/setup/restore/{id}", rs.freshOnly(rs.apply(true)))
	login := &loginHandler{deps: d}
	mux.HandleFunc("POST /api/login", login.login)

	protected := http.NewServeMux()
	protected.HandleFunc("GET /api/session", login.session)
	protected.HandleFunc("POST /api/logout", login.logout)
	users := &usersHandler{deps: d}
	protected.Handle("GET /api/users", requireAdmin(http.HandlerFunc(users.list)))
	protected.Handle("POST /api/users", requireAdmin(http.HandlerFunc(users.create)))
	protected.Handle("DELETE /api/users/{id}", requireAdmin(http.HandlerFunc(users.delete)))
	pw := &passwordHandler{deps: d}
	protected.HandleFunc("POST /api/me/password", pw.change)
	rt := &runtimeHandler{deps: d}
	protected.HandleFunc("GET /api/runtime", rt.get)
	img := &imagesHandler{deps: d}
	protected.HandleFunc("GET /api/images", img.list)
	protected.HandleFunc("GET /api/images/{id}", img.detail)
	// Any signed-in user can delete unused images, as with containers.
	ir := &imageRemovalHandler{deps: d}
	protected.HandleFunc("DELETE /api/images/{id}", ir.remove)
	protected.HandleFunc("POST /api/images/prune", ir.prune)
	ctr := &containersHandler{deps: d}
	protected.HandleFunc("GET /api/containers", ctr.list)
	// Any signed-in user can start, stop, restart and remove (story 019).
	ca := &containerActionsHandler{deps: d}
	protected.HandleFunc("POST /api/containers/{id}/start", ca.handle(startAction))
	protected.HandleFunc("POST /api/containers/{id}/stop", ca.handle(stopAction))
	protected.HandleFunc("POST /api/containers/{id}/restart", ca.handle(restartAction))
	protected.HandleFunc("DELETE /api/containers/{id}", ca.handle(removeAction))
	// Any signed-in user can scan and see the queue (story 011).
	sc := &scansHandler{deps: d}
	protected.HandleFunc("POST /api/scans", sc.create)
	protected.HandleFunc("GET /api/scans", sc.list)
	protected.HandleFunc("GET /api/scans/latest", sc.latest)
	protected.HandleFunc("GET /api/scans/history", sc.history)
	protected.HandleFunc("GET /api/scans/compare", sc.compare)
	protected.HandleFunc("GET /api/scans/{id}", sc.get)
	protected.HandleFunc("GET /api/scans/{id}/log", sc.log)
	protected.HandleFunc("DELETE /api/scans/{id}", sc.delete)
	rg := &registryHandler{deps: d}
	protected.HandleFunc("GET /api/registry/tags", rg.tags)
	// Any signed-in user can evaluate a candidate tag (story 017).
	ev := &evaluationsHandler{deps: d}
	protected.HandleFunc("POST /api/evaluations", ev.create)
	protected.HandleFunc("GET /api/evaluations", ev.list)
	protected.HandleFunc("GET /api/evaluations/{id}", ev.get)
	// Any signed-in user can pull a tag (story 020).
	pl := &pullsHandler{deps: d}
	protected.HandleFunc("POST /api/pulls", pl.create)
	protected.HandleFunc("GET /api/pulls", pl.list)
	protected.HandleFunc("GET /api/pulls/{id}", pl.get)
	// Any signed-in user can upgrade a container (story 021).
	up := &upgradesHandler{deps: d}
	protected.HandleFunc("GET /api/containers/{id}/upgrade-options", up.options)
	protected.HandleFunc("POST /api/containers/{id}/upgrade", up.start)
	protected.HandleFunc("GET /api/upgrades", up.list)
	protected.HandleFunc("GET /api/upgrades/{id}", up.get)
	// Only the admin manages scan schedules (story 022).
	sd := &schedulesHandler{deps: d}
	protected.Handle("GET /api/schedules", requireAdmin(http.HandlerFunc(sd.list)))
	protected.Handle("POST /api/schedules", requireAdmin(http.HandlerFunc(sd.create)))
	protected.Handle("PUT /api/schedules/{id}", requireAdmin(http.HandlerFunc(sd.update)))
	protected.Handle("DELETE /api/schedules/{id}", requireAdmin(http.HandlerFunc(sd.delete)))
	// Only the admin downloads backups: they hold password hashes (story 024).
	bk := &backupHandler{deps: d}
	protected.Handle("POST /api/backup", requireAdmin(http.HandlerFunc(bk.download)))
	// Restoring replaces every account (story 025).
	protected.Handle("POST /api/restore", requireAdmin(http.HandlerFunc(rs.upload)))
	protected.Handle("POST /api/restore/{id}", requireAdmin(rs.apply(false)))
	// Everyone sees that there is a new dctri version; the admin installs it.
	su := &selfUpdateHandler{deps: d}
	protected.HandleFunc("GET /api/update", su.get)
	protected.Handle("POST /api/update", requireAdmin(http.HandlerFunc(su.start)))
	protected.Handle("POST /api/update/check", requireAdmin(http.HandlerFunc(su.check)))
	// Unknown API paths get JSON 404, never the SPA's index.html. Signed-out
	// callers get 401 first, so the route list isn't revealed.
	protected.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	})
	mux.Handle("/api/", requireSession(d, requirePasswordChanged(protected)))

	if d.SPA != nil {
		mux.Handle("/", d.SPA)
	}
	return sameOrigin(mux)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
