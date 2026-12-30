package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
)

func TestStartHelper(t *testing.T) {
	for _, kind := range []string{"docker", "podman"} {
		t.Run(kind, func(t *testing.T) {
			e := newUpgradeEngine(t, kind)
			e.in.Config.Env = append(e.in.Config.Env, "DCTRI_DATA_DIR=/data")
			e.in.HostConfig.Binds = []string{"/run/engine.sock:/var/run/docker.sock"}
			e.in.HostConfig.SecurityOpt = []string{"label=disable"}
			started := false
			e.extra = map[string]http.HandlerFunc{
				"/containers/" + otherHex + "/start": func(w http.ResponseWriter, _ *http.Request) {
					started = true
					w.WriteHeader(http.StatusNoContent)
				},
			}
			id, err := e.client(t).StartHelper(context.Background(), webHex, "update-1", []string{"self-update"})
			if err != nil || id != otherHex || !started {
				t.Fatalf("id = %q, started = %v, err = %v", id, started, err)
			}
			if !slices.ContainsFunc(e.calls, func(c string) bool { return strings.HasSuffix(c, "/containers/create?name=web-dctri-update") }) {
				t.Errorf("calls = %v", e.calls)
			}
			var got struct {
				container.Config
				HostConfig container.HostConfig
			}
			if err := json.Unmarshal(e.body["/containers/create"], &got); err != nil {
				t.Fatal(err)
			}
			if got.Image != fullImageID(e.in.Image) || !slices.Equal(got.Cmd, []string{"self-update"}) {
				t.Errorf("image %q, cmd %v", got.Image, got.Cmd)
			}
			if len(got.Labels) != 1 || got.Labels[HelperLabel] != "update-1" {
				t.Errorf("labels = %v, want only the helper's", got.Labels)
			}
			if !slices.Contains(got.Env, "DCTRI_DATA_DIR=/data") || !slices.Equal(got.Healthcheck.Test, []string{"NONE"}) {
				t.Errorf("env %v, healthcheck %v", got.Env, got.Healthcheck)
			}
			h := got.HostConfig
			if h.NetworkMode != "none" || len(h.PortBindings) != 0 || h.RestartPolicy.Name != container.RestartPolicyUnlessStopped {
				t.Errorf("host config = %+v", h)
			}
			if !slices.Equal(h.Binds, e.in.HostConfig.Binds) || !slices.Equal(h.SecurityOpt, []string{"label=disable"}) {
				t.Errorf("binds %v, security %v", h.Binds, h.SecurityOpt)
			}
		})
	}
}

func TestHelpers(t *testing.T) {
	e := newUpgradeEngine(t, "docker")
	helper := summary(otherHex, "web-dctri-update", "none")
	helper.Labels = map[string]string{HelperLabel: "update-1"}
	e.others = []container.Summary{helper, summary(strings.Repeat("d", 64), "db", "bridge")}
	ids, err := e.client(t).Helpers(context.Background())
	if err != nil || !slices.Equal(ids, []string{otherHex}) {
		t.Errorf("ids = %v, err = %v", ids, err)
	}
}

func TestImageVersionAndTag(t *testing.T) {
	e := newUpgradeEngine(t, "docker")
	var tagged string
	e.extra = map[string]http.HandlerFunc{
		"/images/" + img27 + "/json": jsonRoute(`{"Id":"` + img27 + `","Config":{"Labels":{"org.opencontainers.image.version":"1.2.0"}}}`),
		"/images/" + img24 + "/tag": func(w http.ResponseWriter, r *http.Request) {
			tagged = r.URL.Query().Get("repo") + ":" + r.URL.Query().Get("tag")
			w.WriteHeader(http.StatusCreated)
		},
	}
	c := e.client(t)
	if v, err := c.ImageVersion(context.Background(), img27); err != nil || v != "1.2.0" {
		t.Errorf("version = %q, err = %v", v, err)
	}
	if v, err := c.ImageVersion(context.Background(), img24); err != nil || v != "" {
		t.Errorf("without a label: version = %q, err = %v", v, err)
	}
	if err := c.TagImage(context.Background(), img24, "ghcr.io/minhducnguyen189/dctri:latest"); err != nil || tagged != "ghcr.io/minhducnguyen189/dctri:latest" {
		t.Errorf("tagged %q, err = %v", tagged, err)
	}
}
