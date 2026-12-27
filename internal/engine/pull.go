package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/jsonstream"
	"github.com/moby/moby/client"
)

// PullTimeout bounds one pull. It isn't ListTimeout: large images take minutes.
const PullTimeout = 30 * time.Minute

// pullProgressEvery throttles progress callbacks.
const pullProgressEvery = 500 * time.Millisecond

// PullProgress is a pull's progress so far. Total is 0 until a layer reports
// its size; Podman reports sizes for some layers only, and none for layers it
// copies without a "Downloading" message.
type PullProgress struct {
	Current, Total     int64 // bytes downloaded / to download, over layers that reported a size
	Layers, LayersDone int   // distinct layers seen / finished or already present
}

// PullResult is the pulled image.
type PullResult struct {
	ImageID    string // "sha256:…"
	Size       int64  // bytes on disk
	Downloaded bool   // false when nothing had to be downloaded (already on the host)
}

// PullCode classifies a failed pull.
type PullCode string

const (
	PullNotFound     PullCode = "not_found"
	PullUnauthorized PullCode = "unauthorized"
	PullRateLimited  PullCode = "rate_limited"
	PullUnreachable  PullCode = "unreachable"
	PullNoSpace      PullCode = "no_space"
	PullFailed       PullCode = "failed"
)

// PullError is a pull the engine refused or failed: its own message, classified.
type PullError struct {
	Code    PullCode
	Message string
}

func (e *PullError) Error() string { return "pull: " + e.Message }

// PullImage pulls ref ("nginx:1.27.3") for the host's platform and returns
// the pulled image. progress, if not nil, is called as the engine reports
// layers (at most every 500 ms, and once at the end). A failure the engine
// reports, in its HTTP answer or in the stream, is a *PullError; a broken
// connection to the engine is ErrUnavailable. A pull is not retried.
func (c *Client) PullImage(ctx context.Context, ref string, progress func(PullProgress)) (PullResult, error) {
	ctx, cancel := context.WithTimeout(ctx, PullTimeout)
	defer cancel()
	api, _, err := c.conn(ctx)
	if err != nil {
		return PullResult{}, err
	}
	resp, err := api.ImagePull(ctx, ref, client.ImagePullOptions{})
	if err != nil {
		return PullResult{}, c.pullFailure(ctx, api, err)
	}
	defer resp.Close()

	t := &pullTracker{}
	last := time.Time{}
	for msg, err := range resp.JSONMessages(ctx) {
		if err != nil {
			return PullResult{}, c.pullFailure(ctx, api, err)
		}
		if msg.Error != nil {
			return PullResult{}, classifyPull(msg.Error.Message)
		}
		if t.add(msg) && progress != nil && time.Since(last) >= pullProgressEvery {
			progress(t.progress())
			last = time.Now()
		}
	}
	if progress != nil {
		progress(t.progress())
	}

	img, err := api.ImageInspect(ctx, ref)
	if err != nil {
		return PullResult{}, c.pullFailure(ctx, api, err)
	}
	return PullResult{ImageID: img.InspectResponse.ID, Size: img.InspectResponse.Size, Downloaded: t.downloaded}, nil
}

// LocalImageID returns the ID of the image ref ("nginx:1.27.3") names on the
// host; ok is false when the engine has no such image.
func (c *Client) LocalImageID(ctx context.Context, ref string) (string, bool, error) {
	var id string
	err := c.do(ctx, func(ctx context.Context, api *client.Client) error {
		img, err := api.ImageInspect(ctx, ref)
		if err != nil {
			return err
		}
		id = img.InspectResponse.ID
		return nil
	})
	switch {
	case err == nil:
		return id, true, nil
	case cerrdefs.IsNotFound(err):
		return "", false, nil
	}
	return "", false, err
}

// pullFailure turns an error from the pull request into ErrUnavailable (the
// engine couldn't be reached) or a *PullError (the engine answered).
func (c *Client) pullFailure(ctx context.Context, api *client.Client, err error) error {
	if err = c.fail(ctx, api, err); isUnavailable(err) {
		return err
	}
	var pe *PullError
	if errors.As(err, &pe) {
		return err
	}
	pe = classifyPull(err.Error())
	switch {
	case cerrdefs.IsNotFound(err):
		pe.Code = PullNotFound
	case cerrdefs.IsUnauthorized(err), cerrdefs.IsPermissionDenied(err):
		pe.Code = PullUnauthorized
	}
	return pe
}

// classifyPull maps an engine's pull error message onto a PullCode. Docker
// and Podman both pass the registry's words through.
func classifyPull(msg string) *PullError {
	m := strings.ToLower(msg)
	code := PullFailed
	switch {
	case strings.Contains(m, "toomanyrequests") || strings.Contains(m, "429") || strings.Contains(m, "rate limit"):
		code = PullRateLimited
	case strings.Contains(m, "no space left on device"):
		code = PullNoSpace
	case strings.Contains(m, "manifest unknown") || strings.Contains(m, "not found") || strings.Contains(m, "name unknown"):
		code = PullNotFound
	case strings.Contains(m, "unauthorized") || strings.Contains(m, "denied") || strings.Contains(m, "authentication required"):
		code = PullUnauthorized
	case strings.Contains(m, "dial tcp") || strings.Contains(m, "no such host") || strings.Contains(m, "i/o timeout") ||
		strings.Contains(m, "tls handshake") || strings.Contains(m, "connection refused") || strings.Contains(m, "network is unreachable"):
		code = PullUnreachable
	}
	return &PullError{Code: code, Message: msg}
}

// pullTracker folds a pull's JSON messages into PullProgress.
type pullTracker struct {
	order      []string
	layers     map[string]*layerState
	downloaded bool
}

type layerState struct {
	current, total int64
	done           bool
}

// layerStatuses are the statuses that name a layer in their id. Others
// ("Pulling from …" carries the tag as id, "Digest: …", "Status: …") don't.
var layerStatuses = map[string]bool{
	"Pulling fs layer": true, "Waiting": true, "Downloading": true, "Verifying Checksum": true,
	"Download complete": true, "Extracting": true, "Pull complete": true, "Already exists": true,
}

// add records one message and reports whether the progress changed.
func (t *pullTracker) add(m jsonstream.Message) bool {
	if m.ID == "" || !layerStatuses[m.Status] {
		return false
	}
	if t.layers == nil {
		t.layers = map[string]*layerState{}
	}
	l, ok := t.layers[m.ID]
	if !ok {
		l = &layerState{}
		t.layers[m.ID] = l
		t.order = append(t.order, m.ID)
	}
	switch m.Status {
	case "Downloading":
		if m.Progress != nil && m.Progress.Total > 0 {
			l.current, l.total = m.Progress.Current, m.Progress.Total
			if m.Progress.Current > 0 {
				t.downloaded = true
			}
		}
	case "Download complete", "Pull complete", "Already exists":
		l.current = l.total
		l.done = true
	}
	return true
}

func (t *pullTracker) progress() PullProgress {
	var p PullProgress
	for _, id := range t.order {
		l := t.layers[id]
		p.Layers++
		p.Current += l.current
		p.Total += l.total
		if l.done || (l.total > 0 && l.current == l.total) {
			p.LayersDone++
		}
	}
	return p
}

// String is for logs.
func (p PullProgress) String() string {
	return fmt.Sprintf("%d/%d bytes, %d/%d layers", p.Current, p.Total, p.LayersDone, p.Layers)
}
