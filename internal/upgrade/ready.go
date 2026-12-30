package upgrade

import (
	"context"
	"errors"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
)

// Prober is the part of the engine WaitReady uses.
type Prober interface {
	ProbeContainer(ctx context.Context, idOrName string) (engine.ContainerProbe, error)
}

// Readiness says when a new container counts as ready.
type Readiness struct {
	HasHealth     bool
	Within        time.Duration // the limit
	StayUp        time.Duration // how long one without a healthcheck must stay up
	ProbeInterval time.Duration
	// WaitOutUnhealthy keeps waiting when the container reports unhealthy, for
	// one that may still be busy starting.
	WaitOutUnhealthy bool
}

// WaitReady returns nil once container id is ready: healthy, or, without a
// healthcheck, running for StayUp in a row. Its errors are sentences for the
// user, or ctx's.
func WaitReady(ctx context.Context, eng Prober, id string, r Readiness) error {
	started := time.Now()
	var upSince time.Time // zero while not known to be running
	tick := time.NewTicker(r.ProbeInterval)
	defer tick.Stop()
	for {
		p, err := eng.ProbeContainer(ctx, id)
		switch {
		case errors.Is(err, engine.ErrContainerNotFound):
			return reason("The new container was removed.")
		case err != nil:
			upSince = time.Time{} // engine trouble: keep asking until the limit
		case p.RestartCount > 0 || p.State == "restarting":
			return reason("The new container kept restarting.")
		case p.State == "exited" || p.State == "dead":
			return reasonf("The new container exited with code %d.", p.ExitCode)
		case p.State != "running":
			return reasonf("The new container is no longer running (%s).", p.State)
		case r.HasHealth && p.Health == "healthy":
			return nil
		case r.HasHealth && p.Health == "unhealthy" && !r.WaitOutUnhealthy:
			return reason("The new container became unhealthy.")
		case r.HasHealth:
		case upSince.IsZero():
			upSince = time.Now()
		case time.Since(upSince) >= r.StayUp:
			return nil
		}
		if time.Since(started) >= r.Within {
			if r.HasHealth {
				return reasonf("The new container wasn’t healthy within %s.", inWords(r.Within))
			}
			return reasonf("The new container wasn’t running within %s.", inWords(r.Within))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}
