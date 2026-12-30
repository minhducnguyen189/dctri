package engine

import (
	"context"
	"errors"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

const (
	// HelperLabel marks the container that replaces dctri during an update.
	// Its value is the update's id.
	HelperLabel = "io.dctri.self-update"
	// HelperSuffix is appended to dctri's container name for the helper's.
	HelperSuffix = "-dctri-update"

	imageVersionLabel = "org.opencontainers.image.version"
)

// StartHelper starts a container that runs cmd from the image container self
// runs, with self's environment, user, mounts and security options, and no
// network. The id is also returned when it was created but didn't start.
func (c *Client) StartHelper(ctx context.Context, self, updateID string, cmd []string) (string, error) {
	info, err := c.Info(ctx)
	if err != nil {
		return "", err
	}
	var id string
	err = c.runAction(ctx, func(ctx context.Context, api *client.Client) error {
		res, err := api.ContainerInspect(ctx, self, client.ContainerInspectOptions{})
		if err != nil {
			return err
		}
		in := res.Container
		if in.Config == nil || in.HostConfig == nil {
			return errors.New("the engine returned no configuration for this container")
		}
		img, err := api.ImageInspect(ctx, fullImageID(in.Image))
		if err != nil {
			return err
		}
		spec := carryOver(in, img.InspectResponse, info.Kind == Podman)
		created, err := api.ContainerCreate(ctx, helperOptions(spec, inspectedRef(in).Name, fullImageID(in.Image), updateID, cmd))
		if err != nil {
			return err
		}
		id = created.ID
		_, err = api.ContainerStart(ctx, id, client.ContainerStartOptions{})
		return err
	})
	return id, err
}

// helperOptions keeps only what the helper needs. The labels are left out
// because Compose would take the helper for one of its own containers.
func helperOptions(spec createSpec, name, imageID, updateID string, cmd []string) client.ContainerCreateOptions {
	from := spec.host
	host := &container.HostConfig{
		Binds: from.Binds, Mounts: from.Mounts, VolumesFrom: from.VolumesFrom,
		SecurityOpt: from.SecurityOpt, UsernsMode: from.UsernsMode, Privileged: from.Privileged, GroupAdd: from.GroupAdd,
		NetworkMode:   "none",
		RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyUnlessStopped},
	}
	return client.ContainerCreateOptions{
		Name: name + HelperSuffix, Image: imageID, HostConfig: host,
		Config: &container.Config{
			Env: spec.config.Env, User: spec.config.User, Cmd: cmd,
			Labels:      map[string]string{HelperLabel: updateID},
			Healthcheck: &container.HealthConfig{Test: []string{"NONE"}},
		},
	}
}

// Helpers returns the ids of every update helper, running or not.
func (c *Client) Helpers(ctx context.Context) ([]string, error) {
	var ids []string
	err := c.runAction(ctx, func(ctx context.Context, api *client.Client) error {
		res, err := api.ContainerList(ctx, client.ContainerListOptions{All: true})
		if err != nil {
			return err
		}
		for _, ct := range res.Items {
			if ct.Labels[HelperLabel] != "" {
				ids = append(ids, ct.ID)
			}
		}
		return nil
	})
	return ids, err
}

// ImageVersion returns the version label of an image on the host, "" without one.
func (c *Client) ImageVersion(ctx context.Context, ref string) (string, error) {
	var version string
	err := c.runAction(ctx, func(ctx context.Context, api *client.Client) error {
		img, err := api.ImageInspect(ctx, ref)
		if err == nil && img.Config != nil {
			version = img.Config.Labels[imageVersionLabel]
		}
		return err
	})
	return version, err
}

// TagImage makes ref name the image imageID.
func (c *Client) TagImage(ctx context.Context, imageID, ref string) error {
	return c.runAction(ctx, func(ctx context.Context, api *client.Client) error {
		_, err := api.ImageTag(ctx, client.ImageTagOptions{Source: imageID, Target: ref})
		return err
	})
}
