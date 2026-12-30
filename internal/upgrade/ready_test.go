package upgrade

import (
	"context"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
)

// probes answers with each state in turn, then repeats the last.
type probes []engine.ContainerProbe

func (p *probes) ProbeContainer(context.Context, string) (engine.ContainerProbe, error) {
	now := (*p)[0]
	if len(*p) > 1 {
		*p = (*p)[1:]
	}
	return now, nil
}

func TestWaitReady_WaitsOutUnhealthy(t *testing.T) {
	seq := func() *probes {
		return &probes{{State: "running", Health: "unhealthy"}, {State: "running", Health: "healthy"}}
	}
	r := Readiness{HasHealth: true, Within: time.Minute, ProbeInterval: time.Millisecond}
	if err := WaitReady(context.Background(), seq(), "x", r); err == nil {
		t.Error("unhealthy should end the wait by default")
	}
	r.WaitOutUnhealthy = true
	if err := WaitReady(context.Background(), seq(), "x", r); err != nil {
		t.Errorf("err = %v, want nil once healthy", err)
	}
}
