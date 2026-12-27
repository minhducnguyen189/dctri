package httpapi

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"os"
	"time"
)

// bodyTimeout is how long a client may take to send a JSON body; tests shorten it.
var bodyTimeout = 15 * time.Second

// decodeJSON reads a JSON request body of at most limit bytes into v,
// rejecting unknown fields. On failure it writes the error response (415,
// 413 or 400) and returns false.
//
// Requiring the JSON content type also blocks cross-site form posts: forms
// can't send it, and a cross-origin fetch with it needs a CORS preflight.
func decodeJSON(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, errorBody("unsupported_media_type"))
		return false
	}
	conn := http.NewResponseController(w) // SetReadDeadline is unsupported in tests
	_ = conn.SetReadDeadline(time.Now().Add(bodyTimeout))
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSON(w, http.StatusRequestEntityTooLarge, errorBody("too_large"))
			return false
		}
		if errors.Is(err, os.ErrDeadlineExceeded) {
			w.Header().Set("Connection", "close")
			writeJSON(w, http.StatusRequestTimeout, errorBody("timeout"))
			return false
		}
		writeJSON(w, http.StatusBadRequest, errorBody("bad_request"))
		return false
	}
	// It would otherwise cancel a request whose handler takes longer.
	_ = conn.SetReadDeadline(time.Time{})
	return true
}
