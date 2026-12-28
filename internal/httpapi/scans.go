package httpapi

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/ids"
	"github.com/minhducnguyen189/dctri/internal/scan"
)

// ScanQueue is the part of scan.Queue the scan endpoints use.
type ScanQueue interface {
	Enqueue(ctx context.Context, r scan.Request) (scan.Job, bool, error)
	Active(ctx context.Context) ([]scan.JobView, error)
	Recent(ctx context.Context, limit int) ([]scan.JobView, error)
	Latest(ctx context.Context) ([]scan.JobView, error)
	LatestSucceeded(ctx context.Context) ([]scan.JobView, error)
	History(ctx context.Context, repo string) ([]scan.JobView, error)
	View(ctx context.Context, id string) (scan.JobView, error)
	Delete(ctx context.Context, id string) error
	Log(ctx context.Context, id string) (string, error)
	Findings(ctx context.Context, scanID string) ([]scan.Finding, error)
	Compare(ctx context.Context, a, b string) (older, newer scan.JobView, c scan.Comparison, err error)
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
	ScheduleName *string      `json:"scheduleName"` // null unless a schedule queued it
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
	Scans     []scanJobJSON `json:"scans"`     // each image's newest job
	Succeeded []scanJobJSON `json:"succeeded"` // each image's newest succeeded job (story 013)
}

// ScanHistoryBody is the GET /api/scans/history 200 body.
type ScanHistoryBody struct {
	Repository string        `json:"repository"`
	Scans      []scanJobJSON `json:"scans"` // newest first; counts only when succeeded
}

type scanDetailJSON struct {
	scanJobJSON
	TrivyVersion string     `json:"trivyVersion"` // "" until the scan has run
	DBUpdatedAt  *time.Time `json:"dbUpdatedAt"`  // null when Trivy didn't report it
}

type findingJSON struct {
	VulnerabilityID  string        `json:"vulnerabilityId"`
	Severity         scan.Severity `json:"severity"`
	PkgName          string        `json:"pkgName"`
	InstalledVersion string        `json:"installedVersion"`
	FixedVersion     string        `json:"fixedVersion"` // "" = no fix
	Title            string        `json:"title"`
	PrimaryURL       string        `json:"primaryUrl"`
	Targets          []string      `json:"targets"`
}

// ScanDetailBody is the GET /api/scans/{id} 200 body. Findings is empty
// unless the scan succeeded.
type ScanDetailBody struct {
	Scan     scanDetailJSON `json:"scan"`
	Findings []findingJSON  `json:"findings"`
}

type compareRowJSON struct {
	VulnerabilityID string        `json:"vulnerabilityId"`
	Severity        scan.Severity `json:"severity"`
	PkgName         string        `json:"pkgName"`
	OlderVersions   []string      `json:"olderVersions"` // [] for new rows
	NewerVersions   []string      `json:"newerVersions"` // [] for fixed rows
	FixedVersion    string        `json:"fixedVersion"`  // "" = no fix
	Title           string        `json:"title"`
	PrimaryURL      string        `json:"primaryUrl"`
}

type compareGroupJSON struct {
	Counts countsJSON       `json:"counts"`
	Rows   []compareRowJSON `json:"rows"`
}

// ScanCompareBody is the GET /api/scans/compare 200 body (story 015). Older
// and Newer are ordered by finish time, never by the query order.
type ScanCompareBody struct {
	Older scanDetailJSON   `json:"older"`
	Newer scanDetailJSON   `json:"newer"`
	Fixed compareGroupJSON `json:"fixed"` // in older only
	New   compareGroupJSON `json:"new"`   // in newer only
	Still compareGroupJSON `json:"still"` // in both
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
			ImageID: id, ImageRef: scan.TagRef(img.Tags), Trigger: scan.TriggerUser, UserID: &user.ID,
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

// latest returns each image's newest job and each image's newest succeeded
// job, including images no longer on the host; the client ignores ids it
// doesn't list. The Images page shows the succeeded job's counts while a newer
// job is queued, running or failed (story 013).
func (h *scansHandler) latest(w http.ResponseWriter, r *http.Request) {
	views, err := h.deps.Scans.Latest(r.Context())
	if err != nil {
		h.internal(w, err)
		return
	}
	succeeded, err := h.deps.Scans.LatestSucceeded(r.Context())
	if err != nil {
		h.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ScansLatestBody{Scans: toScansJSON(views), Succeeded: toScansJSON(succeeded)})
}

// history lists every scan of one image repository, across all its tags and
// statuses, newest first (story 014). It reads only the database, so it works
// while the runtime is down and for images deleted from the host.
func (h *scansHandler) history(w http.ResponseWriter, r *http.Request) {
	repo := r.URL.Query().Get("repo")
	if !scan.ValidRepository(repo) {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid_repository"))
		return
	}
	views, err := h.deps.Scans.History(r.Context(), repo)
	if err != nil {
		h.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ScanHistoryBody{Repository: repo, Scans: toScansJSON(views)})
}

// compare diffs two succeeded scans (story 015). It reads only the database,
// so it works while the runtime is down and for images deleted from the host.
func (h *scansHandler) compare(w http.ResponseWriter, r *http.Request) {
	a, b := r.URL.Query().Get("a"), r.URL.Query().Get("b")
	if !ids.Valid(a) || !ids.Valid(b) || a == b {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid_ids"))
		return
	}
	older, newer, c, err := h.deps.Scans.Compare(r.Context(), a, b)
	switch {
	case errors.Is(err, scan.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	case errors.Is(err, scan.ErrNotSucceeded):
		writeJSON(w, http.StatusConflict, errorBody("not_succeeded"))
		return
	case err != nil:
		h.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ScanCompareBody{
		Older: toScanDetailJSON(older), Newer: toScanDetailJSON(newer),
		Fixed: toCompareGroupJSON(c.Fixed), New: toCompareGroupJSON(c.New), Still: toCompareGroupJSON(c.Still),
	})
}

// get returns one scan and, when it succeeded, its findings (story 012). It
// reads only the database, so it works while the runtime is down.
func (h *scansHandler) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !ids.Valid(id) {
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	}
	v, err := h.deps.Scans.View(r.Context(), id)
	if errors.Is(err, scan.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	}
	if err != nil {
		h.internal(w, err)
		return
	}
	body := ScanDetailBody{
		Scan:     toScanDetailJSON(v),
		Findings: []findingJSON{},
	}
	if v.Status == scan.StatusSucceeded {
		findings, err := h.deps.Scans.Findings(r.Context(), id)
		if err != nil {
			h.internal(w, err)
			return
		}
		for _, f := range findings {
			targets := f.Targets
			if targets == nil {
				targets = []string{}
			}
			body.Findings = append(body.Findings, findingJSON{
				VulnerabilityID: f.VulnerabilityID, Severity: f.Severity, PkgName: f.PkgName,
				InstalledVersion: f.InstalledVersion, FixedVersion: f.FixedVersion,
				Title: f.Title, PrimaryURL: f.PrimaryURL, Targets: targets,
			})
		}
	}
	writeJSON(w, http.StatusOK, body)
}

// ScanLogBody is the GET /api/scans/{id}/log 200 body.
type ScanLogBody struct {
	Log string `json:"log"` // "" when queued, or scanned before logs were kept
}

// log returns a scan's console log, live while the scan runs.
func (h *scansHandler) log(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !ids.Valid(id) {
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	}
	log, err := h.deps.Scans.Log(r.Context(), id)
	if errors.Is(err, scan.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	}
	if err != nil {
		h.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ScanLogBody{Log: log})
}

// delete removes a queued or finished scan and its findings. A running scan is
// refused with 409 scan_running.
func (h *scansHandler) delete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !ids.Valid(id) {
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	}
	err := h.deps.Scans.Delete(r.Context(), id)
	switch {
	case errors.Is(err, scan.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	case errors.Is(err, scan.ErrRunning):
		writeJSON(w, http.StatusConflict, errorBody("scan_running"))
		return
	case err != nil:
		h.internal(w, err)
		return
	}
	user, _ := auth.UserFrom(r.Context())
	h.deps.Logger.Info("scan deleted", "scan", id, "by", user.Username)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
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

func toScanDetailJSON(v scan.JobView) scanDetailJSON {
	return scanDetailJSON{scanJobJSON: toScanJSON(v), TrivyVersion: v.TrivyVersion, DBUpdatedAt: utcPtr(v.DBUpdatedAt)}
}

func toCompareGroupJSON(g scan.DiffGroup) compareGroupJSON {
	out := compareGroupJSON{
		Counts: countsJSON{Critical: g.Counts.Critical, High: g.Counts.High, Medium: g.Counts.Medium,
			Low: g.Counts.Low, Unknown: g.Counts.Unknown},
		Rows: make([]compareRowJSON, 0, len(g.Rows)),
	}
	for _, r := range g.Rows {
		out.Rows = append(out.Rows, compareRowJSON{
			VulnerabilityID: r.VulnerabilityID, Severity: r.Severity, PkgName: r.PkgName,
			OlderVersions: nonNil(r.OlderVersions), NewerVersions: nonNil(r.NewerVersions),
			FixedVersion: r.FixedVersion, Title: r.Title, PrimaryURL: r.PrimaryURL,
		})
	}
	return out
}

// nonNil keeps an empty list a JSON [] instead of null.
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
