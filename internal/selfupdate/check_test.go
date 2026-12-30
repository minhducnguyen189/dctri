package selfupdate

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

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

func TestChecker_NoRequestWhenOffOrNotARelease(t *testing.T) {
	reg := &fakeTags{}
	(&Checker{Registry: reg, Current: "1.1.0", Enabled: false, Logger: quiet}).Run(context.Background())
	(&Checker{Registry: reg, Current: "dev", Enabled: true, Logger: quiet}).Run(context.Background())
	if reg.calls != 0 {
		t.Errorf("%d requests", reg.calls)
	}
}

func TestChecker_CheckNow(t *testing.T) {
	at := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	reg := &fakeTags{tags: []string{"1.2.0"}}
	// Off only stops the automatic check: this one was asked for.
	c := &Checker{Registry: reg, Current: "1.1.0", Enabled: false, Logger: quiet, Now: func() time.Time { return at }}
	if !c.CheckedAt().IsZero() {
		t.Errorf("checked at %v before any check", c.CheckedAt())
	}
	if err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c.Latest() != "1.2.0" || !c.CheckedAt().Equal(at) {
		t.Errorf("latest = %q, checked at %v", c.Latest(), c.CheckedAt())
	}

	reg.err = errors.New("offline")
	c.Now = func() time.Time { return at.Add(time.Hour) }
	if err := c.Check(context.Background()); !errors.Is(err, reg.err) {
		t.Errorf("err = %v", err)
	}
	if c.Latest() != "1.2.0" || !c.CheckedAt().Equal(at) {
		t.Errorf("after a failure: latest = %q, checked at %v", c.Latest(), c.CheckedAt())
	}
}

func TestChecker_CheckNowRefusesOtherBuilds(t *testing.T) {
	reg := &fakeTags{}
	for _, v := range []string{"dev", "edge-1a2b3c4"} {
		c := &Checker{Registry: reg, Current: v, Enabled: true, Logger: quiet}
		if err := c.Check(context.Background()); !errors.Is(err, ErrNotRelease) {
			t.Errorf("%s: err = %v", v, err)
		}
	}
	if reg.calls != 0 {
		t.Errorf("%d requests", reg.calls)
	}
}
