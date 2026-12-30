package selfupdate

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/minhducnguyen189/dctri/internal/registry"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestNewest(t *testing.T) {
	tags := []string{"edge", "latest", "1.0", "1.0.0", "1.9.0", "1.10.0", "1.11.0-rc1", "v3.0.0", "2.0"}
	for current, want := range map[string]string{
		"1.0.0": "1.10.0", "1.10.0": "", "2.0.0": "", "dev": "", "edge-1a2b3c4": "", "1.0": "",
	} {
		if got := newest(current, tags); got != want {
			t.Errorf("newest(%q) = %q, want %q", current, got, want)
		}
	}
}

type fakeTags struct {
	tags  []string
	err   error
	calls int
}

func (f *fakeTags) Tags(_ context.Context, ref string, refresh bool) (registry.Result, error) {
	f.calls++
	if ref != ImageRef || !refresh {
		return registry.Result{}, errors.New("unexpected request")
	}
	return registry.Result{List: registry.List{Tags: f.tags}}, f.err
}

func TestChecker_KeepsLastResultOnFailure(t *testing.T) {
	reg := &fakeTags{tags: []string{"1.2.0"}}
	c := &Checker{Registry: reg, Current: "1.1.0", Enabled: true, Logger: quiet}
	c.check(context.Background())
	reg.err = errors.New("offline")
	c.check(context.Background())
	if got := c.Latest(); got != "1.2.0" {
		t.Errorf("latest = %q", got)
	}
}

func TestChecker_NoRequestWhenOffOrNotARelease(t *testing.T) {
	reg := &fakeTags{}
	(&Checker{Registry: reg, Current: "1.1.0", Enabled: false, Logger: quiet}).Run(context.Background())
	(&Checker{Registry: reg, Current: "dev", Enabled: true, Logger: quiet}).Run(context.Background())
	if reg.calls != 0 {
		t.Errorf("%d requests", reg.calls)
	}
}
