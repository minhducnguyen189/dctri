package httpapi

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
)

// Health is the GET /api/health response body.
type Health struct {
	Status         string `json:"status"`         // "ok" | "error"
	Version        string `json:"version"`        // build version
	DB             string `json:"db"`             // "ok" | "error"
	Runtime        string `json:"runtime"`        // "docker" | "podman" | "unavailable"
	RuntimeVersion string `json:"runtimeVersion"` // engine version; "" when unavailable
}

// runtimeUnavailable is Health.Runtime when the engine can't be reached.
const runtimeUnavailable = "unavailable"

const dbCheckTimeout = time.Second

type healthHandler struct {
	deps Deps

	mu         sync.Mutex
	lastReason string // last logged runtime-unavailable reason, to log each change once
}

func (h *healthHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body := Health{Status: "ok", Version: h.deps.Version, DB: "ok", Runtime: runtimeUnavailable}

	if err := h.checkDB(r.Context()); err != nil {
		h.deps.Logger.Error("health: database check failed", "err", err)
		body.Status, body.DB = "error", "error"
	}

	info, err := h.deps.Engine.Info(r.Context())
	if err == nil {
		body.Runtime, body.RuntimeVersion = string(info.Kind), info.Version
	}
	h.logRuntime(info, err)

	code := http.StatusOK
	if body.DB != "ok" {
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, body)
}

func (h *healthHandler) checkDB(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, dbCheckTimeout)
	defer cancel()
	var one int
	return h.deps.DB.QueryRowContext(ctx, `SELECT 1`).Scan(&one)
}

// logRuntime logs a WARN when the runtime becomes unavailable (or the reason
// changes) and an INFO when it comes back, instead of on every request.
func (h *healthHandler) logRuntime(info engine.Info, err error) {
	reason := ""
	if err != nil {
		reason = err.Error()
	}
	h.mu.Lock()
	changed := reason != h.lastReason
	h.lastReason = reason
	h.mu.Unlock()
	if !changed {
		return
	}
	if err != nil {
		h.deps.Logger.Warn("container runtime unavailable", "reason", reason)
	} else {
		h.deps.Logger.Info("container runtime connected", "runtime", info.Kind, "version", info.Version, "socket", info.Socket)
	}
}
