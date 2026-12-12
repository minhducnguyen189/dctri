package httpapi

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/scan"
)

// ScanQueue is the part of scan.Queue the scan endpoints use.
type ScanQueue interface {
	Enqueue(ctx context.Context, r scan.Request) (scan.Job, bool, error)
	Active(ctx context.Context) ([]scan.JobView, error)
	Recent(ctx context.Context, limit int) ([]scan.JobView, error)
	Latest(ctx context.Context) ([]scan.JobView, error)
}

// recentScansLimit is how many finished jobs the Scan queue page shows.
const recentScansLimit = 50

// maxScanRequest caps the image ids in one POST /api/scans.
const maxScanRequest = 500

type countsJSON struct {
	Critical int `json:"critical"`
	High     int `json:"high"`
	Medium   int `json:"medium"`
	Low      int `json:"low"`
	Unknown  int `json:"unknown"`
}

type scanJobJSON struct {
	ID           string       `json:"id"`
	ImageID      string       `json:"imageId"`
	ImageRef     string       `json:"imageRef"` // "" when the image was untagged
	Status       scan.Status  `json:"status"`
	Trigger      scan.Trigger `json:"trigger"`
	TriggeredBy  *string      `json:"triggeredBy"`  // username; null: schedule, or the user was deleted
	ScheduleName *string      `json:"scheduleName"` // null until story 022
	QueuedAt     time.Time    `json:"queuedAt"`
	StartedAt    *time.Time   `json:"startedAt"`
	FinishedAt   *time.Time   `json:"finishedAt"`
	Error        string       `json:"error"`
	Counts       *countsJSON  `json:"counts"` // only when succeeded
}

type createdScanJSON struct {
	scanJobJSON
	Created bool `json:"created"` // false: the image already had a queued or running job
}

// ScansCreateBody is the POST /api/scans 202 body.
type ScansCreateBody struct {
	Jobs    []createdScanJSON `json:"jobs"`
	Missing []string          `json:"missing"` // requested ids no longer on the host
}

// ScansListBody is the GET /api/scans 200 body.
type ScansListBody struct {
	Active []scanJobJSON `json:"active"`
	Recent []scanJobJSON `json:"recent"`
}

// ScansLatestBody is the GET /api/scans/latest 200 body.
type ScansLatestBody struct {
	Scans []scanJobJSON `json:"scans"`
}

type scansHandler struct {
	deps Deps
}

var scanImageIDPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// create queues one scan per distinct image id (story 011). Ids the engine no
// longer has are returned in missing. An image that already has a queued or
// running job gets that job back with created false.
func (h *scansHandler) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ImageIDs []string `json:"imageIds"`
	}
	if !decodeJSON(w, r, 64<<10, &in) {
		return
	}
	ids := make([]string, 0, len(in.ImageIDs))
	seen := map[string]bool{}
	for _, id := range in.ImageIDs {
		if !scanImageIDPattern.MatchString(id) {
			writeJSON(w, http.StatusBadRequest, errorBody("invalid_image_ids"))
			return
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > maxScanRequest {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid_image_ids"))
		return
	}

	imgs, err := h.deps.Engine.ListImages(r.Context())
	if err != nil {
		runtimeErr(w, h.deps.Logger, err)
		return
	}
	byID := make(map[string]engine.Image, len(imgs))
	for _, img := range imgs {
		byID[img.ID] = img
	}

	user, _ := auth.UserFrom(r.Context())
	body := ScansCreateBody{Jobs: []createdScanJSON{}, Missing: []string{}}
	type queued struct {
		job     scan.Job
		created bool
	}
	var done []queued
	for _, id := range ids {
		img, ok := byID[id]
		if !ok {
			body.Missing = append(body.Missing, id)
			continue
		}
		job, created, err := h.deps.Scans.Enqueue(r.Context(), scan.Request{
			ImageID: id, ImageRef: scanRef(img), Trigger: scan.TriggerUser, UserID: &user.ID,
		})
		if err != nil {
			h.internal(w, err)
			return
		}
		done = append(done, queued{job, created})
	}
	// Re-read the jobs as views: an existing job may belong to someone else,
	// and the views carry each job's username.
	views := map[string]scan.JobView{}
	if len(done) > 0 {
		latest, err := h.deps.Scans.Latest(r.Context())
		if err != nil {
			h.internal(w, err)
			return
		}
		for _, v := range latest {
			views[v.ID] = v
		}
	}
	for _, q := range done {
		v, ok := views[q.job.ID]
		if !ok { // finished and replaced between the two reads; report what Enqueue saw
			v = scan.JobView{Job: q.job}
		}
		body.Jobs = append(body.Jobs, createdScanJSON{scanJobJSON: toScanJSON(v), Created: q.created})
	}
	writeJSON(w, http.StatusAccepted, body)
}

// list returns every queued and running job and the newest finished ones.
// It reads only the database, so it works while the runtime is down.
func (h *scansHandler) list(w http.ResponseWriter, r *http.Request) {
	active, err := h.deps.Scans.Active(r.Context())
	if err != nil {
		h.internal(w, err)
		return
	}
	recent, err := h.deps.Scans.Recent(r.Context(), recentScansLimit)
	if err != nil {
		h.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ScansListBody{Active: toScansJSON(active), Recent: toScansJSON(recent)})
}

// latest returns each image's newest job, including images no longer on the
// host; the client ignores ids it doesn't list.
func (h *scansHandler) latest(w http.ResponseWriter, r *http.Request) {
	views, err := h.deps.Scans.Latest(r.Context())
	if err != nil {
		h.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ScansLatestBody{Scans: toScansJSON(views)})
}

func (h *scansHandler) internal(w http.ResponseWriter, err error) {
	h.deps.Logger.Error("scan query failed", "err", err)
	writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
}

func toScansJSON(views []scan.JobView) []scanJobJSON {
	out := make([]scanJobJSON, 0, len(views))
	for _, v := range views {
		out = append(out, toScanJSON(v))
	}
	return out
}

func toScanJSON(v scan.JobView) scanJobJSON {
	j := scanJobJSON{
		ID: v.ID, ImageID: v.ImageID, ImageRef: v.ImageRef, Status: v.Status, Trigger: v.Trigger,
		TriggeredBy: v.Username, ScheduleName: v.ScheduleName,
		QueuedAt: v.QueuedAt.UTC(), StartedAt: utcPtr(v.StartedAt), FinishedAt: utcPtr(v.FinishedAt),
		Error: v.Error,
	}
	if v.Counts != nil {
		j.Counts = &countsJSON{Critical: v.Counts.Critical, High: v.Counts.High, Medium: v.Counts.Medium,
			Low: v.Counts.Low, Unknown: v.Counts.Unknown}
	}
	return j
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// scanRef is the reference to scan: the image's first tag in natural
// repository:tag order (the Images page's row order), or "" for an untagged
// image, which the worker then scans by its hex id.
func scanRef(img engine.Image) string {
	best := ""
	for _, t := range img.Tags {
		ref := t.Repository + ":" + t.Tag
		if best == "" || naturalLess(ref, best) {
			best = ref
		}
	}
	return best
}

// naturalLess compares case-insensitively, with digit runs compared as
// numbers, so "nginx:1.9" sorts before "nginx:1.10".
func naturalLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		da, db := digitPrefix(a), digitPrefix(b)
		if da != "" && db != "" {
			na, nb := strings.TrimLeft(da, "0"), strings.TrimLeft(db, "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[len(da):], b[len(db):]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func digitPrefix(s string) string {
	i := 0
	for i < len(s) && unicode.IsDigit(rune(s[i])) {
		i++
	}
	return s[:i]
}
