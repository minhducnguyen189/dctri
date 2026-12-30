package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/evaluate"
	"github.com/minhducnguyen189/dctri/internal/scan"
)

const evalID = "01900000-0000-7000-8000-0000000000e1"

var evalImage = "sha256:" + strings.Repeat("a", 64)

// fakeEvaluations returns canned views and records Start requests.
type fakeEvaluations struct {
	startErr error
	created  bool
	view     evaluate.View
	list     []evaluate.View
	started  []evaluate.Request
	listed   []string
	active   []evaluate.Evaluation
}

func (f *fakeEvaluations) Start(_ context.Context, r evaluate.Request) (evaluate.Evaluation, bool, error) {
	f.started = append(f.started, r)
	if f.startErr != nil {
		return evaluate.Evaluation{}, false, f.startErr
	}
	return f.view.Evaluation, f.created, nil
}

func (f *fakeEvaluations) Get(_ context.Context, id string) (evaluate.View, error) {
	if id != f.view.ID {
		return evaluate.View{}, evaluate.ErrNotFound
	}
	return f.view, nil
}

func (f *fakeEvaluations) List(_ context.Context, imageID string) ([]evaluate.View, error) {
	f.listed = append(f.listed, imageID)
	return f.list, nil
}

func (f *fakeEvaluations) Active(context.Context) ([]evaluate.Evaluation, error) {
	return f.active, nil
}

func diffGroup(n int, sev scan.Severity) scan.DiffGroup {
	g := scan.DiffGroup{Rows: []scan.DiffRow{}}
	for i := range n {
		g.Rows = append(g.Rows, scan.DiffRow{Severity: sev, VulnerabilityID: "CVE-2024-" + string(rune('0'+i)), PkgName: "p"})
	}
	g.Counts.High = n
	return g
}

func succeededView() evaluate.View {
	cur, cand := "01900000-0000-7000-8000-0000000000c1", "01900000-0000-7000-8000-0000000000c2"
	db := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	fin := time.Date(2026, 12, 20, 10, 21, 40, 0, time.UTC)
	bob := "bob"
	return evaluate.View{
		Evaluation: evaluate.Evaluation{
			ID: evalID, ImageID: evalImage, Repository: "nginx", CurrentTag: "1.25.3", CandidateTag: "1.27.3",
			Status: evaluate.StatusSucceeded, CurrentScanID: &cur, CurrentScanReused: true, CandidateScanID: &cand,
			PulledSize: 187_000_000, Downloaded: true, QueuedAt: fin.Add(-time.Minute), FinishedAt: &fin,
		},
		Username: &bob,
		Result: &evaluate.Result{
			CurrentScan:   scan.JobView{Job: scan.Job{ID: cur, DBUpdatedAt: &db}},
			CandidateScan: scan.JobView{Job: scan.Job{ID: cand, DBUpdatedAt: &db}},
			Comparison:    scan.Comparison{Fixed: diffGroup(7, scan.SeverityHigh), New: diffGroup(1, scan.SeverityMedium), Still: diffGroup(0, scan.SeverityLow)},
		},
	}
}

func newEvalEnv(t *testing.T, f *fakeEvaluations) *authEnv {
	t.Helper()
	return newAuthServerDeps(t, fakeRuntime{info: dockerInfo}, func(d *Deps) { d.Evaluations = f })
}

const evalBody = `{"imageId":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","ref":"nginx:1.25.3","tag":"1.27.3"}`

func TestEvaluationsCreate_Created(t *testing.T) {
	f := &fakeEvaluations{created: true, view: evaluate.View{Evaluation: evaluate.Evaluation{
		ID: evalID, ImageID: evalImage, Repository: "nginx", CurrentTag: "1.25.3", CandidateTag: "1.27.3",
		Status: evaluate.StatusQueued, QueuedAt: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC),
	}, BlockedBy: "1.25.5"}}
	e := newEvalEnv(t, f)
	rec := e.do(http.MethodPost, "/api/evaluations", evalBody, withCookie(e.adminToken(t)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{`"created":true`, `"status":"queued"`, `"step":null`, `"blockedBy":"1.25.5"`,
		`"registry":"Docker Hub"`, `"wouldFix":null`, `"error":null`} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %s: %s", want, body)
		}
	}
	if len(f.started) != 1 || f.started[0].Tag != "1.27.3" || f.started[0].Ref != "nginx:1.25.3" || f.started[0].UserID == "" {
		t.Fatalf("started = %+v", f.started)
	}
}

func TestEvaluationsCreate_ExistingIs200(t *testing.T) {
	f := &fakeEvaluations{view: evaluate.View{Evaluation: evaluate.Evaluation{ID: evalID, Status: evaluate.StatusRunning, Step: evaluate.StepPull}}}
	e := newEvalEnv(t, f)
	rec := e.do(http.MethodPost, "/api/evaluations", evalBody, withCookie(e.adminToken(t)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"created":false`) || !strings.Contains(rec.Body.String(), `"step":"pull"`) {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
}

func TestEvaluationsCreate_Errors(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		code int
		want string
	}{
		"bad tag":     {&evaluate.BadRequestError{Field: "tag", Reason: "x"}, http.StatusBadRequest, `{"error":"invalid_request","field":"tag"}`},
		"bad ref":     {&evaluate.BadRequestError{Field: "ref", Reason: "x"}, http.StatusBadRequest, `"field":"ref"`},
		"image gone":  {engine.ErrImageNotFound, http.StatusNotFound, `"image_not_found"`},
		"runtime off": {errors.Join(engine.ErrUnavailable, errors.New("dial")), http.StatusServiceUnavailable, `runtime_unavailable`},
		"db broken":   {errors.New("disk I/O"), http.StatusInternalServerError, `"internal"`},
	} {
		e := newEvalEnv(t, &fakeEvaluations{startErr: tc.err})
		rec := e.do(http.MethodPost, "/api/evaluations", evalBody, withCookie(e.adminToken(t)))
		if rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s: %d %s, want %d %s", name, rec.Code, rec.Body, tc.code, tc.want)
		}
	}
}

func TestEvaluationsCreate_BadBody(t *testing.T) {
	e := newEvalEnv(t, &fakeEvaluations{})
	if rec := e.do(http.MethodPost, "/api/evaluations", `{"imageId":1}`, withCookie(e.adminToken(t))); rec.Code != http.StatusBadRequest {
		t.Fatalf("code = %d", rec.Code)
	}
}

func TestEvaluations_SignedOut(t *testing.T) {
	e := newEvalEnv(t, &fakeEvaluations{})
	for _, req := range [][2]string{{http.MethodPost, "/api/evaluations"}, {http.MethodGet, "/api/evaluations?imageId=" + evalImage}, {http.MethodGet, "/api/evaluations/" + evalID}} {
		body := ""
		if req[0] == http.MethodPost {
			body = evalBody
		}
		if rec := e.do(req[0], req[1], body); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s = %d, want 401", req[0], req[1], rec.Code)
		}
	}
}

func TestEvaluationsGet_DetailHasRows(t *testing.T) {
	e := newEvalEnv(t, &fakeEvaluations{view: succeededView()})
	rec := e.do(http.MethodGet, "/api/evaluations/"+evalID, "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	type group struct {
		Total int
		Rows  []compareRowJSON
	}
	out := decodeInto[struct {
		WouldFix, WouldIntroduce, StillPresent group
		DBUpdatedAt                            dbDatesJSON
		TriggeredBy                            string
		CurrentScanReused                      bool
	}](t, rec.Body.Bytes())
	if out.WouldFix.Total != 7 || len(out.WouldFix.Rows) != 5 || out.WouldIntroduce.Total != 1 ||
		len(out.WouldIntroduce.Rows) != 1 || out.StillPresent.Rows == nil || out.DBUpdatedAt.Current == nil ||
		out.TriggeredBy != "bob" || !out.CurrentScanReused {
		t.Fatalf("body = %s", rec.Body)
	}
}

func TestEvaluationsGet_RowsParameter(t *testing.T) {
	e := newEvalEnv(t, &fakeEvaluations{view: succeededView()})
	tok := e.adminToken(t)
	for query, want := range map[string]int{"": 5, "?rows=all": 7, "?rows=6": 5} {
		rec := e.do(http.MethodGet, "/api/evaluations/"+evalID+query, "", withCookie(tok))
		if rec.Code != http.StatusOK {
			t.Fatalf("%q: code = %d %s", query, rec.Code, rec.Body)
		}
		out := decodeInto[struct {
			WouldFix struct{ Rows []compareRowJSON }
		}](t, rec.Body.Bytes())
		if len(out.WouldFix.Rows) != want {
			t.Errorf("%q: %d rows, want %d", query, len(out.WouldFix.Rows), want)
		}
	}
}

func TestEvaluationsGet_NotFound(t *testing.T) {
	e := newEvalEnv(t, &fakeEvaluations{view: succeededView()})
	tok := e.adminToken(t)
	for _, id := range []string{"01900000-0000-7000-8000-0000000000ff", "not-a-uuid"} {
		if rec := e.do(http.MethodGet, "/api/evaluations/"+id, "", withCookie(tok)); rec.Code != http.StatusNotFound {
			t.Errorf("%s: code = %d", id, rec.Code)
		}
	}
}

func TestEvaluationsList_CountsOnly(t *testing.T) {
	f := &fakeEvaluations{list: []evaluate.View{succeededView()}}
	e := newEvalEnv(t, f)
	tok := e.adminToken(t)
	rec := e.do(http.MethodGet, "/api/evaluations?imageId="+evalImage, "", withCookie(tok))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	out := decodeInto[EvaluationsListBody](t, rec.Body.Bytes())
	if len(out.Evaluations) != 1 || out.Evaluations[0].WouldFix.Total != 7 || len(out.Evaluations[0].WouldFix.Rows) != 0 ||
		out.Evaluations[0].WouldFix.Counts.High != 7 {
		t.Fatalf("body = %s", rec.Body)
	}
	if len(f.listed) != 1 || f.listed[0] != evalImage {
		t.Fatalf("listed %v", f.listed)
	}
	if rec := e.do(http.MethodGet, "/api/evaluations?imageId=nginx", "", withCookie(tok)); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad image id: code = %d", rec.Code)
	}
}

func TestEvaluationJSON_FailedAndProgress(t *testing.T) {
	scanID := "01900000-0000-7000-8000-0000000000c2"
	failed := toEvaluationJSON(evaluate.View{Evaluation: evaluate.Evaluation{
		Repository: "ghcr.io/acme/api", CurrentTag: "1", Status: evaluate.StatusFailed, Step: evaluate.StepCandidateScan,
		ErrorCode: evaluate.CodeScanFailed, Error: "boom", CandidateScanID: &scanID,
	}}, 5)
	if failed.Error == nil || failed.Error.Code != "scan_failed" || failed.FailedScanID == nil || *failed.FailedScanID != scanID ||
		failed.Registry != "ghcr.io" {
		t.Fatalf("failed = %+v", failed)
	}
	running := toEvaluationJSON(evaluate.View{Evaluation: evaluate.Evaluation{Repository: "localhost:5000/app", CurrentTag: "1",
		Status: evaluate.StatusRunning, Step: evaluate.StepPull}, Progress: &engine.PullProgress{Current: 1, Total: 2, Layers: 3}}, 5)
	if running.Progress == nil || running.Progress.Total != 2 || running.Error != nil || running.Registry != "localhost:5000" {
		t.Fatalf("running = %+v", running)
	}
}
