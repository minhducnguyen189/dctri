package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/minhducnguyen189/dctri/internal/engine"
)

// RuntimeInfo is the GET /api/runtime 200 body.
type RuntimeInfo struct {
	Runtime string `json:"runtime"` // "docker" | "podman"
	Version string `json:"version"` // engine version
}

type runtimeHandler struct {
	deps Deps
}

// get reports the connected engine, or 503 runtime_unavailable. The UI uses
// it to show the host label and to notice when the runtime comes back.
func (h *runtimeHandler) get(w http.ResponseWriter, r *http.Request) {
	info, err := h.deps.Engine.Info(r.Context())
	if err != nil {
		runtimeErr(w, h.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, RuntimeInfo{Runtime: string(info.Kind), Version: info.Version})
}

// writeRuntimeUnavailable is how every runtime-backed endpoint reports an
// engine it can't reach: 503 {"error":"runtime_unavailable"}. The browser's
// runtime interceptor turns it into the "Container runtime not reachable"
// banner. The reason is logged, not returned.
func writeRuntimeUnavailable(w http.ResponseWriter) {
	writeJSON(w, http.StatusServiceUnavailable, errorBody("runtime_unavailable"))
}

// runtimeErr writes 503 runtime_unavailable for engine.ErrUnavailable and a
// plain 500 for anything else.
func runtimeErr(w http.ResponseWriter, logger *slog.Logger, err error) {
	if errors.Is(err, engine.ErrUnavailable) {
		logger.Debug("runtime request failed: runtime unavailable", "reason", err.Error())
		writeRuntimeUnavailable(w)
		return
	}
	logger.Error("runtime request failed", "err", err)
	writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
}
