package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

// ActionTimeout bounds one container action, inspect included. It is a
// backstop: Stop and Restart wait for the container's own stop timeout.
const ActionTimeout = 2 * time.Minute

var (
	// ErrContainerNotFound means the engine has no container with that ID.
	ErrContainerNotFound = errors.New("container not found")
	// ErrContainerRunning means a remove was refused because the container
	// is running, paused or restarting: it must be stopped first.
	ErrContainerRunning = errors.New("container is running")
)

// ActionError is a failure the engine reported for a container action, such
// as "port is already allocated". Message is the engine's own text.
type ActionError struct{ Message string }

func (e *ActionError) Error() string { return e.Message }

// daemonPrefix starts every error message the SDK builds from an engine answer.
const daemonPrefix = "Error response from daemon: "

// StartContainer starts a created or exited container. Starting a running
// one is not an error (the engine answers 304).
func (c *Client) StartContainer(ctx context.Context, id string) (ContainerRef, error) {
	return c.act(ctx, id, false, func(ctx context.Context, api *client.Client) error {
		_, err := api.ContainerStart(ctx, id, client.ContainerStartOptions{})
		return err
	})
}

// StopContainer stops a container with the engine's default timeout. An
// engine error is only logged when the container did stop: Podman reports a
// failed network cleanup as a failed stop.
func (c *Client) StopContainer(ctx context.Context, id string) (ContainerRef, error) {
	return c.act(ctx, id, false, func(ctx context.Context, api *client.Client) error {
		_, err := api.ContainerStop(ctx, id, client.ContainerStopOptions{}) // Timeout nil: engine default
		if err == nil {
			return nil
		}
		res, inspectErr := api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if inspectErr != nil || inspectedRef(res.Container).State != "exited" {
			return err
		}
		slog.Warn("container stopped, but the engine reported an error", "container", id, "err", err)
		return nil
	})
}

// RestartContainer restarts a container with the engine's default timeout.
func (c *Client) RestartContainer(ctx context.Context, id string) (ContainerRef, error) {
	return c.act(ctx, id, false, func(ctx context.Context, api *client.Client) error {
		_, err := api.ContainerRestart(ctx, id, client.ContainerRestartOptions{})
		return err
	})
}

// RemoveContainer removes a stopped container, keeping its volumes.
func (c *Client) RemoveContainer(ctx context.Context, id string) (ContainerRef, error) {
	return c.act(ctx, id, true, func(ctx context.Context, api *client.Client) error {
		_, err := api.ContainerRemove(ctx, id, client.ContainerRemoveOptions{})
		return err
	})
}

// act inspects the container, refuses a remove of a live one, then runs fn.
func (c *Client) act(ctx context.Context, id string, removing bool, fn func(context.Context, *client.Client) error) (ContainerRef, error) {
	var ref ContainerRef
	err := c.runAction(ctx, func(ctx context.Context, api *client.Client) error {
		res, err := api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err != nil {
			return err
		}
		ref = inspectedRef(res.Container)
		if removing {
			switch ref.State {
			case "running", "paused", "restarting":
				return ErrContainerRunning
			}
		}
		return fn(ctx, api)
	})
	return ref, err
}

// actionErr maps act's errors: our own refusals and transport failures pass
// through, a missing container is ErrContainerNotFound, hitting the timeout
// (which do reports as unavailable) and anything else the engine says
// become *ActionError.
func actionErr(ctx context.Context, err error, timeout time.Duration, timedOut bool) error {
	switch {
	case err == nil, errors.Is(err, ErrContainerRunning), errors.Is(err, ErrImageInUse), errors.Is(err, ErrNotRunning):
		return err
	case ctx.Err() != nil:
		return ctx.Err() // the caller gave up (request cancelled)
	case timedOut:
		return &ActionError{Message: fmt.Sprintf("timed out after %s", timeout)}
	case isUnavailable(err):
		return err
	case cerrdefs.IsNotFound(err):
		return fmt.Errorf("%w: %v", ErrContainerNotFound, err)
	}
	return &ActionError{Message: strings.TrimPrefix(err.Error(), daemonPrefix)}
}
