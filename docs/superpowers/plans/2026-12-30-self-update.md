# dctri Self-Update Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Tell users about new dctri releases, and let the admin update dctri in one click, with a rollback that includes the database.

**Architecture:** dctri compares its version with its tags on ghcr.io. An update pulls `:latest`, closes the API gate and starts a helper container from the current image. The helper stops dctri, copies the database, recreates the container on the new image with the existing upgrade code, and finishes or rolls back. Both sides share a JSON state file in the data volume.

**Tech Stack:** Go 1.27 (moby client v0.6, modernc SQLite), Angular 22 with Material and Vitest, Docker or Podman.

**Spec:** [docs/designs/self-update.html](../../designs/self-update.html). Read it first.

## Where this code comes from

The code below was written and run as a prototype in a throwaway copy of the repository, on top of commit `72fe6ff`. For each of tasks 1 to 9, the tests and linters passed with only the tasks before it applied. On Podman 5.7, a 0.9.0 build updated itself to the published 1.0.0, and the smoke script passed. Two things were different there: the script's failing test image was built from Python instead of Alpine, because Docker Hub couldn't be reached, and Podman's healthchecks were triggered by hand. **Docker was not tested**, and neither was the UI in a real browser.

## Global Constraints

- Only stable three-part versions count: `1.2.0`, not `1.2`, `1.2.0-rc1`, `edge` or `dev`.
- Only a container created from `ghcr.io/minhducnguyen189/dctri:latest` can be updated in one click. Everything else is notify only.
- Only the admin can start an update, or see its errors and logs.
- `DCTRI_UPDATE_CHECK=false` means no request for the check leaves the host.
- The helper has no network, no ports and none of dctri's labels.
- State file format 1 may gain fields but never change or lose one: an old helper and a new dctri share it.
- Ids are UUIDv7 text from `internal/ids`.
- UI texts use typographic apostrophes (`’`), as the existing ones do.
- **Never retag or remove `ghcr.io/minhducnguyen189/dctri:latest` in the developer's own Podman store:** the container `dctri_dctri_1` there uses it. Task 11 shows how to test in a separate store.

## Before you start

Work on a new branch. The current one, `feature/cve-comparison-and-theme-switch`, holds other work that isn't in `main` yet, and `app-shell` changes there too, so branch from it:

```bash
git switch -c feature/self-update feature/cve-comparison-and-theme-switch
```

Blocks marked `diff` show changes to existing files; apply them by hand or with `git apply`-style tools after adding the file header. Line numbers are those of commit `72fe6ff` plus the earlier tasks.

## Files

| File | Responsibility |
| --- | --- |
| `internal/db/rollback.go` | Copy the database, put the copy back |
| `internal/upgrade/ready.go` | Wait until a new container is ready (shared with container upgrades) |
| `internal/engine/selfupdate.go` | Helper container, image version label, tagging |
| `internal/selfupdate/state.go` | The state file |
| `internal/selfupdate/check.go` | Find the newest release |
| `internal/selfupdate/helper.go` | Replace dctri, finish or roll back (runs in the helper) |
| `internal/selfupdate/service.go` | Eligibility, pull, handover, reporting (runs in dctri) |
| `internal/httpapi/selfupdate.go` | `GET` and `POST /api/update` |
| `cmd/dctri/` | `self-update` command, gate, wiring |
| `web/src/app/core/update/` | Update state in the browser |
| `web/src/app/shell/update-dialog.*` | The dialog; `app-shell.*` gets the sidebar entry |
| `scripts/smoke-self-update.sh` | End-to-end check of the helper |

---

### Task 1: Copy the database and put it back

A finished copy appears under its final name in one rename, so a half-written one is never mistaken for it. Putting it back drops the newer version’s write-ahead log first; SQLite would otherwise apply it to the old data.

**Files:**
- Create: `internal/db/rollback.go`
- Test: `internal/db/rollback_test.go`

**Interfaces:**
- Consumes: `db.Snapshot(ctx, src, dst string, omit ...string) (int, error)`, `syncDir(dir string) error`.
- Produces: `db.Copy(ctx context.Context, live, dst string) error`; `db.PutBack(live, src string) error`, which returns an `fs.ErrNotExist` error and changes nothing when `src` is missing.

- [ ] **Step 1: Write the failing tests**

Create `internal/db/rollback_test.go`:

```go
package db

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestCopyAndPutBack(t *testing.T) {
	ctx := context.Background()
	conn, live := migrated(t)
	mustExec(t, conn, `INSERT INTO app_meta (key, value) VALUES ('who', 'old')`)
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	saved := filepath.Join(t.TempDir(), "saved.db")
	if err := os.WriteFile(saved+".partial", []byte("cut short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Copy(ctx, live, saved); err != nil {
		t.Fatal(err)
	}

	// The newer version changes the data and dies with its log on disk.
	newer, err := Open(ctx, live)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, newer, `UPDATE app_meta SET value = 'new' WHERE key = 'who'`)
	mustExec(t, newer, `CREATE TABLE added_later (x TEXT)`)
	wal, err := os.ReadFile(live + "-wal")
	if err != nil || len(wal) == 0 {
		t.Fatalf("no write-ahead log to leave behind: %v", err)
	}
	if err := newer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(live+"-wal", wal, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := PutBack(live, saved); err != nil {
		t.Fatal(err)
	}
	back, err := Open(ctx, live)
	if err != nil {
		t.Fatal(err)
	}
	defer back.Close()
	if got := scanString(t, back, `SELECT value FROM app_meta WHERE key = 'who'`); got != "old" {
		t.Errorf("who = %q, want old", got)
	}
	if got := scanString(t, back, `SELECT count(*) FROM sqlite_master WHERE name = 'added_later'`); got != "0" {
		t.Error("the newer version's table is still there")
	}
}

func TestPutBack_WithoutACopyChangesNothing(t *testing.T) {
	live := filepath.Join(t.TempDir(), "dctri.db")
	for _, path := range []string{live, live + "-wal"} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := PutBack(live, live+".missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
	if _, err := os.Stat(live + "-wal"); err != nil {
		t.Errorf("the log of a database in use was removed: %v", err)
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/db`

Expected: FAIL. `undefined: Copy` and `undefined: PutBack`.

- [ ] **Step 3: Implement**

Create `internal/db/rollback.go`:

```go
package db

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Copy writes a complete copy of the database at live to dst, replacing an
// earlier one. dst only ever holds a finished copy: it is written beside it
// first. Both must be in the same filesystem as their directory.
func Copy(ctx context.Context, live, dst string) error {
	partial := dst + ".partial"
	for _, path := range []string{partial, dst} {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("copy database: %w", err)
		}
	}
	if _, err := Snapshot(ctx, live, partial); err != nil {
		return errors.Join(err, removeIfExists(partial))
	}
	if err := syncFile(partial); err != nil {
		return fmt.Errorf("copy database: %w", err)
	}
	if err := os.Rename(partial, dst); err != nil {
		return fmt.Errorf("copy database: %w", err)
	}
	return syncDir(filepath.Dir(dst))
}

// PutBack moves the copy at src over the database at live, which nothing may
// have open. The live database's write-ahead log goes first: it belongs to the
// data that is dropped. When src doesn't exist it changes nothing and returns
// an fs.ErrNotExist error, so it can be repeated after a crash.
func PutBack(live, src string) error {
	if _, err := os.Stat(src); err != nil {
		return fmt.Errorf("put database back: %w", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := removeIfExists(live + suffix); err != nil {
			return fmt.Errorf("put database back: %w", err)
		}
	}
	if err := os.Rename(src, live); err != nil {
		return fmt.Errorf("put database back: %w", err)
	}
	return syncDir(filepath.Dir(live))
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func syncFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
```

- [ ] **Step 4: Run the tests and linters**

Run: `go test ./internal/db`

Expected: PASS.

Run: `gofmt -l internal; go vet ./internal/db && go tool staticcheck ./internal/db`

Expected: no output.

- [ ] **Step 5: Commit**

```bash
git add internal/db/rollback.go internal/db/rollback_test.go
git commit -m "Feat: Copy the database and put it back"
```

---

### Task 2: Share the readiness wait

Move `waitReady` out of the upgrade service unchanged, and add one option: a new dctri may report unhealthy while it migrates a large database.

**Files:**
- Create: `internal/upgrade/ready.go`
- Test: `internal/upgrade/ready_test.go`
- Modify: `internal/upgrade/run.go`

**Interfaces:**
- Consumes: `engine.ContainerProbe`, and `reason`, `reasonf` and `inWords` in `internal/upgrade/run.go`.
- Produces: `upgrade.WaitReady(ctx, eng Prober, id string, r Readiness) error`; `upgrade.Readiness{HasHealth, Within, StayUp, ProbeInterval, WaitOutUnhealthy}`.

- [ ] **Step 1: Write the failing tests**

Create `internal/upgrade/ready_test.go`:

```go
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
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/upgrade`

Expected: FAIL. `undefined: WaitReady`.

- [ ] **Step 3: Implement**

Create `internal/upgrade/ready.go`:

```go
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
```

Modify `internal/upgrade/run.go`:

```diff
@@ -68,5 +68,7 @@ func (s *Service) replace(ctx context.Context, u *Upgrade, plan *engine.UpgradeP
 		return err
 	}
-	return s.waitReady(ctx, *u)
+	return WaitReady(ctx, s.engine, id, Readiness{
+		HasHealth: u.HasHealth, Within: u.ReadyWithin, StayUp: s.StayUp, ProbeInterval: s.ProbeInterval,
+	})
 }
 
@@ -99,48 +101,4 @@ func message(err error) string {
 }
 
-// waitReady returns nil once the new container is ready: healthy, or, without
-// a healthcheck, running for StayUp in a row.
-func (s *Service) waitReady(ctx context.Context, u Upgrade) error {
-	started := time.Now()
-	var upSince time.Time // zero while not known to be running
-	tick := time.NewTicker(s.ProbeInterval)
-	defer tick.Stop()
-	for {
-		p, err := s.engine.ProbeContainer(ctx, u.NewContainerID)
-		switch {
-		case errors.Is(err, engine.ErrContainerNotFound):
-			return reason("The new container was removed.")
-		case err != nil:
-			upSince = time.Time{} // engine trouble: keep asking until the limit
-		case p.RestartCount > 0 || p.State == "restarting":
-			return reason("The new container kept restarting.")
-		case p.State == "exited" || p.State == "dead":
-			return reasonf("The new container exited with code %d.", p.ExitCode)
-		case p.State != "running":
-			return reasonf("The new container is no longer running (%s).", p.State)
-		case u.HasHealth && p.Health == "healthy":
-			return nil
-		case u.HasHealth && p.Health == "unhealthy":
-			return reason("The new container became unhealthy.")
-		case u.HasHealth:
-		case upSince.IsZero():
-			upSince = time.Now()
-		case time.Since(upSince) >= s.StayUp:
-			return nil
-		}
-		if time.Since(started) >= u.ReadyWithin {
-			if u.HasHealth {
-				return reasonf("The new container wasn’t healthy within %s.", inWords(u.ReadyWithin))
-			}
-			return reasonf("The new container wasn’t running within %s.", inWords(u.ReadyWithin))
-		}
-		select {
-		case <-ctx.Done():
-			return ctx.Err()
-		case <-tick.C:
-		}
-	}
-}
-
 // inWords is d as the dialog shows it: "60 seconds", "2 minutes 10 seconds".
 func inWords(d time.Duration) string {
```

- [ ] **Step 4: Run the tests and linters**

Run: `go test ./internal/upgrade`

Expected: PASS.

Run: `gofmt -l internal; go vet ./internal/upgrade && go tool staticcheck ./internal/upgrade`

Expected: no output.

- [ ] **Step 5: Commit**

```bash
git add internal/upgrade/ready.go internal/upgrade/ready_test.go internal/upgrade/run.go
git commit -m "Refactor: Share the readiness wait of upgrades"
```

---

### Task 3: Start an update helper container

The helper’s settings come from dctri’s container through `carryOver`, then everything it doesn’t need is dropped. These methods stay off the `engine.Runtime` interface, so existing fakes don’t change.

**Files:**
- Create: `internal/engine/selfupdate.go`
- Test: `internal/engine/selfupdate_test.go`

**Interfaces:**
- Consumes: `carryOver`, `runAction`, `fullImageID` and `inspectedRef` in `internal/engine`.
- Produces: on `*engine.Client`: `StartHelper(ctx, self, updateID string, cmd []string) (string, error)`, `Helpers(ctx) ([]string, error)`, `ImageVersion(ctx, ref string) (string, error)`, `TagImage(ctx, imageID, ref string) error`; constants `HelperLabel`, `HelperSuffix`.

- [ ] **Step 1: Write the failing tests**

Create `internal/engine/selfupdate_test.go`:

```go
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
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/engine`

Expected: FAIL. `undefined: HelperLabel` and missing methods on `*Client`.

- [ ] **Step 3: Implement**

Create `internal/engine/selfupdate.go`:

```go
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
```

- [ ] **Step 4: Run the tests and linters**

Run: `go test ./internal/engine`

Expected: PASS.

Run: `gofmt -l internal; go vet ./internal/engine && go tool staticcheck ./internal/engine`

Expected: no output.

- [ ] **Step 5: Commit**

```bash
git add internal/engine/selfupdate.go internal/engine/selfupdate_test.go
git commit -m "Feat: Start an update helper container"
```

---

### Task 4: State file and release check

The state is a file because the database is stopped, copied and possibly replaced during an update.

**Files:**
- Create: `internal/selfupdate/check.go`
- Test: `internal/selfupdate/check_test.go`
- Create: `internal/selfupdate/state.go`
- Test: `internal/selfupdate/state_test.go`

**Interfaces:**
- Consumes: `registry.ParseVersion`, `registry.Version.Compare`, `registry.Result`.
- Produces: `State`, `Status*`, `Step*`, `Store{Dir}`, `NewStore(dataDir string) Store`, `Store.Load() (State, error)` (`ErrNoState`), `Store.Save(State) error`, `Store.DatabaseCopy() string`; `Repository`, `ImageRef`, `ReleaseURL(version string) string`, `newer(version, current string) bool`, `Checker{Registry, Current, Enabled, Logger}` with `Run(ctx)` and `Latest() string`.

- [ ] **Step 1: Write the failing tests**

Create `internal/selfupdate/check_test.go`:

```go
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
```

Create `internal/selfupdate/state_test.go`:

```go
package selfupdate

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestStore(t *testing.T) {
	s := NewStore(t.TempDir())
	if _, err := s.Load(); !errors.Is(err, ErrNoState) {
		t.Fatalf("err = %v, want ErrNoState", err)
	}
	if err := s.Save(State{ID: "x", Step: StepPulling}); err != nil {
		t.Fatal(err)
	}
	if st, err := s.Load(); err != nil || st.ID != "x" || st.Format != 1 {
		t.Errorf("st = %+v, err = %v", st, err)
	}
	if fi, err := os.Stat(s.file()); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, err = %v", fi.Mode(), err)
	}
	if left, _ := filepath.Glob(filepath.Join(s.Dir, "*.tmp")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	for _, bad := range []string{`{"format":1,"id"`, `{"format":2}`, ``} {
		if err := os.WriteFile(s.file(), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Load(); err == nil || errors.Is(err, ErrNoState) {
			t.Errorf("%q: err = %v, want a read error", bad, err)
		}
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/selfupdate`

Expected: FAIL. The package has no non-test files yet, so every name is undefined.

- [ ] **Step 3: Implement**

Create `internal/selfupdate/check.go`:

```go
package selfupdate

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/minhducnguyen189/dctri/internal/registry"
)

const (
	// Repository is where dctri's releases are published.
	Repository = "ghcr.io/minhducnguyen189/dctri"
	// ImageRef is the only tag that can be updated in one click.
	ImageRef = Repository + ":latest"

	releaseURL = "https://github.com/minhducnguyen189/dctri/releases/tag/v"
	checkEvery = 24 * time.Hour
)

// ReleaseURL is the page with a version's release notes.
func ReleaseURL(version string) string { return releaseURL + version }

// stable parses a release version, "1.2.0". "1.2", "1.2.0-rc1", "v1.2.0",
// "dev" and "edge-1a2b3c4" are not.
func stable(v string) (registry.Version, bool) {
	p, ok := registry.ParseVersion(v)
	return p, ok && !p.V && p.Suffix == "" && len(p.Parts) == 3
}

// newer reports whether version is a release after current, also a release.
func newer(version, current string) bool {
	v, ok := stable(version)
	c, cok := stable(current)
	return ok && cok && v.Compare(c) > 0
}

// newest returns the highest release in tags after current, or "".
func newest(current string, tags []string) string {
	best := ""
	for _, t := range tags {
		if newer(t, current) && (best == "" || newer(t, best)) {
			best = t
		}
	}
	return best
}

// Tags is registry.Service in production.
type Tags interface {
	Tags(ctx context.Context, ref string, refresh bool) (registry.Result, error)
}

// Checker looks for a newer release at startup and once a day.
type Checker struct {
	Registry Tags
	Current  string
	Enabled  bool
	Logger   *slog.Logger

	mu     sync.Mutex
	latest string
}

// Latest is the newest release after the running version, or "".
func (c *Checker) Latest() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.latest
}

// Run checks until ctx ends. It makes no request when the check is disabled
// or the running version isn't a release.
func (c *Checker) Run(ctx context.Context) {
	if _, ok := stable(c.Current); !ok || !c.Enabled {
		return
	}
	tick := time.NewTicker(checkEvery)
	defer tick.Stop()
	for {
		c.check(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (c *Checker) check(ctx context.Context) {
	res, err := c.Registry.Tags(ctx, ImageRef, true)
	if err != nil {
		if ctx.Err() == nil {
			c.Logger.Warn("could not check for a new dctri version", "err", err)
		}
		return // keep what the last check found
	}
	latest := newest(c.Current, res.List.Tags)
	c.mu.Lock()
	changed := latest != c.latest
	c.latest = latest
	c.mu.Unlock()
	if changed && latest != "" {
		c.Logger.Info("a new dctri version is available", "current", c.Current, "latest", latest)
	}
}
```

Create `internal/selfupdate/state.go`:

```go
// Package selfupdate finds newer dctri releases and replaces dctri's own
// container with one. dctri can't outlive its own stop, so it pulls the image
// and then hands over to a helper container (Helper), which reports through a
// state file in the data volume.
package selfupdate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Status is where an update stands.
type Status string

const (
	StatusRunning        Status = "running"
	StatusSucceeded      Status = "succeeded"
	StatusFailed         Status = "failed" // dctri was never stopped
	StatusRolledBack     Status = "rolled_back"
	StatusRollbackFailed Status = "rollback_failed"
)

// Step is what a running update is doing, or the last thing it did. It is
// saved before it is carried out.
type Step string

const (
	StepPulling   Step = "pulling"
	StepHandover  Step = "handover" // the helper starts and plans; dctri still runs
	StepStopping  Step = "stopping"
	StepCopying   Step = "copying"
	StepCreating  Step = "creating"
	StepStarting  Step = "starting"
	StepWaiting   Step = "waiting"
	StepFinishing Step = "finishing"
)

// State is the state file. Two versions of dctri read it, so fields may be
// added to format 1 but not changed.
type State struct {
	Format         int    `json:"format"`
	ID             string `json:"id"` // UUIDv7
	From           string `json:"from"`
	To             string `json:"to"`
	Status         Status `json:"status"`
	Step           Step   `json:"step"`
	ImageRef       string `json:"imageRef"` // what the container is created from
	ContainerName  string `json:"containerName"`
	OldContainerID string `json:"oldContainerId"`
	NewContainerID string `json:"newContainerId"` // "" until created
	OldImageID     string `json:"oldImageId"`
	NewImageID     string `json:"newImageId"` // "" until pulled
	// RestoringDatabase is saved before the copy is moved back, so a missing
	// copy then means that it was.
	RestoringDatabase bool       `json:"restoringDatabase"`
	Error             string     `json:"error"`
	RollbackError     string     `json:"rollbackError"`
	LogTail           string     `json:"logTail"` // the new container's last lines
	UserID            string     `json:"userId"`
	Username          string     `json:"username"`
	StartedAt         time.Time  `json:"startedAt"`
	FinishedAt        *time.Time `json:"finishedAt"`
	Recorded          bool       `json:"recorded"` // in the activity log
}

const format = 1

// ErrNoState means no update was ever started.
var ErrNoState = errors.New("no update")

// Store keeps the state file and the database copy.
type Store struct{ Dir string }

// NewStore returns the store inside dctri's data directory.
func NewStore(dataDir string) Store { return Store{Dir: filepath.Join(dataDir, "self-update")} }

// DatabaseCopy is where the database from before the update is kept.
func (s Store) DatabaseCopy() string { return filepath.Join(s.Dir, "dctri.db") }

func (s Store) file() string { return filepath.Join(s.Dir, "state.json") }

// Load reads the state. It returns ErrNoState when there is none.
func (s Store) Load() (State, error) {
	b, err := os.ReadFile(s.file())
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, ErrNoState
	}
	if err != nil {
		return State{}, fmt.Errorf("read update state: %w", err)
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		return State{}, fmt.Errorf("read update state: %w", err)
	}
	if st.Format != format {
		return State{}, fmt.Errorf("read update state: unknown format %d", st.Format)
	}
	return st, nil
}

// Save replaces the state file in one step, so a reader or a crash never
// sees half of it.
func (s Store) Save(st State) error {
	st.Format = format
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return fmt.Errorf("save update state: %w", err)
	}
	f, err := os.CreateTemp(s.Dir, "state-*.tmp") // mode 0600
	if err != nil {
		return fmt.Errorf("save update state: %w", err)
	}
	_, err = f.Write(b)
	err = errors.Join(err, f.Sync(), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), s.file())
	}
	if err != nil {
		return fmt.Errorf("save update state: %w", errors.Join(err, os.Remove(f.Name())))
	}
	return nil
}
```

- [ ] **Step 4: Run the tests and linters**

Run: `go test ./internal/selfupdate`

Expected: PASS.

Run: `gofmt -l internal; go vet ./internal/selfupdate && go tool staticcheck ./internal/selfupdate`

Expected: no output.

- [ ] **Step 5: Commit**

```bash
git add internal/selfupdate/check.go internal/selfupdate/check_test.go internal/selfupdate/state.go internal/selfupdate/state_test.go
git commit -m "Feat: Find newer dctri releases"
```

---

### Task 5: The helper: replace dctri and roll back

Every step is saved before it is carried out, and every action can be repeated. `TestHelper_InterruptedAnywhere` stops the helper before and after each change, for a good and a bad version, and requires the matching container **and** database afterwards. If it fails, fix the helper and not the test.

**Files:**
- Test: `internal/selfupdate/fake_test.go`
- Create: `internal/selfupdate/helper.go`
- Test: `internal/selfupdate/helper_test.go`

**Interfaces:**
- Consumes: Tasks 1 to 4; `upgrade.Engine`, `engine.UpgradePlan`.
- Produces: `Engine` interface; `NewHelper(eng Engine, store Store, dbPath string, logger *slog.Logger) *Helper`; `(*Helper).Run(ctx) error`; for the package: `removeHelpers(ctx, eng)`, `retag(ctx, eng, logger, st)`, `sleep(ctx, d) bool`, `failure`, `failed(what string, err error) error`.

- [ ] **Step 1: Write the failing tests**

Create `internal/selfupdate/fake_test.go`:

```go
package selfupdate

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/minhducnguyen189/dctri/internal/db"
	"github.com/minhducnguyen189/dctri/internal/engine"
)

var (
	oldID    = strings.Repeat("a", 64)
	newID    = strings.Repeat("b", 64)
	helperID = strings.Repeat("c", 64)
	oldImg   = "sha256:" + strings.Repeat("1", 64)
	newImg   = "sha256:" + strings.Repeat("2", 64)
)

// fakeEngine keeps containers in memory. before runs ahead of every call that
// changes something and can make it fail.
type fakeEngine struct {
	mu         sync.Mutex
	containers map[string]*engine.ContainerProbe
	helpers    []string
	tag        string // the image that :latest names
	version    string // of the new image
	src        engine.UpgradeSource
	srcErr     error
	calls      []string
	before     func(call string) error
	started    func(p *engine.ContainerProbe) // what starting the new container does
	onHelper   func()
}

func newFakeEngine() *fakeEngine {
	return &fakeEngine{
		containers: map[string]*engine.ContainerProbe{oldID: {ID: oldID, Name: "dctri", ImageID: oldImg, State: "running"}},
		tag:        oldImg, version: "1.2.0",
		src: engine.UpgradeSource{
			Container: engine.ContainerRef{ID: oldID, Name: "dctri", State: "running"},
			ConfigRef: ImageRef, Repository: Repository, ImageID: oldImg,
		},
		started: func(p *engine.ContainerProbe) { p.State, p.Health = "running", "healthy" },
	}
}

func (f *fakeEngine) call(name string) error {
	f.calls = append(f.calls, name)
	if f.before != nil {
		return f.before(name)
	}
	return nil
}

func (f *fakeEngine) find(idOrName string) *engine.ContainerProbe {
	for _, c := range f.containers {
		if c.ID == idOrName || c.Name == idOrName {
			return c
		}
	}
	return nil
}

func (f *fakeEngine) UpgradeSource(context.Context, string) (engine.UpgradeSource, error) {
	return f.src, f.srcErr
}

func (f *fakeEngine) PlanUpgrade(_ context.Context, id, ref, imageID string) (*engine.UpgradePlan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return &engine.UpgradePlan{
		Source: f.src, OldName: "dctri" + engine.OldSuffix,
		Target: engine.UpgradeOption{Ref: ref, ImageID: imageID, HasHealth: true},
	}, f.call("plan")
}

func (f *fakeEngine) CreateFromPlan(_ context.Context, p *engine.UpgradePlan) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("create"); err != nil {
		return "", err
	}
	if f.find("dctri") != nil {
		return "", &engine.ActionError{Message: "name in use"}
	}
	f.containers[newID] = &engine.ContainerProbe{ID: newID, Name: "dctri", ImageID: p.Target.ImageID, State: "created"}
	return newID, nil
}

func (f *fakeEngine) RenameContainer(_ context.Context, id, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("rename " + name); err != nil {
		return err
	}
	if f.find(name) != nil {
		return &engine.ActionError{Message: "name in use"}
	}
	f.containers[id].Name = name
	return nil
}

func (f *fakeEngine) ProbeContainer(_ context.Context, idOrName string) (engine.ContainerProbe, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c := f.find(idOrName); c != nil {
		return *c, nil
	}
	return engine.ContainerProbe{}, engine.ErrContainerNotFound
}

func (f *fakeEngine) ContainerLogTail(context.Context, string, int) (string, error) {
	return "last words\n", nil
}

func (f *fakeEngine) ForceRemoveContainer(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id == helperID {
		f.helpers = nil
		return nil
	}
	if err := f.call("force remove"); err != nil {
		return err
	}
	delete(f.containers, id)
	return nil
}

func (f *fakeEngine) StartContainer(_ context.Context, id string) (engine.ContainerRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("start " + id[:1]); err != nil {
		return engine.ContainerRef{}, err
	}
	c := f.containers[id]
	if c.State = "running"; id == newID {
		f.started(c)
	}
	return engine.ContainerRef{ID: id}, nil
}

func (f *fakeEngine) StopContainer(_ context.Context, id string) (engine.ContainerRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("stop"); err != nil {
		return engine.ContainerRef{}, err
	}
	f.containers[id].State = "exited"
	return engine.ContainerRef{ID: id}, nil
}

func (f *fakeEngine) RemoveContainer(_ context.Context, id string) (engine.ContainerRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("remove old"); err != nil {
		return engine.ContainerRef{}, err
	}
	if f.containers[id] == nil {
		return engine.ContainerRef{}, engine.ErrContainerNotFound
	}
	delete(f.containers, id)
	return engine.ContainerRef{ID: id}, nil
}

func (f *fakeEngine) PullImage(_ context.Context, _ string, progress func(engine.PullProgress)) (engine.PullResult, error) {
	progress(engine.PullProgress{Current: 5, Total: 10})
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("pull"); err != nil {
		return engine.PullResult{}, err
	}
	f.tag = newImg
	return engine.PullResult{ImageID: newImg}, nil
}

func (f *fakeEngine) ImageVersion(context.Context, string) (string, error) { return f.version, nil }

func (f *fakeEngine) TagImage(_ context.Context, imageID, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tag = imageID
	return nil
}

func (f *fakeEngine) StartHelper(context.Context, string, string, []string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("start helper"); err != nil {
		return "", err
	}
	f.helpers = []string{helperID}
	if f.onHelper != nil {
		f.onHelper()
	}
	return helperID, nil
}

func (f *fakeEngine) Helpers(context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.helpers, nil
}

// newDatabase creates a closed dctri database that says who = "old".
func newDatabase(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dctri.db")
	conn, err := db.Open(context.Background(), path)
	if err == nil {
		err = db.Migrate(context.Background(), conn, db.Migrations)
	}
	if err != nil {
		t.Fatal(err)
	}
	exec(t, conn, `INSERT INTO app_meta (key, value) VALUES ('who', 'old')`)
	return path
}

func exec(t *testing.T, conn *sql.DB, query string) {
	t.Helper()
	if _, err := conn.Exec(query); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
}

func changeDatabase(t *testing.T, path string) {
	t.Helper()
	conn, err := db.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, conn, `UPDATE app_meta SET value = 'new' WHERE key = 'who'`)
}

func whoIn(t *testing.T, path string) string {
	t.Helper()
	conn, err := db.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var who string
	if err := conn.QueryRow(`SELECT value FROM app_meta WHERE key = 'who'`).Scan(&who); err != nil {
		t.Fatal(err)
	}
	return who
}
```

Create `internal/selfupdate/helper_test.go`:

```go
package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
)

// newHelperTest returns a helper that was just handed an update, on a
// database that the new version changes as soon as it starts.
func newHelperTest(t *testing.T) (*Helper, *fakeEngine) {
	t.Helper()
	f := newFakeEngine()
	f.helpers, f.tag = []string{helperID}, newImg
	h := NewHelper(f, NewStore(t.TempDir()), newDatabase(t), quiet)
	h.ReadyWithin, h.StayUp = 50*time.Millisecond, time.Millisecond
	h.ProbeInterval, h.RetryInterval = time.Millisecond, time.Millisecond
	healthy := f.started
	f.started = func(p *engine.ContainerProbe) { changeDatabase(t, h.DBPath); healthy(p) }
	if err := h.Store.Save(State{
		ID: "u1", From: "1.1.0", To: "1.2.0", Status: StatusRunning, Step: StepHandover, ImageRef: ImageRef,
		ContainerName: "dctri", OldContainerID: oldID, OldImageID: oldImg, NewImageID: newImg,
	}); err != nil {
		t.Fatal(err)
	}
	return h, f
}

func (h *Helper) mustLoad(t *testing.T) State {
	t.Helper()
	st, err := h.Store.Load()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func wantUpdated(t *testing.T, h *Helper, f *fakeEngine) {
	t.Helper()
	c := f.containers[newID]
	if len(f.containers) != 1 || c == nil || c.State != "running" || c.Name != "dctri" || f.tag != newImg {
		t.Errorf("containers = %v, tag = %s", f.containers, f.tag)
	}
	if who := whoIn(t, h.DBPath); who != "new" {
		t.Errorf("database = %s, want the new version's", who)
	}
}

func wantOldBack(t *testing.T, h *Helper, f *fakeEngine) {
	t.Helper()
	c := f.containers[oldID]
	if len(f.containers) != 1 || c == nil || c.State != "running" || c.Name != "dctri" || f.tag != oldImg {
		t.Errorf("containers = %v, tag = %s", f.containers, f.tag)
	}
	if who := whoIn(t, h.DBPath); who != "old" {
		t.Errorf("database = %s, want the one from before the update", who)
	}
}

func wantNoLeftovers(t *testing.T, h *Helper, f *fakeEngine) {
	t.Helper()
	if _, err := os.Stat(h.Store.DatabaseCopy()); err == nil {
		t.Error("the database copy is still there")
	}
	if len(f.helpers) != 0 {
		t.Error("the helper didn't remove itself")
	}
}

func TestHelper_Updates(t *testing.T) {
	h, f := newHelperTest(t)
	if err := h.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := h.mustLoad(t); st.Status != StatusSucceeded || st.FinishedAt == nil || st.Error != "" {
		t.Errorf("state = %+v", st)
	}
	wantUpdated(t, h, f)
	wantNoLeftovers(t, h, f)
}

func TestHelper_NewVersionFails(t *testing.T) {
	for name, tc := range map[string]struct {
		state engine.ContainerProbe
		want  string
	}{
		"exits":           {engine.ContainerProbe{State: "exited", ExitCode: 3}, "exited with code 3"},
		"restarts":        {engine.ContainerProbe{State: "running", RestartCount: 1}, "kept restarting"},
		"stays unhealthy": {engine.ContainerProbe{State: "running", Health: "unhealthy"}, "wasn’t healthy within"},
	} {
		t.Run(name, func(t *testing.T) {
			h, f := newHelperTest(t)
			f.started = func(p *engine.ContainerProbe) {
				changeDatabase(t, h.DBPath)
				p.State, p.Health, p.ExitCode, p.RestartCount = tc.state.State, tc.state.Health, tc.state.ExitCode, tc.state.RestartCount
			}
			if err := h.Run(context.Background()); err != nil {
				t.Fatal(err)
			}
			st := h.mustLoad(t)
			if st.Status != StatusRolledBack || !strings.Contains(st.Error, tc.want) || st.LogTail != "last words" {
				t.Errorf("state = %+v", st)
			}
			wantOldBack(t, h, f)
			wantNoLeftovers(t, h, f)
		})
	}
}

// changes are the calls of a successful update that change something.
var changes = []string{"plan", "stop", "rename dctri-dctri-old", "create", "start b", "remove old"}

func TestHelper_EngineRefuses(t *testing.T) {
	for _, call := range changes {
		t.Run(call, func(t *testing.T) {
			h, f := newHelperTest(t)
			f.before = func(c string) error {
				if c == call {
					return &engine.ActionError{Message: "no"}
				}
				return nil
			}
			if err := h.Run(context.Background()); err != nil {
				t.Fatal(err)
			}
			st := h.mustLoad(t)
			switch call {
			case "plan":
				if st.Status != StatusFailed || f.containers[oldID].State != "running" || f.tag != oldImg {
					t.Errorf("state = %+v", st)
				}
			case "remove old": // the new version works; the old container stays
				if st.Status != StatusSucceeded || !strings.Contains(st.Error, "couldn’t be removed") || len(f.containers) != 2 {
					t.Errorf("state = %+v, containers = %v", st, f.containers)
				}
			default:
				if st.Status != StatusRolledBack || !strings.Contains(st.Error, "no") {
					t.Errorf("state = %+v", st)
				}
				wantOldBack(t, h, f)
			}
			wantNoLeftovers(t, h, f)
		})
	}
}

// interrupt runs h and ends it at the nth change, before or after that change
// took effect, as a reboot would. It reports whether there was an nth change.
func interrupt(t *testing.T, h *Helper, f *fakeEngine, n int, after bool) bool {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	seen := 0
	f.before = func(string) error {
		if seen++; after && seen == n {
			cancel() // this change still happens
		}
		if ctx.Err() != nil && (!after || seen > n) || !after && seen == n {
			cancel()
			return context.Canceled
		}
		return nil
	}
	err := h.Run(ctx)
	f.before = nil
	if seen >= n && err == nil {
		t.Fatalf("interrupted at change %d, but Run returned nil", n)
	}
	return seen >= n
}

func TestHelper_InterruptedAnywhere(t *testing.T) {
	for _, good := range []bool{true, false} {
		for _, after := range []bool{false, true} {
			for n := 1; ; n++ {
				h, f := newHelperTest(t)
				if !good {
					f.started = func(p *engine.ContainerProbe) { changeDatabase(t, h.DBPath); p.State = "exited" }
				}
				if !interrupt(t, h, f, n, after) {
					break
				}
				t.Run(fmt.Sprintf("good=%v/after=%v/%d", good, after, n), func(t *testing.T) {
					at := h.mustLoad(t).Step
					if err := h.Run(context.Background()); err != nil {
						t.Fatal(err)
					}
					st := h.mustLoad(t)
					switch {
					case st.Status == StatusSucceeded && good && (at == StepFinishing || at == StepHandover):
						wantUpdated(t, h, f)
					case st.Status == StatusRolledBack:
						wantOldBack(t, h, f)
					default:
						t.Errorf("interrupted at %s, ended as %+v", at, st)
					}
					wantNoLeftovers(t, h, f)
				})
			}
		}
	}
}

func TestHelper_WaitsForTheEngine(t *testing.T) {
	h, f := newHelperTest(t)
	f.started = func(p *engine.ContainerProbe) { p.State = "exited" }
	down := 3
	f.before = func(c string) error {
		if c == "start a" && down > 0 {
			down--
			return fmt.Errorf("%w: gone", engine.ErrUnavailable)
		}
		return nil
	}
	if err := h.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := h.mustLoad(t); st.Status != StatusRolledBack || down != 0 {
		t.Errorf("state = %+v", st)
	}
	wantOldBack(t, h, f)
}

func TestHelper_WithoutTheCopyRollbackFails(t *testing.T) {
	h, f := newHelperTest(t)
	f.started = func(p *engine.ContainerProbe) {
		p.State = "exited"
		if err := os.Remove(h.Store.DatabaseCopy()); err != nil {
			t.Error(err)
		}
	}
	if err := h.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := h.mustLoad(t); st.Status != StatusRollbackFailed || st.RollbackError == "" {
		t.Errorf("state = %+v", st)
	}
	if f.containers[oldID].State == "running" {
		t.Error("the old version was started on the newer database")
	}
}

func TestHelper_NothingToDo(t *testing.T) {
	h, f := newHelperTest(t)
	st := h.mustLoad(t)
	st.Status = StatusSucceeded
	h.save(st)
	if err := h.Run(context.Background()); err != nil || len(f.calls) != 0 || len(f.helpers) != 0 {
		t.Errorf("err = %v, calls = %v, helpers = %v", err, f.calls, f.helpers)
	}
	if err := NewHelper(f, NewStore(t.TempDir()), h.DBPath, quiet).Run(context.Background()); !errors.Is(err, ErrNoState) {
		t.Errorf("without a state file: err = %v", err)
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/selfupdate`

Expected: FAIL. `undefined: NewHelper`.

- [ ] **Step 3: Implement**

Create `internal/selfupdate/helper.go`:

```go
package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/minhducnguyen189/dctri/internal/db"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/upgrade"
)

const (
	readyWithin = 5 * time.Minute // a new version may have to migrate a large database
	logLines    = 50
)

// Engine is the part of engine.Client an update uses.
type Engine interface {
	upgrade.Engine
	PullImage(ctx context.Context, ref string, progress func(engine.PullProgress)) (engine.PullResult, error)
	ImageVersion(ctx context.Context, ref string) (string, error)
	TagImage(ctx context.Context, imageID, ref string) error
	StartHelper(ctx context.Context, self, updateID string, cmd []string) (string, error)
	Helpers(ctx context.Context) ([]string, error)
}

// Helper replaces the dctri container. It runs in its own container, on
// dctri's data volume. It can be stopped at any point and run again.
type Helper struct {
	Engine Engine
	Store  Store
	DBPath string
	Logger *slog.Logger
	Now    func() time.Time

	// Tests shorten these.
	ReadyWithin, StayUp, ProbeInterval, RetryInterval time.Duration
}

// NewHelper returns a Helper with production timings.
func NewHelper(eng Engine, store Store, dbPath string, logger *slog.Logger) *Helper {
	return &Helper{
		Engine: eng, Store: store, DBPath: dbPath, Logger: logger, Now: time.Now,
		ReadyWithin: readyWithin, StayUp: upgrade.DefaultStayUp,
		ProbeInterval: upgrade.DefaultProbeInterval, RetryInterval: upgrade.DefaultRetryInterval,
	}
}

// Run carries out the update in the state file, or finishes one that was
// interrupted, then removes its own container.
func (h *Helper) Run(ctx context.Context) error {
	st, err := h.Store.Load()
	if err != nil {
		return err
	}
	if st.Status == StatusRunning {
		switch {
		case st.Step == StepPulling:
			return errors.New("the update has not been handed over")
		case st.Step == StepFinishing:
			h.finish(ctx, st)
		case st.Step == StepHandover:
			h.update(ctx, st)
		default:
			h.rollBack(ctx, st, "The update was interrupted.")
		}
	}
	if ctx.Err() != nil {
		return ctx.Err() // continues when the container starts again
	}
	return removeHelpers(ctx, h.Engine)
}

func (h *Helper) update(ctx context.Context, st State) {
	// dctri still runs, and the plan needs it to.
	plan, err := h.Engine.PlanUpgrade(ctx, st.OldContainerID, st.ImageRef, st.NewImageID)
	if err != nil {
		if ctx.Err() == nil {
			st.Error = "The update couldn’t be prepared: " + err.Error()
			h.retag(ctx, st)
			h.end(ctx, st, StatusFailed)
		}
		return
	}
	if err := h.replace(ctx, &st, plan); err != nil {
		if ctx.Err() == nil {
			h.rollBack(ctx, st, err.Error())
		}
		return
	}
	h.finish(ctx, st)
}

// replace runs the steps up to a healthy new container.
func (h *Helper) replace(ctx context.Context, st *State, plan *engine.UpgradePlan) error {
	if err := h.step(st, StepStopping); err != nil {
		return err
	}
	if _, err := h.Engine.StopContainer(ctx, st.OldContainerID); err != nil {
		return failed("dctri couldn’t be stopped", err)
	}

	if err := h.step(st, StepCopying); err != nil {
		return err
	}
	if err := db.Copy(ctx, h.DBPath, h.Store.DatabaseCopy()); err != nil {
		return failed("The database couldn’t be copied", err)
	}

	if err := h.step(st, StepCreating); err != nil {
		return err
	}
	if err := h.Engine.RenameContainer(ctx, st.OldContainerID, plan.OldName); err != nil {
		return failed("The old container couldn’t be renamed", err)
	}
	id, err := h.Engine.CreateFromPlan(ctx, plan)
	st.NewContainerID = id // also set when a network couldn't be joined
	if err != nil {
		return failed("The new container couldn’t be created", err)
	}

	if err := h.step(st, StepStarting); err != nil {
		return err
	}
	if _, err := h.Engine.StartContainer(ctx, id); err != nil {
		return failed("The new container couldn’t be started", err)
	}

	if err := h.step(st, StepWaiting); err != nil {
		return err
	}
	return upgrade.WaitReady(ctx, h.Engine, id, upgrade.Readiness{
		HasHealth: plan.Target.HasHealth, Within: h.ReadyWithin, StayUp: h.StayUp, ProbeInterval: h.ProbeInterval, WaitOutUnhealthy: true,
	})
}

func (h *Helper) step(st *State, step Step) error {
	next := *st
	next.Step = step
	if err := h.Store.Save(next); err != nil {
		return failed("The update’s progress couldn’t be saved", err)
	}
	*st = next
	h.Logger.Info("updating dctri", "update", st.ID, "step", step)
	return nil
}

// finish removes the old container, which the new version no longer needs.
func (h *Helper) finish(ctx context.Context, st State) {
	if st.Step != StepFinishing {
		if err := h.step(&st, StepFinishing); err != nil {
			h.rollBack(ctx, st, err.Error())
			return
		}
	}
	err := h.persist(ctx, func() error {
		_, err := h.Engine.RemoveContainer(ctx, st.OldContainerID)
		return err
	})
	if ctx.Err() != nil {
		return
	}
	if err != nil && !errors.Is(err, engine.ErrContainerNotFound) {
		h.Logger.Warn("the old container is still there", "container", st.OldContainerID, "err", err)
		st.Error = "The old container couldn’t be removed: " + err.Error()
	}
	h.dropCopy()
	h.end(ctx, st, StatusSucceeded)
}

// rollBack brings the old container and its database back. It repeats while
// the engine can't be reached.
func (h *Helper) rollBack(ctx context.Context, st State, why string) {
	if st.Error == "" { // else an interrupted rollback already knows why
		st.Error = why
		h.save(st)
	}
	h.Logger.Warn("rolling the update back", "update", st.ID, "step", st.Step, "reason", st.Error)
	err := h.persist(ctx, func() error { return h.restore(ctx, &st) })
	switch {
	case ctx.Err() != nil:
	case err != nil:
		st.RollbackError = err.Error()
		h.end(ctx, st, StatusRollbackFailed)
	default:
		h.end(ctx, st, StatusRolledBack)
	}
}

func (h *Helper) restore(ctx context.Context, st *State) error {
	old, err := h.Engine.ProbeContainer(ctx, st.OldContainerID)
	if errors.Is(err, engine.ErrContainerNotFound) {
		return errors.New("the original container no longer exists")
	}
	if err != nil {
		return err
	}

	fresh, err := h.findNew(ctx, *st)
	if err != nil {
		return err
	}
	if fresh != "" {
		if st.LogTail == "" {
			tail, err := h.Engine.ContainerLogTail(ctx, fresh, logLines)
			if err != nil {
				h.Logger.Warn("log lines of the new container not read", "err", err)
			}
			st.LogTail = strings.TrimSpace(tail)
			h.save(*st)
		}
		if err := h.Engine.ForceRemoveContainer(ctx, fresh); err != nil && !errors.Is(err, engine.ErrContainerNotFound) {
			return err
		}
	}

	// Only a new version that was started can have changed the database.
	if st.Step == StepStarting || st.Step == StepWaiting || st.Step == StepFinishing {
		if err := h.putDatabaseBack(st); err != nil {
			return err
		}
	} else {
		h.dropCopy()
	}

	h.retag(ctx, *st)
	if old.Name != st.ContainerName {
		if err := h.Engine.RenameContainer(ctx, old.ID, st.ContainerName); err != nil {
			return err
		}
	}
	if _, err := h.Engine.StartContainer(ctx, old.ID); err != nil {
		return err
	}
	if old, err = h.Engine.ProbeContainer(ctx, old.ID); err != nil {
		return err
	}
	if old.State != "running" {
		return fmt.Errorf("the original container started but is now %s (exit code %d)", old.State, old.ExitCode)
	}
	return nil
}

func (h *Helper) putDatabaseBack(st *State) error {
	before := st.RestoringDatabase
	if !before {
		st.RestoringDatabase = true
		if err := h.Store.Save(*st); err != nil {
			return err
		}
	}
	err := db.PutBack(h.DBPath, h.Store.DatabaseCopy())
	if before && errors.Is(err, fs.ErrNotExist) {
		return nil // done before the helper was interrupted
	}
	return err
}

// findNew returns the id of the container this update created, "" if there is
// none: the saved one, else (created but not saved) the one that has dctri's
// name and runs the new image.
func (h *Helper) findNew(ctx context.Context, st State) (string, error) {
	name := st.NewContainerID
	if name == "" {
		name = st.ContainerName
	}
	p, err := h.Engine.ProbeContainer(ctx, name)
	switch {
	case errors.Is(err, engine.ErrContainerNotFound):
		return "", nil
	case err != nil:
		return "", err
	case p.ID == st.NewContainerID:
		return p.ID, nil
	case p.ID == st.OldContainerID, p.Name != st.ContainerName:
		return "", nil
	case p.ImageID == st.NewImageID:
		return p.ID, nil
	}
	return "", fmt.Errorf("another container is now named “%s”", st.ContainerName)
}

// persist repeats fn while the engine can't be reached.
func (h *Helper) persist(ctx context.Context, fn func() error) error {
	for {
		err := fn()
		if !errors.Is(err, engine.ErrUnavailable) || ctx.Err() != nil {
			return err
		}
		h.Logger.Warn("waiting for the container runtime", "err", err)
		if !sleep(ctx, h.RetryInterval) {
			return err
		}
	}
}

// retag points the updated tag back at the old image: the next "compose up"
// would otherwise start the version that didn't work.
func (h *Helper) retag(ctx context.Context, st State) { retag(ctx, h.Engine, h.Logger, st) }

func retag(ctx context.Context, eng Engine, logger *slog.Logger, st State) {
	if st.NewImageID == "" {
		return
	}
	if err := eng.TagImage(ctx, st.OldImageID, st.ImageRef); err != nil {
		logger.Warn("the image tag still names the new version", "ref", st.ImageRef, "err", err)
	}
}

func (h *Helper) dropCopy() {
	if err := os.Remove(h.Store.DatabaseCopy()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		h.Logger.Warn("the database copy is still there", "err", err)
	}
}

func (h *Helper) save(st State) {
	if err := h.Store.Save(st); err != nil {
		h.Logger.Error("update state not saved", "err", err)
	}
}

// end stores how the update ended, trying again until the disk takes it.
func (h *Helper) end(ctx context.Context, st State, status Status) {
	now := h.Now().UTC()
	st.Status, st.FinishedAt = status, &now
	for {
		err := h.Store.Save(st)
		if err == nil {
			break
		}
		h.Logger.Error("update result not saved", "err", err)
		if !sleep(ctx, h.RetryInterval) {
			return
		}
	}
	h.Logger.Info("update finished", "update", st.ID, "status", status, "error", st.Error, "rollback_error", st.RollbackError)
}

// removeHelpers removes every helper container, the caller's own included.
func removeHelpers(ctx context.Context, eng Engine) error {
	ids, err := eng.Helpers(ctx)
	for _, id := range ids {
		if rerr := eng.ForceRemoveContainer(ctx, id); rerr != nil && !errors.Is(rerr, engine.ErrContainerNotFound) {
			err = errors.Join(err, rerr)
		}
	}
	return err
}

// sleep waits for d and returns false when ctx ended first.
func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// failure is why an update failed, as a sentence for the user.
type failure string

func (f failure) Error() string { return string(f) }

// failed joins what went wrong with the cause.
func failed(what string, err error) error { return failure(what + ": " + err.Error()) }
```

- [ ] **Step 4: Run the tests and linters**

Run: `go test ./internal/selfupdate`

Expected: PASS.

Run: `gofmt -l internal; go vet ./internal/selfupdate && go tool staticcheck ./internal/selfupdate`

Expected: no output.

- [ ] **Step 5: Commit**

```bash
git add internal/selfupdate/fake_test.go internal/selfupdate/helper.go internal/selfupdate/helper_test.go
git commit -m "Feat: Replace the dctri container and roll back"
```

---

### Task 6: dctri’s side: eligibility, pull and handover

dctri stays paused from the handover until the helper stops it. If the helper doesn’t start working within a minute, dctri lets requests in again; it was never stopped. Migration 0016 allows the new activity action.

**Files:**
- Modify: `internal/activity/activity.go`
- Test: `internal/db/db_test.go`
- Test: `internal/db/migrate_0016_test.go`
- Create: `internal/db/migrations/0016_self_update.sql`
- Create: `internal/selfupdate/service.go`
- Test: `internal/selfupdate/service_test.go`

**Interfaces:**
- Consumes: Task 5; `activity.Entry`, `ids.New`, `engine.PullProgress`.
- Produces: `New(root context.Context, cfg Config) *Service`; `(*Service).Status(ctx) Info`, `Start(ctx, userID, username string) error`, `Recover()`, `Wait()`; `Info{Current, Latest, Reason, Update, Progress}`; `Pauser` with `Pause(ctx) (resume func(), err error)`; `ErrNoUpdate`, `ErrRunning`, `ErrRestoring`, `*CannotError{Reason}`, `*BusyError{What}`; `Command`; `activity.DctriUpdate`.

- [ ] **Step 1: Write the failing tests**

Modify `internal/db/db_test.go`:

```diff
@@ -52,6 +52,6 @@ func TestMigrate_FreshDBAppliesAll(t *testing.T) {
 		t.Fatal("installed_at is empty")
 	}
-	if v, _ := CurrentVersion(ctx, conn); v != 15 {
-		t.Fatalf("CurrentVersion = %d, want 15", v)
+	if v, _ := CurrentVersion(ctx, conn); v != 16 {
+		t.Fatalf("CurrentVersion = %d, want 16", v)
 	}
 	for _, table := range []string{"users", "sessions", "login_failures", "login_lockouts", "scan_jobs", "scan_vulnerabilities", "candidate_evaluations"} {
@@ -87,6 +87,6 @@ func TestMigrate_IsIdempotentOnReopen(t *testing.T) {
 		t.Fatalf("installed_at changed: %q -> %q", first, second)
 	}
-	if v, _ := CurrentVersion(ctx, again); v != 15 {
-		t.Fatalf("CurrentVersion after reopen = %d, want 15", v)
+	if v, _ := CurrentVersion(ctx, again); v != 16 {
+		t.Fatalf("CurrentVersion after reopen = %d, want 16", v)
 	}
 }
```

Create `internal/db/migrate_0016_test.go`:

```go
package db

import (
	"context"
	"strings"
	"testing"
)

func TestMigrate_0016_SelfUpdate(t *testing.T) {
	conn, _ := openTemp(t)
	ctx := context.Background()
	if err := Migrate(ctx, conn, upTo(t, 15)); err != nil {
		t.Fatal(err)
	}
	const at = "2026-12-30T00:00:00.000Z"
	insert := func(id, action string) error {
		_, err := conn.ExecContext(ctx, `INSERT INTO activity (id, username, action, target_id, result, created_at)
			VALUES (?, 'alice', ?, '', 'ok', ?)`, id, action, at)
		return err
	}
	if err := insert("01900000-0000-7000-8000-000000000001", "container.upgrade"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, conn, Migrations); err != nil {
		t.Fatal(err)
	}
	var kept string
	if err := conn.QueryRowContext(ctx, `SELECT action FROM activity`).Scan(&kept); err != nil || kept != "container.upgrade" {
		t.Fatalf("kept = %q (%v), want the old row", kept, err)
	}
	for i, action := range []string{"image.prune", "dctri.update"} {
		if err := insert("01900000-0000-7000-8000-00000000001"+string(rune('0'+i)), action); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
	if err := insert("01900000-0000-7000-8000-000000000020", "dctri.bogus"); err == nil || !strings.Contains(err.Error(), "CHECK") {
		t.Errorf("bogus action: err = %v, want CHECK failure", err)
	}
}
```

Create `internal/selfupdate/service_test.go`:

```go
package selfupdate

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/activity"
	"github.com/minhducnguyen189/dctri/internal/engine"
)

type fakeActivity struct {
	mu      sync.Mutex
	entries []activity.Entry
	noUser  bool // the user was deleted
}

func (f *fakeActivity) Record(_ context.Context, e activity.Entry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.noUser && e.UserID != "" {
		return errors.New("FOREIGN KEY constraint failed")
	}
	f.entries = append(f.entries, e)
	return nil
}

type fakePauser struct {
	err             error
	paused, resumed bool
}

func (f *fakePauser) Pause(context.Context) (func(), error) {
	f.paused = f.err == nil
	return func() { f.resumed = true }, f.err
}

type serviceTest struct {
	*Service
	eng    *fakeEngine
	act    *fakeActivity
	pauser *fakePauser
	busy   string
	stop   context.CancelFunc
}

func newServiceTest(t *testing.T) *serviceTest {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	e := &serviceTest{eng: newFakeEngine(), act: &fakeActivity{}, pauser: &fakePauser{}, stop: cancel}
	e.Service = New(ctx, Config{
		Engine: e.eng, Store: NewStore(t.TempDir()), Activity: e.act, Pauser: e.pauser, SelfID: oldID, Current: "1.1.0", Logger: quiet,
		Checker: &Checker{Current: "1.1.0", latest: "1.2.0", Logger: quiet},
		Busy:    func(context.Context) (string, error) { return e.busy, nil },
	})
	e.HandoverWithin, e.PollInterval = 50*time.Millisecond, time.Millisecond
	t.Cleanup(func() { cancel(); e.Wait() })
	return e
}

func (e *serviceTest) state(t *testing.T) State {
	t.Helper()
	st, err := e.Store.Load()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// ended starts an update and returns how it ended.
func (e *serviceTest) ended(t *testing.T) State {
	t.Helper()
	if err := e.Start(context.Background(), "user-1", "alice"); err != nil {
		t.Fatal(err)
	}
	e.Wait()
	return e.state(t)
}

func TestStatus_Reasons(t *testing.T) {
	for want, change := range map[string]func(*serviceTest){
		"":                       func(*serviceTest) {},
		ReasonNotInContainer:     func(e *serviceTest) { e.SelfID = "" },
		ReasonRuntimeUnavailable: func(e *serviceTest) { e.eng.srcErr = engine.ErrUnavailable },
		ReasonContainerIDSet:     func(e *serviceTest) { e.ContainerIDSet = true },
		ReasonCustomImage:        func(e *serviceTest) { e.eng.src.Repository = "localhost/dctri" },
		ReasonPinned:             func(e *serviceTest) { e.eng.src.ConfigRef = Repository + ":1.1.0" },
		engine.BlockedSystemd:    func(e *serviceTest) { e.eng.src.Blocked = &engine.BlockedError{Code: engine.BlockedSystemd} },
	} {
		e := newServiceTest(t)
		change(e)
		if got := e.Status(context.Background()); got.Reason != want || got.Latest != "1.2.0" {
			t.Errorf("status = %+v, want reason %q", got, want)
		}
		err := e.Start(context.Background(), "user-1", "alice")
		var cannot *CannotError
		if want != "" && (!errors.As(err, &cannot) || cannot.Reason != want) {
			t.Errorf("Start: err = %v, want reason %q", err, want)
		}
	}
	for _, ref := range []string{Repository + ":1.1", Repository + "@sha256:" + strings.Repeat("1", 64), oldImg} {
		e := newServiceTest(t)
		e.eng.src.ConfigRef = ref
		if got := e.Status(context.Background()).Reason; got != ReasonPinned {
			t.Errorf("%s: reason = %q, want pinned", ref, got)
		}
	}
	e := newServiceTest(t)
	e.eng.srcErr = engine.ErrContainerNotFound // another engine's socket
	if got := e.Status(context.Background()).Reason; got != ReasonNotInContainer {
		t.Errorf("reason = %q", got)
	}
}

func TestStart_Refused(t *testing.T) {
	e := newServiceTest(t)
	e.busy = "scan"
	var busy *BusyError
	if err := e.Start(context.Background(), "", ""); !errors.As(err, &busy) || busy.What != "scan" {
		t.Errorf("err = %v, want busy", err)
	}
	e.Checker.latest = ""
	if err := e.Start(context.Background(), "", ""); !errors.Is(err, ErrNoUpdate) {
		t.Errorf("err = %v, want ErrNoUpdate", err)
	}
	if err := e.Store.Save(State{Status: StatusRunning}); err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background(), "", ""); !errors.Is(err, ErrRunning) {
		t.Errorf("err = %v, want ErrRunning", err)
	}
}

func TestStart_HandsOverAndStaysPausedUntilStopped(t *testing.T) {
	e := newServiceTest(t)
	e.eng.version = "1.3.0" // released since the last check
	e.eng.onHelper = func() {
		st := e.state(t)
		st.Step = StepStopping
		if err := e.Store.Save(st); err != nil {
			t.Error(err)
		}
	}
	if err := e.Start(context.Background(), "user-1", "alice"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the helper", func() bool { return e.state(t).Step == StepStopping })
	time.Sleep(2 * e.HandoverWithin)
	if e.pauser.resumed {
		t.Error("requests were let in again while the helper works")
	}
	e.stop() // the helper stops this dctri
	e.Wait()
	st := e.state(t)
	if st.Status != StatusRunning || st.To != "1.3.0" || st.NewImageID != newImg || st.OldContainerID != oldID || len(e.eng.helpers) != 1 {
		t.Errorf("state = %+v, helpers = %v", st, e.eng.helpers)
	}
	if !e.pauser.resumed || len(e.act.entries) != 0 {
		t.Errorf("resumed = %v, activity = %v", e.pauser.resumed, e.act.entries)
	}
}

func TestStart_FailsWithoutStoppingDctri(t *testing.T) {
	refuse := func(call string) func(*serviceTest) {
		return func(e *serviceTest) {
			e.eng.before = func(c string) error {
				if c == call {
					return errors.New("engine says no")
				}
				return nil
			}
		}
	}
	for name, tc := range map[string]struct {
		change func(*serviceTest)
		want   string
	}{
		"pull":            {refuse("pull"), "couldn’t be downloaded"},
		"not newer":       {func(e *serviceTest) { e.eng.version = "1.1.0" }, "isn’t newer"},
		"no label":        {func(e *serviceTest) { e.eng.version = "" }, "isn’t newer"},
		"restore running": {func(e *serviceTest) { e.pauser.err = ErrRestoring }, "A backup is being restored."},
		"scan meanwhile": {func(e *serviceTest) {
			e.eng.before = func(string) error { e.busy = "scan"; return nil }
		}, "A running scan has to finish first."},
		"helper refused": {refuse("start helper"), "couldn’t be started"},
		"helper silent":  {func(*serviceTest) {}, "didn’t start working"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newServiceTest(t)
			tc.change(e)
			st := e.ended(t)
			if st.Status != StatusFailed || !strings.Contains(st.Error, tc.want) || !st.Recorded {
				t.Errorf("state = %+v", st)
			}
			if e.pauser.paused != e.pauser.resumed || e.eng.tag != oldImg || len(e.eng.helpers) != 0 {
				t.Errorf("paused %v, resumed %v, tag %s, helpers %v", e.pauser.paused, e.pauser.resumed, e.eng.tag, e.eng.helpers)
			}
			if len(e.act.entries) != 1 || e.act.entries[0].Result != activity.ResultError {
				t.Errorf("activity = %+v", e.act.entries)
			}
			if got := e.Status(context.Background()).Update; got == nil || got.Status != StatusFailed {
				t.Errorf("the failure isn't shown: %+v", got)
			}
		})
	}
}

func TestRecover(t *testing.T) {
	left := func(status Status, step Step) State {
		return State{
			ID: "u1", From: "1.1.0", To: "1.2.0", Status: status, Step: step, ImageRef: ImageRef,
			ContainerName: "dctri", OldContainerID: oldID, OldImageID: oldImg, UserID: "gone", Username: "alice",
		}
	}
	for name, tc := range map[string]struct {
		current string
		st      State
		want    Status
	}{
		"stopped while pulling":       {"1.1.0", left(StatusRunning, StepPulling), StatusFailed},
		"ended while dctri was down":  {"1.1.0", left(StatusRolledBack, StepWaiting), StatusRolledBack},
		"new version, helper is gone": {"1.2.0", left(StatusRunning, StepWaiting), StatusSucceeded},
		"old version, helper is gone": {"1.1.0", left(StatusRunning, StepWaiting), StatusRolledBack},
	} {
		t.Run(name, func(t *testing.T) {
			e := newServiceTest(t)
			e.Current, e.act.noUser = tc.current, true
			if err := e.Store.Save(tc.st); err != nil {
				t.Fatal(err)
			}
			e.Recover()
			e.Wait()
			if st := e.state(t); st.Status != tc.want || !st.Recorded {
				t.Errorf("state = %+v, want %s", st, tc.want)
			}
			if len(e.act.entries) != 1 || e.act.entries[0].Username != "alice" {
				t.Errorf("activity = %+v", e.act.entries)
			}
			e.Recover() // the next start
			e.Wait()
			if len(e.act.entries) != 1 {
				t.Error("recorded twice")
			}
		})
	}
}

func TestRecover_FollowsTheHelper(t *testing.T) {
	e := newServiceTest(t)
	e.Current, e.eng.helpers = "1.2.0", []string{helperID}
	st := State{ID: "u1", From: "1.1.0", To: "1.2.0", Status: StatusRunning, Step: StepWaiting}
	if err := e.Store.Save(st); err != nil {
		t.Fatal(err)
	}
	e.Recover()
	time.Sleep(2 * e.HandoverWithin)
	if got := e.state(t); got.Status != StatusRunning {
		t.Fatalf("ended without the helper: %+v", got)
	}
	st.Status = StatusSucceeded
	if err := e.Store.Save(st); err != nil {
		t.Fatal(err)
	}
	e.Wait()
	if len(e.act.entries) != 1 || e.act.entries[0].Message != "1.1.0 → 1.2.0" || len(e.eng.helpers) != 0 {
		t.Errorf("activity = %+v, helpers = %v", e.act.entries, e.eng.helpers)
	}
}

func TestStatus_FailureIsOverOnceTheVersionRuns(t *testing.T) {
	e := newServiceTest(t)
	if err := e.Store.Save(State{To: "1.2.0", Status: StatusRolledBack}); err != nil {
		t.Fatal(err)
	}
	e.Current = "1.2.0" // updated by hand
	if got := e.Status(context.Background()).Update; got != nil {
		t.Errorf("update = %+v", got)
	}
}

func TestStatus_UnreadableStateIsNoUpdate(t *testing.T) {
	e := newServiceTest(t)
	e.Store.Dir = filepath.Join(e.Store.Dir, "\x00")
	if got := e.Status(context.Background()).Update; got != nil {
		t.Errorf("update = %+v", got)
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/selfupdate ./internal/db ./internal/activity`

Expected: FAIL. `undefined: New`, and the schema version is 15 instead of 16.

- [ ] **Step 3: Implement**

Modify `internal/activity/activity.go`:

```diff
@@ -22,4 +22,5 @@ const (
 	ImageRemove      = "image.remove"      // TargetID is the image id
 	ImagePrune       = "image.prune"       // TargetID is ""; Message says how many images went
+	DctriUpdate      = "dctri.update"      // TargetID is the old container id
 )
```

Create `internal/db/migrations/0016_self_update.sql`:

```sql
-- Updating dctri itself: activity.action gains 'dctri.update' (target_id is
-- the replaced container). SQLite can't change a CHECK, so the table is
-- rebuilt; nothing references it. The update's own state is a file in the data
-- directory, because the database is replaced when an update is rolled back.

CREATE TABLE activity_new (
  id          TEXT PRIMARY KEY CHECK (length(id) = 36),
  user_id     TEXT REFERENCES users (id) ON DELETE SET NULL,
  username    TEXT NOT NULL,
  action      TEXT NOT NULL CHECK (action IN
                ('container.start', 'container.stop', 'container.restart', 'container.remove', 'image.pull',
                 'container.upgrade', 'image.remove', 'image.prune', 'dctri.update')),
  target_id   TEXT NOT NULL,                                 -- container id, or image id ('' if none)
  target_name TEXT NOT NULL DEFAULT '',                      -- container name, or image ref
  result      TEXT NOT NULL CHECK (result IN ('ok', 'error')),
  message     TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL
);

INSERT INTO activity_new SELECT id, user_id, username, action, target_id, target_name, result, message, created_at
  FROM activity;
DROP TABLE activity;
ALTER TABLE activity_new RENAME TO activity;
```

Create `internal/selfupdate/service.go`:

```go
package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/minhducnguyen189/dctri/internal/activity"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/ids"
	"github.com/minhducnguyen189/dctri/internal/upgrade"
)

// Reasons why dctri can't update itself. A refusal of the engine package
// (engine.BlockedError) adds its own codes.
const (
	ReasonRuntimeUnavailable = "runtime_unavailable"
	ReasonNotInContainer     = "not_in_container"
	ReasonContainerIDSet     = "container_id_set" // the new container would inherit the old id
	ReasonCustomImage        = "custom_image"
	ReasonPinned             = "pinned"
)

// Command is what the helper container runs.
const Command = "self-update"

var (
	// ErrNoUpdate means there is no newer release.
	ErrNoUpdate = errors.New("no newer version")
	// ErrRunning means an update is already running.
	ErrRunning = errors.New("an update is running")
	// ErrRestoring is what a Pauser returns during a restore.
	ErrRestoring error = failure("A backup is being restored.")
)

// CannotError is why dctri can't update itself: one of the reasons above.
type CannotError struct{ Reason string }

func (e *CannotError) Error() string { return "can't update: " + e.Reason }

// BusyError names what has to finish first: "scan", "evaluation", "pull" or
// "upgrade".
type BusyError struct{ What string }

func (e *BusyError) Error() string { return "A running " + e.What + " has to finish first." }

// Pauser holds dctri still before it is replaced: API requests are refused
// and no restore can start, until resume is called.
type Pauser interface {
	Pause(ctx context.Context) (resume func(), err error)
}

// Config is what a Service needs.
type Config struct {
	Engine         Engine
	Store          Store
	Checker        *Checker
	Activity       upgrade.Activity
	Pauser         Pauser
	Busy           func(ctx context.Context) (what string, err error) // "" when nothing is running
	SelfID         string                                             // selfid.Detect
	ContainerIDSet bool                                               // by DCTRI_CONTAINER_ID
	Current        string                                             // the running version
	Logger         *slog.Logger
}

// Service is dctri's side of an update: it pulls the image, starts the
// helper, and reports how the update ended.
type Service struct {
	Config
	root context.Context
	wg   sync.WaitGroup

	mu       sync.Mutex // one Start at a time; guards progress
	progress engine.PullProgress

	// Tests shorten these.
	HandoverWithin, PollInterval time.Duration
	Now                          func() time.Time
}

// New returns a Service whose work ends with root.
func New(root context.Context, cfg Config) *Service {
	return &Service{Config: cfg, root: root, HandoverWithin: time.Minute, PollInterval: time.Second, Now: time.Now}
}

// Info is what the UI shows.
type Info struct {
	Current, Latest string // Latest is "" without a newer release
	Reason          string // why one-click update isn't possible; "" when it is
	Update          *State // the running or last update; nil when it no longer matters
	Progress        engine.PullProgress
}

// Status describes the available and the last update.
func (s *Service) Status(ctx context.Context) Info {
	info := Info{Current: s.Current, Latest: s.Checker.Latest()}
	if info.Latest != "" {
		_, info.Reason = s.source(ctx)
	}
	if st, ok := s.load(); ok {
		switch st.Status {
		case StatusRunning, StatusSucceeded:
			info.Update = &st
		default: // a failure matters until that version runs, however it got there
			if newer(st.To, s.Current) {
				info.Update = &st
			}
		}
	}
	s.mu.Lock()
	info.Progress = s.progress
	s.mu.Unlock()
	return info
}

func (s *Service) load() (State, bool) {
	st, err := s.Store.Load()
	if err != nil && !errors.Is(err, ErrNoState) {
		s.Logger.Warn("the last update is unknown", "err", err)
	}
	return st, err == nil
}

// source describes dctri's own container, and why it can't be updated.
func (s *Service) source(ctx context.Context) (engine.UpgradeSource, string) {
	if s.SelfID == "" {
		return engine.UpgradeSource{}, ReasonNotInContainer
	}
	src, err := s.Engine.UpgradeSource(ctx, s.SelfID)
	switch {
	case errors.Is(err, engine.ErrContainerNotFound):
		return src, ReasonNotInContainer
	case err != nil:
		s.Logger.Warn("dctri's own container could not be read", "err", err)
		return src, ReasonRuntimeUnavailable
	case s.ContainerIDSet:
		return src, ReasonContainerIDSet
	case src.Repository != Repository:
		return src, ReasonCustomImage
	case src.ConfigRef != ImageRef && src.ConfigRef != Repository:
		return src, ReasonPinned
	case src.Blocked != nil:
		return src, src.Blocked.Code
	}
	return src, ""
}

// Start begins the update in the background. Errors: ErrNoUpdate, ErrRunning,
// *CannotError and *BusyError.
func (s *Service) Start(ctx context.Context, userID, username string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, ok := s.load(); ok && st.Status == StatusRunning {
		return ErrRunning
	}
	latest := s.Checker.Latest()
	if latest == "" {
		return ErrNoUpdate
	}
	src, reason := s.source(ctx)
	if reason != "" {
		return &CannotError{reason}
	}
	if err := s.idle(ctx); err != nil {
		return err
	}
	id, err := ids.New()
	if err != nil {
		return err
	}
	st := State{
		ID: id, From: s.Current, To: latest, Status: StatusRunning, Step: StepPulling, ImageRef: ImageRef,
		ContainerName: src.Container.Name, OldContainerID: src.Container.ID, OldImageID: src.ImageID,
		UserID: userID, Username: username, StartedAt: s.Now().UTC(),
	}
	if err := s.Store.Save(st); err != nil {
		return err
	}
	s.progress = engine.PullProgress{}
	s.Logger.Info("updating dctri", "update", id, "from", st.From, "to", st.To, "by", username)
	s.wg.Go(func() { s.run(st) })
	return nil
}

func (s *Service) idle(ctx context.Context) error {
	what, err := s.Busy(ctx)
	if err == nil && what != "" {
		err = &BusyError{what}
	}
	return err
}

func (s *Service) run(st State) {
	ctx := s.root
	if err := s.pull(ctx, &st); err != nil {
		s.fail(ctx, st, err)
		return
	}
	resume, err := s.Pauser.Pause(ctx)
	if err != nil {
		s.fail(ctx, st, err)
		return
	}
	defer resume()
	if err := s.handOver(ctx, &st); err != nil {
		s.fail(ctx, st, err)
		return
	}
	s.follow(ctx, st)
}

func (s *Service) pull(ctx context.Context, st *State) error {
	res, err := s.Engine.PullImage(ctx, st.ImageRef, func(p engine.PullProgress) {
		s.mu.Lock()
		s.progress = p
		s.mu.Unlock()
	})
	if err != nil {
		return failed("The new version couldn’t be downloaded", err)
	}
	st.NewImageID = res.ImageID
	version, err := s.Engine.ImageVersion(ctx, res.ImageID)
	if err != nil {
		return failed("The new version couldn’t be checked", err)
	}
	if !newer(version, s.Current) {
		return failure(fmt.Sprintf("The image tagged “latest” is version “%s”, which isn’t newer. Try again later.", version))
	}
	st.To = version
	return nil
}

// handOver starts the helper. Nothing has changed when it fails.
func (s *Service) handOver(ctx context.Context, st *State) error {
	if err := s.idle(ctx); err != nil { // again: the pull took a while
		return err
	}
	if err := removeHelpers(ctx, s.Engine); err != nil {
		return failed("An earlier update helper couldn’t be removed", err)
	}
	st.Step = StepHandover
	if err := s.Store.Save(*st); err != nil {
		return err
	}
	if _, err := s.Engine.StartHelper(ctx, st.OldContainerID, st.ID, []string{Command}); err != nil {
		return failed("The update helper couldn’t be started", err)
	}
	return nil
}

// follow watches the helper until the update ends or, usually, until the
// helper stops this dctri.
func (s *Service) follow(ctx context.Context, st State) {
	began := time.Now()
	gone := time.Time{} // when the helper was first missing
	for {
		if cur, ok := s.load(); ok && cur.ID == st.ID {
			st = cur
		}
		if st.Status != StatusRunning {
			s.report(ctx, st)
			return
		}
		helpers, err := s.Engine.Helpers(ctx)
		switch {
		case err != nil || len(helpers) > 0:
			gone = time.Time{}
		case gone.IsZero():
			gone = time.Now()
		}
		lost := !gone.IsZero() && time.Since(gone) >= s.HandoverWithin
		switch {
		case st.Step == StepHandover && (lost || time.Since(began) >= s.HandoverWithin):
			s.fail(ctx, st, failure("The update helper didn’t start working."))
			return
		case lost:
			s.settle(ctx, st)
			return
		}
		if !sleep(ctx, s.PollInterval) {
			return
		}
	}
}

// settle ends an update whose helper disappeared while this dctri runs.
func (s *Service) settle(ctx context.Context, st State) {
	now := s.Now().UTC()
	st.FinishedAt = &now
	if st.To == s.Current {
		st.Status = StatusSucceeded
	} else {
		st.Status = StatusRolledBack
		if st.Error == "" {
			st.Error = "The update helper disappeared."
		}
	}
	s.report(ctx, st)
}

// fail ends an update that never stopped dctri. When ctx has ended the state
// stays as it is, for Recover.
func (s *Service) fail(ctx context.Context, st State, why error) {
	if ctx.Err() != nil {
		return
	}
	now := s.Now().UTC()
	st.Status, st.Error, st.FinishedAt = StatusFailed, why.Error(), &now
	retag(ctx, s.Engine, s.Logger, st)
	s.report(ctx, st)
}

// report saves how the update ended, removes the helper and writes the
// activity entry, once.
func (s *Service) report(ctx context.Context, st State) {
	if err := removeHelpers(ctx, s.Engine); err != nil {
		s.Logger.Warn("the update helper is still there", "err", err)
	}
	if st.Recorded {
		return
	}
	e := activity.Entry{
		UserID: st.UserID, Username: st.Username, Action: activity.DctriUpdate,
		TargetID: st.OldContainerID, TargetName: st.ContainerName, Result: activity.ResultOK, Message: st.From + " → " + st.To,
	}
	if st.Status != StatusSucceeded {
		e.Result, e.Message = activity.ResultError, e.Message+": "+st.Error
	}
	err := s.Activity.Record(ctx, e)
	if err != nil && e.UserID != "" { // the user may be gone
		e.UserID = ""
		err = s.Activity.Record(ctx, e)
	}
	if err != nil {
		s.Logger.Error("activity not recorded", "err", err, "action", e.Action)
	}
	st.Recorded = err == nil
	if err := s.Store.Save(st); err != nil {
		s.Logger.Error("update state not saved", "err", err)
	}
	s.Logger.Info("update ended", "update", st.ID, "status", st.Status, "error", st.Error)
}

// Recover takes up the update that the last run of dctri left, in the
// background. Call it once at startup.
func (s *Service) Recover() {
	st, ok := s.load()
	if !ok || st.Status != StatusRunning && st.Recorded {
		return
	}
	s.wg.Go(func() {
		if st.Status == StatusRunning && st.Step == StepPulling {
			s.fail(s.root, st, failure("dctri restarted while it was downloading the new version."))
			return
		}
		s.follow(s.root, st)
	})
}

// Wait blocks until the background work has ended.
func (s *Service) Wait() { s.wg.Wait() }
```

- [ ] **Step 4: Run the tests and linters**

Run: `go test ./internal/selfupdate ./internal/db ./internal/activity`

Expected: PASS.

Run: `gofmt -l internal; go vet ./internal/... && go tool staticcheck ./internal/...`

Expected: no output.

- [ ] **Step 5: Commit**

```bash
git add internal/activity/activity.go internal/db/db_test.go internal/db/migrate_0016_test.go internal/db/migrations/0016_self_update.sql internal/selfupdate/service.go internal/selfupdate/service_test.go
git commit -m "Feat: Hand an update over to the helper"
```

---

### Task 7: API, gate, configuration and wiring

`Pause` holds the supervisor’s lock, which keeps restores out. Shutdown needs the same lock, so the service must call `resume` when its context ends; `TestPause_EndsWithShutdown` covers this.

**Files:**
- Modify: `cmd/dctri/app.go`
- Modify: `cmd/dctri/gate.go`
- Modify: `cmd/dctri/main.go`
- Modify: `cmd/dctri/supervisor.go`
- Test: `cmd/dctri/supervisor_test.go`
- Modify: `internal/config/config.go`
- Test: `internal/config/config_test.go`
- Create: `internal/httpapi/selfupdate.go`
- Test: `internal/httpapi/selfupdate_test.go`
- Modify: `internal/httpapi/server.go`

**Interfaces:**
- Consumes: Task 6; `gate`, `supervisor`, `startApp`.
- Produces: `GET /api/update` and `POST /api/update`; `503 {"error":"updating"}` while paused; `config.Config.UpdateCheck` (`DCTRI_UPDATE_CHECK`); the `dctri self-update` command.

- [ ] **Step 1: Write the failing tests**

Modify `cmd/dctri/supervisor_test.go`:

```diff
@@ -166,5 +166,5 @@ func TestApply_FailureKeepsPreviousData(t *testing.T) {
 		"start on the new data": func(h *host) {
 			var calls atomic.Int32
-			h.sup.startApp = func(ctx context.Context, cfg config.Config, l *slog.Logger, r httpapi.Restores) (*app, error) {
+			h.sup.startApp = func(ctx context.Context, cfg config.Config, l *slog.Logger, r controls) (*app, error) {
 				if calls.Add(1) == 1 {
 					return nil, boom
@@ -193,5 +193,5 @@ func TestApply_NothingStartsAgain(t *testing.T) {
 	h := newHost(t).setUp("bob")
 	path := h.stage("/api/restore", h.backup())
-	h.sup.startApp = func(context.Context, config.Config, *slog.Logger, httpapi.Restores) (*app, error) {
+	h.sup.startApp = func(context.Context, config.Config, *slog.Logger, controls) (*app, error) {
 		return nil, errors.New("boom")
 	}
@@ -420,2 +420,38 @@ func TestGate_ServesStaticFilesWhileClosed(t *testing.T) {
 	}
 }
+
+func TestPause_RefusesRequestsAndRestores(t *testing.T) {
+	h := newHost(t).setUp("alice")
+	restore := h.stage("/api/restore", h.backup())
+	resume, err := h.sup.Pause(context.Background())
+	if err != nil {
+		t.Fatal(err)
+	}
+	h.want(h.do("GET", "/api/session", "", nil), http.StatusServiceUnavailable, `"updating"`)
+	h.want(h.do("POST", restore, "", nil), http.StatusServiceUnavailable, `"updating"`)
+	if _, err := h.sup.Pause(context.Background()); err == nil {
+		t.Error("paused twice")
+	}
+	resume()
+	h.want(h.do("GET", "/api/session", "", nil), http.StatusOK, "alice")
+}
+
+func TestPause_EndsWithShutdown(t *testing.T) {
+	h := newHost(t)
+	resume, err := h.sup.Pause(context.Background())
+	if err != nil {
+		t.Fatal(err)
+	}
+	h.cancel() // SIGTERM from the update helper
+	done := make(chan error, 1)
+	go func() { done <- h.sup.shutdown(context.Background()) }()
+	resume() // as selfupdate.Service does when its context ends
+	select {
+	case err := <-done:
+		if err != nil {
+			t.Error(err)
+		}
+	case <-time.After(5 * time.Second):
+		t.Fatal("shutdown hangs")
+	}
+}
```

Modify `internal/config/config_test.go`:

```diff
@@ -91,2 +91,13 @@ func TestHealthURL(t *testing.T) {
 	}
 }
+
+func TestLoad_UpdateCheck(t *testing.T) {
+	for v, want := range map[string]bool{"": true, "true": true, "FALSE": false} {
+		if cfg, err := load(env(map[string]string{"DCTRI_UPDATE_CHECK": v})); err != nil || cfg.UpdateCheck != want {
+			t.Errorf("%q: UpdateCheck = %v, err = %v", v, cfg.UpdateCheck, err)
+		}
+	}
+	if _, err := load(env(map[string]string{"DCTRI_UPDATE_CHECK": "daily"})); err == nil {
+		t.Error("daily: want an error")
+	}
+}
```

Create `internal/httpapi/selfupdate_test.go`:

```go
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/selfupdate"
)

type fakeSelfUpdates struct {
	info selfupdate.Info
	err  error
	by   []string
}

func (f *fakeSelfUpdates) Status(context.Context) selfupdate.Info { return f.info }

func (f *fakeSelfUpdates) Start(_ context.Context, _, username string) error {
	f.by = append(f.by, username)
	return f.err
}

func newSelfUpdateServer(t *testing.T, f *fakeSelfUpdates) (e *authEnv, admin, user string) {
	t.Helper()
	e = newAuthServerDeps(t, fakeRuntime{info: dockerInfo}, func(d *Deps) { d.SelfUpdates = f })
	user = e.createUser(t, "bob")
	e.clearFlag(t, "bob")
	return e, e.adminToken(t), user
}

func TestSelfUpdate_Get(t *testing.T) {
	f := &fakeSelfUpdates{info: selfupdate.Info{
		Current: "1.1.0", Latest: "1.2.0", Progress: engine.PullProgress{Current: 5, Total: 10},
		Update: &selfupdate.State{ID: "u1", To: "1.2.0", Status: selfupdate.StatusRolledBack, Step: selfupdate.StepWaiting, Error: "boom", LogTail: "secret"},
	}}
	e, admin, user := newSelfUpdateServer(t, f)

	rec := e.do(http.MethodGet, "/api/update", "", withCookie(admin))
	wantBody(t, rec.Body.String(), `"current":"1.1.0","latest":"1.2.0"`, `"releaseUrl":"https://github.com/minhducnguyen189/dctri/releases/tag/v1.2.0"`,
		`"canUpdate":true,"reason":""`, `"status":"rolled_back","step":"waiting","progress":{"current":5,"total":10}`, `"error":"boom"`, `"logTail":"secret"`)

	rec = e.do(http.MethodGet, "/api/update", "", withCookie(user))
	wantBody(t, rec.Body.String(), `"latest":"1.2.0"`, `"canUpdate":false,"reason":""`, `"error":"","rollbackError":"","logTail":""`)

	f.info = selfupdate.Info{Current: "1.2.0"}
	rec = e.do(http.MethodGet, "/api/update", "", withCookie(admin))
	if got := strings.TrimSpace(rec.Body.String()); got != `{"current":"1.2.0","latest":null,"releaseUrl":"","canUpdate":false,"reason":"","update":null}` {
		t.Errorf("body = %s", got)
	}
	if rec := e.do(http.MethodGet, "/api/update", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("signed out: %d", rec.Code)
	}
}

func TestSelfUpdate_Start(t *testing.T) {
	f := &fakeSelfUpdates{info: selfupdate.Info{Current: "1.1.0", Latest: "1.2.0"}}
	e, admin, user := newSelfUpdateServer(t, f)
	if rec := e.do(http.MethodPost, "/api/update", "", withCookie(user)); rec.Code != http.StatusForbidden || len(f.by) != 0 {
		t.Fatalf("other user: %d, started by %v", rec.Code, f.by)
	}
	if rec := e.do(http.MethodPost, "/api/update", "", withCookie(admin)); rec.Code != http.StatusAccepted || len(f.by) != 1 || f.by[0] != adminName {
		t.Fatalf("admin: %d, started by %v", rec.Code, f.by)
	}
	for want, tc := range map[string]struct {
		err  error
		code int
	}{
		`{"error":"no_update"}`:                       {selfupdate.ErrNoUpdate, 409},
		`{"error":"update_running"}`:                  {selfupdate.ErrRunning, 409},
		`{"error":"cannot_update","reason":"pinned"}`: {&selfupdate.CannotError{Reason: "pinned"}, 409},
		`{"error":"evaluation_running"}`:              {&selfupdate.BusyError{What: "evaluation"}, 409},
		`{"error":"internal"}`:                        {errors.New("disk"), 500},
	} {
		f.err = tc.err
		rec := e.do(http.MethodPost, "/api/update", "", withCookie(admin))
		if got := strings.TrimSpace(rec.Body.String()); rec.Code != tc.code || got != want {
			t.Errorf("%v: %d %s, want %d %s", tc.err, rec.Code, got, tc.code, want)
		}
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./cmd/... ./internal/httpapi ./internal/config`

Expected: FAIL. `unknown field SelfUpdates`, `undefined: controls` and `cfg.UpdateCheck undefined`.

- [ ] **Step 3: Implement**

Modify `cmd/dctri/app.go`:

```diff
@@ -9,4 +9,5 @@ import (
 	"net/http"
 	"os/exec"
+	"slices"
 
 	"github.com/minhducnguyen189/dctri/internal/activity"
@@ -22,4 +23,5 @@ import (
 	"github.com/minhducnguyen189/dctri/internal/scan"
 	"github.com/minhducnguyen189/dctri/internal/schedule"
+	"github.com/minhducnguyen189/dctri/internal/selfupdate"
 	"github.com/minhducnguyen189/dctri/internal/upgrade"
 	"github.com/minhducnguyen189/dctri/internal/version"
@@ -56,5 +58,5 @@ func (a *app) run(name string, f func()) {
 // startApp opens the database, brings it up to date and starts the services.
 // They stop with ctx, or with halt.
-func startApp(ctx context.Context, cfg config.Config, logger *slog.Logger, restores httpapi.Restores) (_ *app, err error) {
+func startApp(ctx context.Context, cfg config.Config, logger *slog.Logger, sup controls) (_ *app, err error) {
 	conn, err := db.Open(ctx, cfg.DBPath())
 	if err != nil {
@@ -149,4 +151,17 @@ func startApp(ctx context.Context, cfg config.Config, logger *slog.Logger, resto
 	}
 
+	// Updates of dctri itself. Start-up takes up the one that brought this
+	// version, or the old one back.
+	tags := registry.New("dctri/" + version.Version)
+	checker := &selfupdate.Checker{Registry: tags, Current: version.Version, Enabled: cfg.UpdateCheck, Logger: logger}
+	updates := selfupdate.New(ctx, selfupdate.Config{
+		Engine: rt, Store: selfupdate.NewStore(cfg.DataDir), Checker: checker, Activity: actStore, Pauser: sup,
+		Busy:   func(ctx context.Context) (string, error) { return running(ctx, scans, evals, pulls, a.upgrades) },
+		SelfID: self, ContainerIDSet: cfg.ContainerID != "", Current: version.Version, Logger: logger,
+	})
+	a.run("update check", func() { checker.Run(ctx) })
+	updates.Recover()
+	a.run("self-update", func() { <-ctx.Done(); updates.Wait() })
+
 	sessions := &auth.SessionStore{DB: conn}
 	limiter := &auth.LoginLimiter{DB: conn}
@@ -156,5 +171,5 @@ func startApp(ctx context.Context, cfg config.Config, logger *slog.Logger, resto
 		DB: conn, Engine: rt, Version: version.Version,
 		Users: a.users, Sessions: sessions, Limiter: limiter, Scans: scans,
-		Registry:        registry.New("dctri/" + version.Version),
+		Registry:        tags,
 		Evaluations:     evals,
 		Activity:        actStore,
@@ -163,5 +178,6 @@ func startApp(ctx context.Context, cfg config.Config, logger *slog.Logger, resto
 		Schedules:       schedules,
 		Backups:         backups,
-		Restores:        restores,
+		Restores:        sup,
+		SelfUpdates:     updates,
 		SelfContainerID: self,
 		CookieSecure:    cfg.CookieSecure,
@@ -171,4 +187,30 @@ func startApp(ctx context.Context, cfg config.Config, logger *slog.Logger, resto
 }
 
+// running names the kind of job that an update of dctri would cut off, or "".
+// Queued ones are fine: they stay in the database.
+func running(ctx context.Context, scans *scan.Queue, evals *evaluate.Service, pulls *pull.Service, upgrades *upgrade.Service) (string, error) {
+	if up, err := upgrades.AnyRunning(ctx); err != nil || up {
+		return "upgrade", err
+	}
+	if len(pulls.ActiveRefs()) > 0 {
+		return "pull", nil
+	}
+	es, err := evals.Active(ctx)
+	if err != nil {
+		return "", err
+	}
+	if slices.ContainsFunc(es, func(e evaluate.Evaluation) bool { return e.Status == evaluate.StatusRunning }) {
+		return "evaluation", nil
+	}
+	jobs, err := scans.Active(ctx)
+	if err != nil {
+		return "", err
+	}
+	if slices.ContainsFunc(jobs, func(j scan.JobView) bool { return j.Status == scan.StatusRunning }) {
+		return "scan", nil
+	}
+	return "", nil
+}
+
 // halt stops the services and waits for them until ctx ends. The worker stops
 // its Trivy; wait so that the database closes after it.
```

Modify `cmd/dctri/gate.go`:

```diff
@@ -12,9 +12,10 @@ import (
 
 // gate passes requests to the running app. While it is closed, during a
-// restore, API requests get 503; the UI's files are still served.
+// restore or an update, API requests get 503; the UI's files are still served.
 type gate struct {
 	mu      sync.Mutex
 	handler http.Handler
 	closed  bool
+	refuse  func(http.ResponseWriter) // the answer while closed
 	active  map[*passing]struct{}
 	left    chan struct{} // buffered(1): "a request ended"
@@ -39,6 +40,7 @@ func (g *gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
 	}
 	if g.closed {
+		refuse := g.refuse
 		g.mu.Unlock()
-		httpapi.WriteRestoring(w)
+		refuse(w)
 		return
 	}
@@ -61,6 +63,10 @@ func (g *gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
 }
 
-// close refuses new API requests. It returns false when it already was closed.
-func (g *gate) close() bool {
+// close refuses new API requests, as during a restore. It returns false when
+// it already was closed.
+func (g *gate) close() bool { return g.closeWith(httpapi.WriteRestoring) }
+
+// closeWith is close with another answer.
+func (g *gate) closeWith(refuse func(http.ResponseWriter)) bool {
 	g.mu.Lock()
 	defer g.mu.Unlock()
@@ -68,5 +74,5 @@ func (g *gate) close() bool {
 		return false
 	}
-	g.closed = true
+	g.closed, g.refuse = true, refuse
 	return true
 }
```

Modify `cmd/dctri/main.go`:

```diff
@@ -4,4 +4,5 @@
 //
 //	dctri [serve]     start the HTTP server (default)
+//	dctri self-update replace the dctri container (started by dctri itself)
 //	dctri healthcheck exit 0 if the local server's /api/health returns 200
 package main
@@ -21,5 +22,7 @@ import (
 
 	"github.com/minhducnguyen189/dctri/internal/config"
+	"github.com/minhducnguyen189/dctri/internal/engine"
 	"github.com/minhducnguyen189/dctri/internal/selfid"
+	"github.com/minhducnguyen189/dctri/internal/selfupdate"
 	"github.com/minhducnguyen189/dctri/internal/version"
 )
@@ -53,4 +56,14 @@ func main() {
 			os.Exit(1)
 		}
+	case selfupdate.Command:
+		logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
+		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
+		defer stop()
+		rt := engine.New(cfg.RuntimeSocket)
+		defer rt.Close()
+		if err := selfupdate.NewHelper(rt, selfupdate.NewStore(cfg.DataDir), cfg.DBPath(), logger).Run(ctx); err != nil {
+			logger.Error("update helper stopped", "err", err)
+			os.Exit(1)
+		}
 	case "healthcheck":
 		os.Exit(healthcheck(cfg.HealthURL(), healthcheckTimeout, os.Stderr))
```

Modify `cmd/dctri/supervisor.go`:

```diff
@@ -19,12 +19,19 @@ import (
 	"github.com/minhducnguyen189/dctri/internal/httpapi"
 	"github.com/minhducnguyen189/dctri/internal/scan"
+	"github.com/minhducnguyen189/dctri/internal/selfupdate"
 	"github.com/minhducnguyen189/dctri/internal/upgrade"
 )
 
+// controls is what an app can ask of the supervisor.
+type controls interface {
+	httpapi.Restores
+	selfupdate.Pauser
+}
+
 // drainTimeout is how long a restore waits for other requests to finish.
 const drainTimeout = 10 * time.Second
 
 // supervisor keeps one app running and swaps its database for a backup's
-// (story 025). It implements httpapi.Restores.
+// (story 025). It implements controls.
 type supervisor struct {
 	root     context.Context // ends when dctri shuts down
@@ -39,5 +46,5 @@ type supervisor struct {
 
 	// Tests replace these.
-	startApp func(context.Context, config.Config, *slog.Logger, httpapi.Restores) (*app, error)
+	startApp func(context.Context, config.Config, *slog.Logger, controls) (*app, error)
 	replace  func(live, staged string) (*db.Replacement, error)
 	drainFor time.Duration
@@ -149,4 +156,24 @@ func (s *supervisor) Apply(ctx context.Context, id string, fresh bool) (*backup.
 }
 
+// Pause implements selfupdate.Pauser. No restore can run until resume is
+// called, which must happen when dctri shuts down: shutdown waits for it.
+func (s *supervisor) Pause(ctx context.Context) (resume func(), err error) {
+	if !s.gate.closeWith(httpapi.WriteUpdating) {
+		return nil, selfupdate.ErrRestoring
+	}
+	s.mu.Lock()
+	if s.app == nil {
+		s.mu.Unlock()
+		return nil, errors.New("dctri is shutting down")
+	}
+	s.gate.drain(ctx, s.drainFor)
+	return func() {
+		if s.root.Err() == nil {
+			s.gate.open(s.app.handler)
+		}
+		s.mu.Unlock()
+	}, nil
+}
+
 // allowed checks what may have changed since the upload. No request can change
 // it any more: the gate is closed.
```

Modify `internal/config/config.go`:

```diff
@@ -26,4 +26,5 @@ type Config struct {
 	ContainerID   string                // DCTRI_CONTAINER_ID, dctri's own container; "" = auto-detect (internal/selfid)
 	Timezone      *time.Location        // TZ, the timezone scan schedules run in; default UTC
+	UpdateCheck   bool                  // DCTRI_UPDATE_CHECK, look for new dctri releases; default true
 }
 
@@ -76,4 +77,10 @@ func load(getenv func(string) string) (Config, error) {
 		return Config{}, fmt.Errorf("DCTRI_CONTAINER_ID %q: want the container ID (12 to 64 hex characters)", cfg.ContainerID)
 	}
+	switch v := strings.ToLower(get("DCTRI_UPDATE_CHECK", "true")); v {
+	case "true", "false":
+		cfg.UpdateCheck = v == "true"
+	default:
+		return Config{}, fmt.Errorf("DCTRI_UPDATE_CHECK %q: want true or false", v)
+	}
 	// Not time.Local: Go silently uses UTC when TZ names no known timezone.
 	tz := get("TZ", "UTC")
```

Create `internal/httpapi/selfupdate.go`:

```go
package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/selfupdate"
)

// SelfUpdates is selfupdate.Service in production.
type SelfUpdates interface {
	Status(ctx context.Context) selfupdate.Info
	// Start returns ErrNoUpdate, ErrRunning, *CannotError or *BusyError.
	Start(ctx context.Context, userID, username string) error
}

type selfUpdateHandler struct{ deps Deps }

// SelfUpdateJSON is dctri's version and what is known about a newer one.
type SelfUpdateJSON struct {
	Current    string             `json:"current"`
	Latest     *string            `json:"latest"`
	ReleaseURL string             `json:"releaseUrl"`
	CanUpdate  bool               `json:"canUpdate"` // false for everyone but the admin
	Reason     string             `json:"reason"`    // why not, for the admin
	Update     *SelfUpdateRunJSON `json:"update"`
}

// SelfUpdateRunJSON is the running or last update.
type SelfUpdateRunJSON struct {
	ID       string `json:"id"`
	To       string `json:"to"`
	Status   string `json:"status"`
	Step     string `json:"step"`
	Progress struct {
		Current int64 `json:"current"`
		Total   int64 `json:"total"`
	} `json:"progress"`
	Error         string `json:"error"` // this and the next two: admin only
	RollbackError string `json:"rollbackError"`
	LogTail       string `json:"logTail"`
}

func (h *selfUpdateHandler) get(w http.ResponseWriter, r *http.Request) {
	h.write(w, r, http.StatusOK)
}

func (h *selfUpdateHandler) write(w http.ResponseWriter, r *http.Request, status int) {
	u, _ := auth.UserFrom(r.Context())
	info := h.deps.SelfUpdates.Status(r.Context())
	out := SelfUpdateJSON{Current: info.Current}
	if info.Latest != "" {
		out.Latest, out.ReleaseURL = &info.Latest, selfupdate.ReleaseURL(info.Latest)
		if u.IsAdmin {
			out.CanUpdate, out.Reason = info.Reason == "", info.Reason
		}
	}
	if st := info.Update; st != nil {
		run := &SelfUpdateRunJSON{ID: st.ID, To: st.To, Status: string(st.Status), Step: string(st.Step)}
		run.Progress.Current, run.Progress.Total = info.Progress.Current, info.Progress.Total
		if u.IsAdmin {
			run.Error, run.RollbackError, run.LogTail = st.Error, st.RollbackError, st.LogTail
		}
		out.Update = run
	}
	writeJSON(w, status, out)
}

func (h *selfUpdateHandler) start(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	err := h.deps.SelfUpdates.Start(r.Context(), u.ID, u.Username)
	var cannot *selfupdate.CannotError
	var busy *selfupdate.BusyError
	switch {
	case err == nil:
		h.write(w, r, http.StatusAccepted)
	case errors.Is(err, selfupdate.ErrNoUpdate):
		writeJSON(w, http.StatusConflict, errorBody("no_update"))
	case errors.Is(err, selfupdate.ErrRunning):
		writeJSON(w, http.StatusConflict, errorBody("update_running"))
	case errors.As(err, &cannot):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "cannot_update", "reason": cannot.Reason})
	case errors.As(err, &busy):
		writeJSON(w, http.StatusConflict, errorBody(busy.What+"_running"))
	default:
		h.deps.Logger.Error("start update", "by", u.Username, "err", err)
		writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
	}
}

// WriteUpdating is the answer to every API request while dctri is about to be
// replaced by a newer version.
func WriteUpdating(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "5")
	writeJSON(w, http.StatusServiceUnavailable, errorBody("updating"))
}
```

Modify `internal/httpapi/server.go`:

```diff
@@ -30,4 +30,5 @@ type Deps struct {
 	Backups     Backups          // backup.Service in production
 	Restores    Restores         // the supervisor in cmd/dctri
+	SelfUpdates SelfUpdates      // selfupdate.Service in production
 	// SelfContainerID is dctri's own container (selfid.Detect), "" when
 	// unknown. It is marked in the list and refused by the action routes.
@@ -131,4 +132,8 @@ func NewServer(d Deps) http.Handler {
 	protected.Handle("POST /api/restore", requireAdmin(http.HandlerFunc(rs.upload)))
 	protected.Handle("POST /api/restore/{id}", requireAdmin(rs.apply(false)))
+	// Everyone sees that there is a new dctri version; the admin installs it.
+	su := &selfUpdateHandler{deps: d}
+	protected.HandleFunc("GET /api/update", su.get)
+	protected.Handle("POST /api/update", requireAdmin(http.HandlerFunc(su.start)))
 	// Unknown API paths get JSON 404, never the SPA's index.html. Signed-out
 	// callers get 401 first, so the route list isn't revealed.
```

- [ ] **Step 4: Run the tests and linters**

Run: `go test ./cmd/... ./internal/httpapi ./internal/config`

Expected: PASS.

Run: `make lint`

Expected: no output.

- [ ] **Step 5: Commit**

```bash
git add cmd/dctri/app.go cmd/dctri/gate.go cmd/dctri/main.go cmd/dctri/supervisor.go cmd/dctri/supervisor_test.go internal/config/config.go internal/config/config_test.go internal/httpapi/selfupdate.go internal/httpapi/selfupdate_test.go internal/httpapi/server.go
git commit -m "Feat: Offer dctri updates over the API"
```

---

### Task 8: Follow updates in the browser

While an update runs, errors and `503` are expected. Only the tab that started the update reloads the page, so nobody else loses what they were typing.

**Files:**
- Test: `web/src/app/core/update/update.fixtures.ts`
- Create: `web/src/app/core/update/update.model.ts`
- Test: `web/src/app/core/update/update.service.spec.ts`
- Create: `web/src/app/core/update/update.service.ts`

**Interfaces:**
- Consumes: The JSON of task 7.
- Produces: `UpdateService` with signals `info`, `silent`, `lost`, `running`, and `watch()`, `start(): Observable<UpdateProblem | null>`, `takeUpdated(): string | null`; `UpdateInfo`, `UpdateRun`, `UpdateProblem`, `hasFailed`, `reasonText`; fixtures `updateInfo()` and `updateRun()`.

- [ ] **Step 1: Write the failing tests**

Create `web/src/app/core/update/update.fixtures.ts`:

```ts
import { UpdateInfo, UpdateRun } from './update.model';

export function updateRun(over: Partial<UpdateRun> = {}): UpdateRun {
  return {
    id: '0198a000-0000-7000-8000-000000000001',
    to: '1.2.0',
    status: 'running',
    step: 'pulling',
    progress: { current: 0, total: 0 },
    error: '',
    rollbackError: '',
    logTail: '',
    ...over,
  };
}

export function updateInfo(over: Partial<UpdateInfo> = {}): UpdateInfo {
  return {
    current: '1.1.0',
    latest: '1.2.0',
    releaseUrl: 'https://github.com/minhducnguyen189/dctri/releases/tag/v1.2.0',
    canUpdate: true,
    reason: '',
    update: null,
    ...over,
  };
}
```

Create `web/src/app/core/update/update.service.spec.ts`:

```ts
import { DOCUMENT } from '@angular/common';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';

import { updateInfo, updateRun } from './update.fixtures';
import { UPDATE_LOST_MS, UPDATE_POLL_MS, UPDATE_REFRESH_MS, UPDATE_URL } from './update.model';
import { UpdateService } from './update.service';

describe('UpdateService', () => {
  let http: HttpTestingController;
  let service: UpdateService;
  let reload: ReturnType<typeof vi.fn>;
  let stored: Map<string, string>;

  beforeEach(() => {
    vi.useFakeTimers();
    reload = vi.fn();
    stored = new Map();
    const sessionStorage = {
      getItem: (k: string) => stored.get(k) ?? null,
      setItem: (k: string, v: string) => stored.set(k, v),
      removeItem: (k: string) => stored.delete(k),
    };
    TestBed.configureTestingModule({
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        {
          provide: DOCUMENT,
          useValue: { defaultView: { location: { reload }, sessionStorage } },
        },
      ],
    });
    http = TestBed.inject(HttpTestingController);
    service = TestBed.inject(UpdateService);
  });

  afterEach(() => {
    http.verify();
    vi.useRealTimers();
  });

  const answer = (body: object, status = 200) =>
    http.expectOne(UPDATE_URL).flush(body, { status, statusText: 'x' });

  function startUpdate() {
    let result: unknown = 'pending';
    service.start().subscribe((r) => (result = r));
    const r = http.expectOne(UPDATE_URL);
    expect(r.request.method).toBe('POST');
    r.flush(updateInfo({ update: updateRun() }), { status: 202, statusText: 'x' });
    expect(result).toBeNull();
  }

  it('asks now and every hour while watched', () => {
    const sub = service.watch().subscribe();
    vi.advanceTimersByTime(0);
    answer(updateInfo());
    expect(service.info()?.latest).toBe('1.2.0');
    vi.advanceTimersByTime(UPDATE_REFRESH_MS);
    answer(updateInfo({ latest: null }));
    expect(service.info()?.latest).toBeNull();
    sub.unsubscribe();
    vi.advanceTimersByTime(UPDATE_REFRESH_MS);
  });

  it('follows an update through 503 and lost connections, then reloads on the new version', () => {
    startUpdate();
    vi.advanceTimersByTime(UPDATE_POLL_MS);
    answer({ error: 'updating' }, 503);
    expect(service.silent()).toBe(true);
    vi.advanceTimersByTime(UPDATE_POLL_MS);
    http.expectOne(UPDATE_URL).error(new ProgressEvent('error'));
    expect(service.running()).toBe(true);
    vi.advanceTimersByTime(UPDATE_POLL_MS);
    answer(updateInfo({ current: '1.2.0', update: updateRun({ step: 'waiting' }) }));
    expect(service.silent()).toBe(false);
    expect(reload).not.toHaveBeenCalled(); // the helper may still roll back
    vi.advanceTimersByTime(UPDATE_POLL_MS);
    answer(updateInfo({ latest: null, update: updateRun({ status: 'succeeded' }) }));
    expect(reload).toHaveBeenCalledOnce();
    expect(service.takeUpdated()).toBe('1.2.0');
    expect(service.takeUpdated()).toBeNull();
    vi.advanceTimersByTime(UPDATE_POLL_MS * 5);
  });

  it('stops following after a rollback, without a reload', () => {
    startUpdate();
    vi.advanceTimersByTime(UPDATE_POLL_MS);
    answer(updateInfo({ update: updateRun({ status: 'rolled_back', error: 'boom' }) }));
    vi.advanceTimersByTime(UPDATE_POLL_MS * 5);
    expect(service.running()).toBe(false);
    expect(reload).not.toHaveBeenCalled();
  });

  it('doesn’t reload a tab that only watched someone else’s update', () => {
    const sub = service.watch().subscribe();
    vi.advanceTimersByTime(0);
    answer(updateInfo({ update: updateRun() }));
    vi.advanceTimersByTime(UPDATE_POLL_MS);
    answer(updateInfo({ latest: null, update: updateRun({ status: 'succeeded' }) }));
    expect(reload).not.toHaveBeenCalled();
    sub.unsubscribe();
  });

  it('gives up hope after 10 silent minutes, but keeps asking', () => {
    startUpdate();
    for (let t = 0; t < UPDATE_LOST_MS; t += UPDATE_POLL_MS) {
      expect(service.lost()).toBe(false);
      vi.advanceTimersByTime(UPDATE_POLL_MS);
      http.expectOne(UPDATE_URL).error(new ProgressEvent('error'));
    }
    expect(service.lost()).toBe(true);
    vi.advanceTimersByTime(UPDATE_POLL_MS);
    answer(updateInfo({ update: updateRun({ status: 'rolled_back' }) }));
    expect(service.lost()).toBe(false);
  });

  it.each([
    [409, { error: 'scan_running' }, { kind: 'busy', what: 'scan' }],
    [409, { error: 'upgrade_running' }, { kind: 'busy', what: 'upgrade' }],
    [409, { error: 'cannot_update', reason: 'pinned' }, { kind: 'cannot', reason: 'pinned' }],
    [409, { error: 'no_update' }, { kind: 'no-update' }],
    [500, { error: 'internal' }, { kind: 'server' }],
  ])('start: %i %o', (status, body, want) => {
    let got: unknown;
    service.start().subscribe((r) => (got = r));
    answer(body, status);
    expect(got).toEqual(want);
  });

  it('start joins an update that already runs', () => {
    let got: unknown = 'pending';
    service.start().subscribe((r) => (got = r));
    answer({ error: 'update_running' }, 409);
    answer(updateInfo({ update: updateRun({ status: 'failed' }) }));
    expect(got).toBeNull();
  });
});
```

- [ ] **Step 2: Run them to see them fail**

Run: `cd web && npx ng test --watch=false`

Expected: FAIL. `./update.service` and `./update.model` can’t be resolved.

- [ ] **Step 3: Implement**

Create `web/src/app/core/update/update.model.ts`:

```ts
/** GET and POST /api/update (internal/httpapi/selfupdate.go). */
export const UPDATE_URL = '/api/update';

/** dctri itself checks once a day; an open page asks it this often. */
export const UPDATE_REFRESH_MS = 60 * 60 * 1000;
/** While an update runs, ask this often. */
export const UPDATE_POLL_MS = 2_000;
/** Without an answer for this long, dctri isn't coming back by itself. */
export const UPDATE_LOST_MS = 10 * 60 * 1000;

export const UPDATE_DOCS_URL = 'https://github.com/minhducnguyen189/dctri#updating-dctri';

export type UpdateStatus = 'running' | 'succeeded' | 'failed' | 'rolled_back' | 'rollback_failed';

/** The running or last update. error, rollbackError and logTail are only sent to the admin. */
export interface UpdateRun {
  id: string;
  to: string;
  status: UpdateStatus;
  step: string;
  progress: { current: number; total: number };
  error: string;
  rollbackError: string;
  logTail: string;
}

export interface UpdateInfo {
  current: string;
  latest: string | null;
  releaseUrl: string;
  canUpdate: boolean;
  reason: string;
  update: UpdateRun | null;
}

/** Why an update didn't start. */
export type UpdateProblem =
  | { kind: 'busy'; what: 'scan' | 'evaluation' | 'pull' | 'upgrade' }
  | { kind: 'cannot'; reason: string }
  | { kind: 'no-update' }
  | { kind: 'unreachable' }
  | { kind: 'server' };

export function isUpdateInfo(v: unknown): v is UpdateInfo {
  const i = v as Partial<UpdateInfo> | null;
  return (
    typeof i?.current === 'string' &&
    (i.latest === null || typeof i.latest === 'string') &&
    typeof i.canUpdate === 'boolean' &&
    (i.update === null || typeof i.update?.status === 'string')
  );
}

/** The last update ended, but not on the new version. */
export function hasFailed(run: UpdateRun | null | undefined): boolean {
  return !!run && run.status !== 'running' && run.status !== 'succeeded';
}

const REASONS: Record<string, string> = {
  pinned: 'This dctri runs a fixed version, so it can’t replace itself.',
  custom_image: 'This dctri runs an image from another registry or a local build.',
  not_in_container: 'dctri couldn’t find the container it runs in.',
  container_id_set: 'DCTRI_CONTAINER_ID is set, and the new container would keep the old ID.',
  runtime_unavailable: 'The container runtime isn’t reachable.',
  auto_remove: 'The dctri container was started with --rm.',
  swarm: 'Docker Swarm manages the dctri container.',
  systemd: 'systemd manages the dctri container.',
  old_exists: 'A container from an earlier update is still there. Its name ends in -dctri-old.',
};

/** Why there is no Update now, as a sentence. */
export function reasonText(reason: string): string {
  return REASONS[reason] ?? 'The dctri container has settings that can’t be carried over.';
}
```

Create `web/src/app/core/update/update.service.ts`:

```ts
import { DOCUMENT } from '@angular/common';
import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, computed, inject, signal } from '@angular/core';
import {
  Observable,
  Subscription,
  catchError,
  exhaustMap,
  map,
  of,
  takeWhile,
  tap,
  timeout,
  timer,
} from 'rxjs';

import {
  UPDATE_LOST_MS,
  UPDATE_POLL_MS,
  UPDATE_REFRESH_MS,
  UPDATE_URL,
  UpdateInfo,
  UpdateProblem,
  isUpdateInfo,
} from './update.model';

/** Session storage key: the version this tab has just updated dctri to. */
const UPDATED_KEY = 'dctri-updated-to';

/** New dctri versions, and the update to one. Requests never error. */
@Injectable({ providedIn: 'root' })
export class UpdateService {
  private readonly http = inject(HttpClient);
  private readonly window = inject(DOCUMENT).defaultView;

  private readonly _info = signal<UpdateInfo | null>(null);
  private readonly _silent = signal(false);
  private readonly _lost = signal(false);
  private poll?: Subscription;
  private startedHere = false;
  private answeredAt = 0;

  /** null until the first answer. */
  readonly info = this._info.asReadonly();
  /** An update runs and dctri doesn't answer: it is being replaced. */
  readonly silent = this._silent.asReadonly();
  /** It hasn't answered for UPDATE_LOST_MS. */
  readonly lost = this._lost.asReadonly();
  readonly running = computed(() => this._info()?.update?.status === 'running');

  /** Asks now and every hour, while subscribed. */
  watch(): Observable<unknown> {
    return timer(0, UPDATE_REFRESH_MS).pipe(exhaustMap(() => this.load()));
  }

  /** POST /api/update. null: it started. */
  start(): Observable<UpdateProblem | null> {
    return this.http.post<unknown>(UPDATE_URL, null).pipe(
      map((b): UpdateProblem | null => {
        if (!isUpdateInfo(b)) return { kind: 'server' };
        this.startedHere = true;
        this.show(b);
        return null;
      }),
      catchError((err: unknown) => {
        const problem = toProblem(err);
        if (problem) return of(problem);
        this.startedHere = true; // already running, from another tab
        return this.load().pipe(map(() => null));
      }),
    );
  }

  /** The version this tab updated to just before the page was reloaded; only once. */
  takeUpdated(): string | null {
    const version = this.window?.sessionStorage.getItem(UPDATED_KEY) ?? null;
    this.window?.sessionStorage.removeItem(UPDATED_KEY);
    return version;
  }

  /** Emits whether dctri answered. */
  private load(): Observable<boolean> {
    return this.http.get<unknown>(UPDATE_URL).pipe(
      timeout(10_000),
      map((b) => {
        if (!isUpdateInfo(b)) return false;
        this.show(b);
        return true;
      }),
      catchError(() => of(false)),
    );
  }

  private show(info: UpdateInfo): void {
    this.answeredAt = Date.now();
    this._silent.set(false);
    this._lost.set(false);
    this._info.set(info);
    if (info.update?.status === 'running') this.follow();
    else if (info.update?.status === 'succeeded' && this.startedHere) this.reload(info.update.to);
  }

  private follow(): void {
    if (this.poll && !this.poll.closed) return;
    this.poll = timer(UPDATE_POLL_MS, UPDATE_POLL_MS)
      .pipe(
        exhaustMap(() => this.load()),
        tap((answered) => {
          if (answered) return;
          this._silent.set(true);
          if (Date.now() - this.answeredAt >= UPDATE_LOST_MS) this._lost.set(true);
        }),
        takeWhile(() => this.running()),
      )
      .subscribe();
  }

  /** The new version comes with its own UI. */
  private reload(version: string): void {
    this.startedHere = false;
    this.window?.sessionStorage.setItem(UPDATED_KEY, version);
    this.window?.location.reload();
  }
}

/** null: an update is already running. */
function toProblem(err: unknown): UpdateProblem | null {
  if (!(err instanceof HttpErrorResponse) || err.status === 0) return { kind: 'unreachable' };
  const body = err.error as { error?: unknown; reason?: unknown } | null;
  switch (body?.error) {
    case 'update_running':
    case 'updating':
      return null;
    case 'scan_running':
      return { kind: 'busy', what: 'scan' };
    case 'evaluation_running':
      return { kind: 'busy', what: 'evaluation' };
    case 'pull_running':
      return { kind: 'busy', what: 'pull' };
    case 'upgrade_running':
      return { kind: 'busy', what: 'upgrade' };
    case 'cannot_update':
      return { kind: 'cannot', reason: String(body.reason) };
    case 'no_update':
      return { kind: 'no-update' };
    default:
      return { kind: 'server' };
  }
}
```

- [ ] **Step 4: Run the tests and linters**

Run: `cd web && npx ng test --watch=false`

Expected: PASS.

Run: `cd web && npx prettier --list-different src/app/core/update`

Expected: no output.

- [ ] **Step 5: Commit**

```bash
git add web/src/app/core/update/update.fixtures.ts web/src/app/core/update/update.model.ts web/src/app/core/update/update.service.spec.ts web/src/app/core/update/update.service.ts
git commit -m "Feat: Follow dctri updates in the browser"
```

---

### Task 9: Sidebar entry and dialog

One entry at the bottom of the sidebar opens one dialog. It can’t be closed while dctri is being replaced.

**Files:**
- Modify: `web/src/app/shell/app-shell.html`
- Modify: `web/src/app/shell/app-shell.scss`
- Test: `web/src/app/shell/app-shell.spec.ts`
- Modify: `web/src/app/shell/app-shell.ts`
- Create: `web/src/app/shell/update-dialog.html`
- Create: `web/src/app/shell/update-dialog.scss`
- Test: `web/src/app/shell/update-dialog.spec.ts`
- Create: `web/src/app/shell/update-dialog.ts`

**Interfaces:**
- Consumes: Task 8; `Banner`, `AuthService`, `MatDialog`.
- Produces: `UpdateDialog`; `AppShell.updateEntry`, `AppShell.updatedTo`, `AppShell.openUpdate()`.

- [ ] **Step 1: Write the failing tests**

Modify `web/src/app/shell/app-shell.spec.ts`:

```diff
@@ -1,13 +1,19 @@
 import { provideHttpClient } from '@angular/common/http';
 import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
-import { Component, signal } from '@angular/core';
+import { Component, computed, signal } from '@angular/core';
 import { TestBed } from '@angular/core/testing';
+import { MatDialog } from '@angular/material/dialog';
 import { Router, provideRouter } from '@angular/router';
 import { RouterTestingHarness } from '@angular/router/testing';
+import { EMPTY } from 'rxjs';
 
 import { AuthService, LOGOUT_URL } from '../core/auth/auth.service';
 import { RuntimeStatusService } from '../core/runtime/runtime-status.service';
 import { RuntimeState, SETUP_DOCS_URL } from '../core/runtime/runtime.model';
+import { updateInfo, updateRun } from '../core/update/update.fixtures';
+import { UpdateInfo } from '../core/update/update.model';
+import { UpdateService } from '../core/update/update.service';
 import { AppShell } from './app-shell';
+import { UpdateDialog } from './update-dialog';
 
 @Component({ template: '<h1>Images</h1>' })
@@ -20,4 +26,6 @@ describe('AppShell', () => {
   let runtimeState: ReturnType<typeof signal<RuntimeState>>;
   let check: ReturnType<typeof vi.fn>;
+  let update: ReturnType<typeof signal<UpdateInfo | null>>;
+  let updatedTo: string | null;
   const el = () =>
     harness.routeNativeElement!.ownerDocument.querySelector('app-shell') as HTMLElement;
@@ -29,4 +37,6 @@ describe('AppShell', () => {
     runtimeState = signal<RuntimeState>({ kind: 'unknown' });
     check = vi.fn();
+    update = signal<UpdateInfo | null>(null);
+    updatedTo = null;
     TestBed.configureTestingModule({
       providers: [
@@ -42,4 +52,13 @@ describe('AppShell', () => {
         ]),
         { provide: RuntimeStatusService, useValue: { state: runtimeState.asReadonly(), check } },
+        {
+          provide: UpdateService,
+          useValue: {
+            info: update,
+            running: computed(() => update()?.update?.status === 'running'),
+            watch: () => EMPTY,
+            takeUpdated: () => updatedTo,
+          },
+        },
         provideHttpClient(),
         provideHttpClientTesting(),
@@ -74,4 +93,25 @@ describe('AppShell', () => {
   }
 
+  it('the sidebar names a new dctri version and opens the dialog', async () => {
+    expect(el().querySelector('.update')).toBeNull();
+    const show = async (info: UpdateInfo) => {
+      update.set(info);
+      harness.detectChanges();
+      await harness.fixture.whenStable();
+      return text('.update');
+    };
+    expect(await show(updateInfo())).toBe('Update available: 1.2.0');
+    expect(await show(updateInfo({ update: updateRun() }))).toBe('Updating…');
+    const failed = updateInfo({ update: updateRun({ status: 'rolled_back' }) });
+    expect(await show(failed)).toBe('Update failed');
+    const succeeded = updateRun({ status: 'succeeded' });
+    expect(await show(updateInfo({ latest: null, update: succeeded }))).toBeNull();
+
+    await show(updateInfo());
+    const open = vi.spyOn(TestBed.inject(MatDialog), 'open').mockReturnValue(null as never);
+    el().querySelector<HTMLButtonElement>('.update')!.click();
+    expect(open).toHaveBeenCalledWith(UpdateDialog, expect.anything());
+  });
+
   it('shows the signed-in username and marks Images as the current page', () => {
     expect(text('.who')).toBe('Signed in as admin');
```

Create `web/src/app/shell/update-dialog.spec.ts`:

```ts
import { signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MatDialogRef } from '@angular/material/dialog';
import { Subject } from 'rxjs';

import { AuthService } from '../core/auth/auth.service';
import { updateInfo, updateRun } from '../core/update/update.fixtures';
import { UpdateInfo, UpdateProblem } from '../core/update/update.model';
import { UpdateService } from '../core/update/update.service';
import { UpdateDialog } from './update-dialog';

describe('UpdateDialog', () => {
  let fixture: ComponentFixture<UpdateDialog>;
  let el: HTMLElement;
  let ref: { close: ReturnType<typeof vi.fn>; disableClose: boolean };
  let started: Subject<UpdateProblem | null>;
  const info = signal<UpdateInfo | null>(null);
  const silent = signal(false);
  const lost = signal(false);

  async function open(shown: UpdateInfo, isAdmin = true) {
    info.set(shown);
    silent.set(false);
    lost.set(false);
    started = new Subject();
    ref = { close: vi.fn(), disableClose: false };
    const updates = {
      info,
      silent,
      lost,
      running: () => info()?.update?.status === 'running',
      start: vi.fn(() => started),
    };
    await TestBed.configureTestingModule({
      imports: [UpdateDialog],
      providers: [
        { provide: MatDialogRef, useValue: ref },
        { provide: UpdateService, useValue: updates },
        { provide: AuthService, useValue: { user: signal({ isAdmin }) } },
      ],
    }).compileComponents();
    fixture = TestBed.createComponent(UpdateDialog);
    el = fixture.nativeElement as HTMLElement;
    await settle();
  }

  async function settle() {
    fixture.detectChanges();
    await fixture.whenStable();
  }

  const text = (sel: string) =>
    el.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim() ?? null;
  const updateButton = () => el.querySelector<HTMLButtonElement>('button.update');

  it('admin: versions, release notes and Update now', async () => {
    await open(updateInfo());
    expect(text('h2')).toBe('dctri 1.2.0 is available');
    expect(el.textContent).toContain('You’re running 1.1.0.');
    expect(el.textContent).toContain('Your data and settings are kept.');
    expect(el.querySelector<HTMLAnchorElement>('a.notes')!.href).toContain('/releases/tag/v1.2.0');
    expect(text('button.update')).toBe('Update now');
  });

  it('other users are sent to the admin', async () => {
    await open(updateInfo({ canUpdate: false }), false);
    expect(text('.ask')).toBe('Ask the admin to update dctri.');
    expect(updateButton()).toBeNull();
    expect(el.querySelector('.manual')).toBeNull();
  });

  it('pinned: the manual steps instead of Update now', async () => {
    await open(updateInfo({ canUpdate: false, reason: 'pinned' }));
    expect(text('.manual')).toContain('fixed version');
    expect(text('.manual')).toContain('DCTRI_IMAGE');
    expect(updateButton()).toBeNull();
  });

  it('an unknown reason still gets a sentence', async () => {
    await open(updateInfo({ canUpdate: false, reason: 'from_the_future' }));
    expect(text('.manual')).toContain('can’t be carried over');
  });

  it('says what has to finish first', async () => {
    await open(updateInfo());
    updateButton()!.click();
    await settle();
    expect(text('button.update')).toBe('Starting…');
    started.next({ kind: 'busy', what: 'scan' });
    await settle();
    expect(text('.problem')).toBe('A scan is running. Try again when it has finished.');
    expect(text('button.update')).toBe('Update now');
  });

  it('pulling: progress, and it can be closed', async () => {
    await open(updateInfo({ update: updateRun({ progress: { current: 30, total: 90 } }) }));
    expect(text('p[role=status]')).toBe('Downloading the new version… 33%');
    expect(ref.disableClose).toBe(false);
    expect(text('button.cancel')).toBe('Close');
  });

  it('replacing: can’t be closed; the same while dctri doesn’t answer', async () => {
    await open(updateInfo({ update: updateRun({ step: 'handover' }) }));
    expect(text('p[role=status]')).toBe('Restarting dctri…');
    expect(ref.disableClose).toBe(true);
    info.set(updateInfo({ update: updateRun() }));
    silent.set(true);
    await settle();
    expect(text('p[role=status]')).toBe('Restarting dctri…');
  });

  it('lost: how to look for the containers', async () => {
    await open(updateInfo({ update: updateRun({ step: 'waiting' }) }));
    lost.set(true);
    await settle();
    expect(text('h2')).toBe('dctri hasn’t come back');
    expect(text('.log')).toContain('-dctri-update');
    expect(ref.disableClose).toBe(false);
  });

  it('failed: the reason, the log and Try again, for the admin only', async () => {
    const update = updateRun({ status: 'rolled_back', error: 'It exited.', logTail: 'boom' });
    await open(updateInfo({ update }));
    expect(text('h2')).toBe('The update to 1.2.0 failed');
    expect(text('.failure')).toBe('It exited.');
    expect(text('.log')).toBe('boom');
    expect(text('button.update')).toBe('Try again');
  });
});
```

- [ ] **Step 2: Run them to see them fail**

Run: `cd web && npx ng test --watch=false`

Expected: FAIL. `./update-dialog` can’t be resolved.

- [ ] **Step 3: Implement**

Modify `web/src/app/shell/app-shell.html`:

```diff
@@ -111,4 +111,9 @@
       Settings
     </a>
+    @if (updateEntry(); as entry) {
+      <button type="button" class="update" [class.failed]="entry.failed" (click)="openUpdate()">
+        {{ entry.label }}
+      </button>
+    }
   </nav>
 
@@ -205,4 +210,9 @@
         }
       }
+      @if (updatedTo(); as version) {
+        <app-banner tone="ok" role="status" class="updated">
+          dctri was updated to {{ version }}.
+        </app-banner>
+      }
       <div class="runtime-status" role="status" aria-atomic="true">
         @if (runtimeDown() && runtimePage()) {
```

Modify `web/src/app/shell/app-shell.scss`:

```diff
@@ -67,4 +67,35 @@
 }
 
+.update {
+  width: 100%;
+  min-height: 44px;
+  margin-top: 14px;
+  padding: 6px 12px;
+  border: 1.5px dashed var(--nav-stitch);
+  border-radius: 12px;
+  background: none;
+  color: var(--nav-ink);
+  font: inherit;
+  font-weight: 700;
+  text-align: left;
+  cursor: pointer;
+
+  &:focus-visible {
+    outline: 3px solid var(--nav-ink);
+    outline-offset: 2px;
+  }
+
+  &.failed {
+    border: 0;
+    background: var(--err-bg);
+    color: var(--ink);
+  }
+}
+
+.updated {
+  max-width: 640px;
+  margin: 0 0 16px;
+}
+
 .main {
   flex: 1;
```

Modify `web/src/app/shell/app-shell.ts`:

```diff
@@ -1,5 +1,6 @@
 import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
-import { toSignal } from '@angular/core/rxjs-interop';
+import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
 import { MatButton } from '@angular/material/button';
+import { MatDialog } from '@angular/material/dialog';
 import { NavigationEnd, Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
 import { filter, map, tap } from 'rxjs';
@@ -8,7 +9,10 @@ import { AuthService } from '../core/auth/auth.service';
 import { RuntimeStatusService } from '../core/runtime/runtime-status.service';
 import { SETUP_DOCS_URL, runtimeLabel } from '../core/runtime/runtime.model';
+import { hasFailed } from '../core/update/update.model';
+import { UpdateService } from '../core/update/update.service';
 import { Banner } from '../shared/banner/banner';
 import { StatusChip } from '../shared/status-chip/status-chip';
 import { ThemeSwitch } from '../shared/theme-switch/theme-switch';
+import { UpdateDialog } from './update-dialog';
 
 export type LogoutState = 'idle' | 'busy' | 'failed-unreachable' | 'failed-server';
@@ -32,4 +36,7 @@ export class AppShell {
   private readonly runtime = inject(RuntimeStatusService);
 
+  private readonly updates = inject(UpdateService);
+  private readonly dialog = inject(MatDialog);
+
   readonly user = this.auth.user;
   readonly logoutState = signal<LogoutState>('idle');
@@ -54,6 +61,17 @@ export class AppShell {
   );
 
+  /** The sidebar entry about a new dctri version; null hides it. */
+  readonly updateEntry = computed(() => {
+    const info = this.updates.info();
+    if (this.updates.running()) return { label: 'Updating…', failed: false };
+    if (hasFailed(info?.update)) return { label: 'Update failed', failed: true };
+    return info?.latest ? { label: `Update available: ${info.latest}`, failed: false } : null;
+  });
+  /** Set right after this tab updated dctri. */
+  readonly updatedTo = signal(this.updates.takeUpdated());
+
   constructor() {
     this.runtime.check(); // the host label needs it on every page
+    this.updates.watch().pipe(takeUntilDestroyed()).subscribe();
   }
 
@@ -72,4 +90,13 @@ export class AppShell {
   }
 
+  openUpdate(): void {
+    this.dialog.open(UpdateDialog, {
+      ariaLabelledBy: 'update-title',
+      width: '480px',
+      maxWidth: 'calc(100vw - 32px)',
+      maxHeight: 'calc(100vh - 32px)',
+    });
+  }
+
   private isRuntimeRoute(): boolean {
     let r = this.router.routerState.snapshot.root;
```

Create `web/src/app/shell/update-dialog.html`:

```html
@let i = info();
@switch (view()) {
  @case ('available') {
    @if (failed() && i?.update; as run) {
      <h2 id="update-title">The update to {{ run.to }} failed</h2>
      @if (run.status === 'rollback_failed') {
        <p>dctri {{ i?.current }} is running, but the update couldn’t be undone completely.</p>
      } @else {
        <p>dctri {{ i?.current }} is running again, with your data.</p>
      }
      @if (isAdmin) {
        <app-banner tone="err" class="failure">
          {{ run.error }}
          @if (run.rollbackError) {
            <br />{{ run.rollbackError }}
          }
        </app-banner>
        @if (run.logTail) {
          <h3>Last log lines of the new version</h3>
          <pre class="log" tabindex="0">{{ run.logTail }}</pre>
        }
      }
    } @else if (i?.latest) {
      <h2 id="update-title">dctri {{ i?.latest }} is available</h2>
      <p>You’re running {{ i?.current }}.</p>
    } @else {
      <h2 id="update-title">dctri is up to date</h2>
      <p>You’re running {{ i?.current }}.</p>
    }
    @if (i?.latest) {
      <p>
        <a class="notes" [href]="i?.releaseUrl" target="_blank" rel="noopener">Release notes</a>
      </p>
      @if (!isAdmin) {
        <p class="ask">Ask the admin to update dctri.</p>
      } @else if (manual()) {
        <app-banner tone="info" class="manual">
          {{ manual() }}
          @if (pinned()) {
            Change the version in <code>DCTRI_IMAGE</code> or your compose file, then run
            <code>docker compose up -d</code>.
          }
          <a [href]="docsUrl" target="_blank" rel="noopener">How to update by hand</a>
        </app-banner>
      } @else {
        <p>dctri is offline for a short time while it updates. Your data and settings are kept.</p>
      }
    }
    @if (problemText()) {
      <app-banner tone="err" role="alert" class="problem">{{ problemText() }}</app-banner>
    }
    <div class="actions">
      @if (i?.canUpdate) {
        <button matButton type="button" class="stitched cancel" (click)="close()">Cancel</button>
        <button
          matButton="filled"
          type="button"
          class="stitched update"
          [attr.aria-disabled]="starting() ? 'true' : null"
          (click)="start()"
        >
          {{ starting() ? 'Starting…' : failed() ? 'Try again' : 'Update now' }}
        </button>
      } @else {
        <button matButton type="button" class="stitched cancel" (click)="close()">Close</button>
      }
    </div>
  }
  @case ('pulling') {
    <h2 id="update-title">Updating dctri to {{ i?.update?.to }}</h2>
    <p role="status">
      Downloading the new version…
      @if (percent() !== null) {
        {{ percent() }}%
      }
    </p>
    <progress [attr.value]="percent()" max="100" aria-label="Download"></progress>
    <p>You can close this. The update continues, and dctri restarts when it’s ready.</p>
    <div class="actions">
      <button matButton type="button" class="stitched cancel" (click)="close()">Close</button>
    </div>
  }
  @case ('replacing') {
    <h2 id="update-title">Updating dctri to {{ i?.update?.to }}</h2>
    <p role="status"><span class="spin" aria-hidden="true"></span> Restarting dctri…</p>
    <p>This page continues by itself. It can take a few minutes.</p>
  }
  @case ('lost') {
    <h2 id="update-title">dctri hasn’t come back</h2>
    <p role="status">
      There has been no answer for 10 minutes. On the host, look for a container whose name ends in
      <code>-dctri-old</code>, and read the log of the one that ends in <code>-dctri-update</code>:
    </p>
    <pre class="log" tabindex="0">
docker ps -a
docker logs &lt;name&gt;-dctri-update</pre>
    <p>
      <a [href]="docsUrl" target="_blank" rel="noopener">How to recover from a failed update</a>
    </p>
    <div class="actions">
      <button matButton type="button" class="stitched cancel" (click)="close()">Close</button>
    </div>
  }
}
```

Create `web/src/app/shell/update-dialog.scss`:

```scss
:host {
  display: block;
  padding: 24px 26px;
  color: var(--ink);
}

h2 {
  margin: 0 0 8px;
  font-size: 24px;
  font-weight: 800;
  letter-spacing: -0.01em;
  line-height: 1.25;
  overflow-wrap: anywhere;
}

h3 {
  margin: 16px 0 6px;
  font-size: 14px;
}

p {
  margin: 6px 0;
}

a {
  color: inherit;
  font-weight: 700;
}

progress {
  width: 100%;
  margin: 10px 0;
  accent-color: var(--denim);
}

.log {
  max-height: 200px;
  margin: 8px 0;
  padding: 10px 12px;
  overflow: auto;
  border-radius: 8px;
  background: var(--code);
  font-family: var(--font-mono);
  font-size: 12px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

code {
  padding: 1px 5px;
  border-radius: 5px;
  background: var(--code);
  font-family: var(--font-mono);
  font-size: 12px;
}

.actions {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
  margin-top: 18px;
}

.spin {
  display: inline-block;
  width: 14px;
  height: 14px;
  margin-right: 6px;
  vertical-align: -2px;
  border-radius: 50%;
  border: 2px solid var(--line);
  border-top-color: var(--ink);
  animation: spin 0.8s linear infinite;

  @media (prefers-reduced-motion: reduce) {
    animation-duration: 2.4s;
  }
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}
```

Create `web/src/app/shell/update-dialog.ts`:

```ts
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
} from '@angular/core';
import { MatButton } from '@angular/material/button';
import { MatDialogRef } from '@angular/material/dialog';

import { AuthService } from '../core/auth/auth.service';
import { UPDATE_DOCS_URL, UpdateProblem, hasFailed, reasonText } from '../core/update/update.model';
import { UpdateService } from '../core/update/update.service';
import { Banner } from '../shared/banner/banner';

type View = 'available' | 'pulling' | 'replacing' | 'lost';

const BUSY = {
  scan: 'A scan is running.',
  evaluation: 'An evaluation is running.',
  pull: 'An image is being pulled.',
  upgrade: 'A container upgrade is running.',
} as const;

/** A new dctri version: what it is, and for the admin the update to it. */
@Component({
  selector: 'app-update-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Banner, MatButton],
  templateUrl: './update-dialog.html',
  styleUrl: './update-dialog.scss',
})
export class UpdateDialog {
  private readonly updates = inject(UpdateService);
  private readonly ref = inject<MatDialogRef<UpdateDialog>>(MatDialogRef);

  protected readonly isAdmin = inject(AuthService).user()?.isAdmin === true;
  protected readonly docsUrl = UPDATE_DOCS_URL;
  protected readonly info = this.updates.info;
  protected readonly starting = signal(false);
  protected readonly problem = signal<UpdateProblem | null>(null);

  protected readonly view = computed<View>(() => {
    if (!this.updates.running()) return 'available';
    if (this.updates.lost()) return 'lost';
    const pulling = this.info()?.update?.step === 'pulling' && !this.updates.silent();
    return pulling ? 'pulling' : 'replacing';
  });
  protected readonly failed = computed(() => hasFailed(this.info()?.update));
  /** Percent downloaded; null until the size is known. */
  protected readonly percent = computed(() => {
    const p = this.info()?.update?.progress;
    return p && p.total > 0 ? Math.min(100, Math.floor((100 * p.current) / p.total)) : null;
  });
  protected readonly manual = computed(() => {
    const i = this.info();
    return i?.latest && this.isAdmin && !i.canUpdate ? reasonText(i.reason) : null;
  });
  protected readonly pinned = computed(() => this.info()?.reason === 'pinned');
  protected readonly problemText = computed(() => {
    const p = this.problem();
    switch (p?.kind) {
      case undefined:
        return null;
      case 'busy':
        return `${BUSY[p.what]} Try again when it has finished.`;
      case 'cannot':
        return reasonText(p.reason);
      case 'no-update':
        return 'dctri is already up to date.';
      case 'unreachable':
        return 'The server didn’t respond. Check that the dctri container is running, then try again.';
      case 'server':
        return 'Something went wrong on the server. Check the logs of the dctri container, then try again.';
    }
  });

  constructor() {
    effect(() => (this.ref.disableClose = this.view() === 'replacing'));
  }

  protected close(): void {
    this.ref.close();
  }

  protected start(): void {
    if (this.starting()) return;
    this.starting.set(true);
    this.problem.set(null);
    this.updates.start().subscribe((problem) => {
      this.starting.set(false);
      this.problem.set(problem);
    });
  }
}
```

- [ ] **Step 4: Build for production**

Run: `cd web && npx ng build --configuration production`

Expected: `Application bundle generation complete.` The four budget warnings for existing pages (`scan-compare-page`, `scan-result-page`, `images-page`, `containers-page`) were there before.

- [ ] **Step 5: Run the tests and linters**

Run: `cd web && npx ng test --watch=false`

Expected: PASS.

Run: `cd web && npx prettier --list-different src/app/shell`

Expected: no output.

- [ ] **Step 6: Commit**

```bash
git add web/src/app/shell/app-shell.html web/src/app/shell/app-shell.scss web/src/app/shell/app-shell.spec.ts web/src/app/shell/app-shell.ts web/src/app/shell/update-dialog.html web/src/app/shell/update-dialog.scss web/src/app/shell/update-dialog.spec.ts web/src/app/shell/update-dialog.ts
git commit -m "Feat: Show new dctri versions in the sidebar"
```

---

### Task 10: Smoke test, CI and documentation

The smoke script starts the helper itself with a prepared state file. It needs no release to update to and uses its own image name, never the official one.

**Files:**
- Modify: `.env.example`
- Modify: `.github/workflows/ci.yml`
- Modify: `Makefile`
- Modify: `README.md`
- Modify: `compose.podman.yaml`
- Modify: `compose.yaml`
- Create: `scripts/smoke-self-update.sh`

**Interfaces:**
- Consumes: The `self-update` command and the state file.
- Produces: `scripts/smoke-self-update.sh <docker|podman>`; `DCTRI_UPDATE_CHECK` in both compose files; the README section “Updating dctri”, which the UI links to as `#updating-dctri`.

- [ ] **Step 1: Add the script, the CI step and the documentation**

Modify `.env.example`:

```diff
@@ -16,4 +16,7 @@
 # DCTRI_COOKIE_SECURE=auto
 
+# Look for a new dctri release once a day (default true). false sends no request.
+# DCTRI_UPDATE_CHECK=false
+
 # Timezone scan schedules run in, an IANA name (default UTC).
 # TZ=Europe/Berlin
```

Modify `.github/workflows/ci.yml`:

```diff
@@ -73,4 +73,7 @@ jobs:
         run: scripts/smoke.sh docker --no-socket
 
+      - name: Smoke test (Docker, self-update)
+        run: scripts/smoke-self-update.sh docker
+
   image:
     needs: smoke
```

Modify `Makefile`:

```diff
@@ -41,4 +41,5 @@ image:
 smoke:
 	scripts/smoke.sh $(ENGINE)
+	scripts/smoke-self-update.sh $(ENGINE)
 
 clean:
```

Modify `README.md`:

````diff
@@ -71,4 +71,5 @@ Without a socket the app still starts: the UI loads, `/api/health` reports `"run
 | `DCTRI_SCAN_TIMEOUT` | `15m` | Time limit for one scan, DB download included (a Go duration: `30m`, `1h`). A scan that runs over is stopped and marked failed. |
 | `DCTRI_CONTAINER_ID` | auto-detect | dctri's own container ID (12 to 64 hex characters), protected from Stop, Restart, Upgrade and Remove. Set it only if the log says `dctri container not detected` while dctri runs in a container. |
+| `DCTRI_UPDATE_CHECK` | `true` | Look for a new dctri release at startup and once a day (see [Updating dctri](#updating-dctri)). `false` turns it off. |
 | `TZ` | `UTC` | Timezone scan schedules run in and are shown in, an IANA name such as `Europe/Berlin`. dctri does not start with a name it doesn't know. |
 
@@ -200,5 +201,5 @@ Limits:
 - **Compose**: your compose file isn't changed, so `compose up` goes back to the tag it names.
 - **Podman pods**: the new container runs outside the pod. A container that uses its pod's network can't be upgraded.
-- Containers started with `--rm`, managed by Swarm, systemd or Quadlet, or whose network another container uses can't be upgraded. Neither can dctri itself.
+- Containers started with `--rm`, managed by Swarm, systemd or Quadlet, or whose network another container uses can't be upgraded. dctri itself is updated [another way](#updating-dctri).
 - A custom MAC address isn't carried over. Podman's API doesn't report static IPs, so on Podman the new container gets a new address.
 - If the old container can't be removed, it stays as `<name>-dctri-old`. Remove it before the next upgrade.
@@ -207,4 +208,47 @@ Limits:
 The page uses `GET /api/containers/{id}/upgrade-options`, `POST /api/containers/{id}/upgrade` `{"ref":"…","imageId":"sha256:…"}` (`202` with the upgrade), `GET /api/upgrades` (the 10 newest) and `GET /api/upgrades/{id}` (adds `logTail`). While an upgrade runs, the other container actions answer `409 upgrade_in_progress`.
 
+## Updating dctri
+
+dctri reads its own tags on `ghcr.io/minhducnguyen189/dctri` at startup and once a day. That tells ghcr.io the host's IP address and, in the user agent, the dctri version. Set `DCTRI_UPDATE_CHECK=false` to turn it off. When there is a newer release, **Update available** appears in the sidebar with a link to the release notes. Builds from `main` (`:edge`) aren't checked.
+
+### In one click
+
+The admin selects **Update available**, then **Update now**. It is refused while a scan, evaluation, pull or container upgrade is running.
+
+1. dctri pulls the new image. It keeps running, and if the pull fails nothing has changed.
+2. It starts a helper container, `<name>-dctri-update`, from the image it runs now, and refuses other requests.
+3. The helper stops dctri, copies the database to `/data/self-update/dctri.db`, renames the container to `<name>-dctri-old`, and starts the new version with the same name, ports, volumes and settings.
+4. Once the new version is healthy (within 5 minutes), the helper removes the old container, the copy and itself. If not, it removes the new container and brings back the old one, the database copy and the old `:latest` image. **Update failed** in the sidebar shows why. Changes made in the new version until then are lost.
+
+After a reboot in between, the helper continues. On Podman that needs `podman-restart.service`, as for dctri itself.
+
+**Update now** needs a container created from `ghcr.io/minhducnguyen189/dctri:latest`. It isn't offered for a fixed version, an image from elsewhere, a container run with `--rm` or managed by Swarm, systemd or Quadlet, or when `DCTRI_CONTAINER_ID` is set.
+
+### By hand
+
+With a fixed version, first change it in `DCTRI_IMAGE` or your compose file. Download a [backup](#backup), then run:
+
+```bash
+docker compose pull
+docker compose up -d
+```
+
+dctri 1.0.0 can't update itself, so update from it this way once.
+
+### When dctri doesn't come back
+
+```bash
+docker ps -a
+docker logs <name>-dctri-update
+```
+
+If the helper is still running, it is still working or waiting for the runtime. If it is gone and the old container is still called `<name>-dctri-old`:
+
+1. Remove the new container if there is one: `docker rm -f <name>`.
+2. If `/data/self-update/dctri.db` exists, put it back: `docker run --rm -v <data volume>:/data alpine sh -c 'cd /data && rm -f dctri.db-wal dctri.db-shm && mv self-update/dctri.db dctri.db'`.
+3. `docker rename <name>-dctri-old <name>`, then `docker start <name>`.
+
+The page uses `GET /api/update` (signed in) and `POST /api/update` (admin, `202`). While dctri is being replaced, the API answers `503 {"error":"updating"}`.
+
 ## Users
````

Modify `compose.podman.yaml`:

```diff
@@ -13,4 +13,5 @@ services:
     environment:
       DCTRI_COOKIE_SECURE: ${DCTRI_COOKIE_SECURE:-auto}  # see README "First-run setup"
+      DCTRI_UPDATE_CHECK: ${DCTRI_UPDATE_CHECK:-true}  # daily look for a new dctri release
       TZ: ${TZ:-UTC}   # timezone scan schedules run in, e.g. Europe/Berlin
     volumes:
```

Modify `compose.yaml`:

```diff
@@ -9,4 +9,5 @@ services:
     environment:
       DCTRI_COOKIE_SECURE: ${DCTRI_COOKIE_SECURE:-auto}  # see README "First-run setup"
+      DCTRI_UPDATE_CHECK: ${DCTRI_UPDATE_CHECK:-true}  # daily look for a new dctri release
       TZ: ${TZ:-UTC}   # timezone scan schedules run in, e.g. Europe/Berlin
     volumes:
```

Create `scripts/smoke-self-update.sh`:

```bash
#!/usr/bin/env bash
# End-to-end check of the self-update helper: it replaces a running dctri with
# a good version, then rolls back one that changes the database and exits.
#
# Usage: scripts/smoke-self-update.sh <docker|podman>
#
#   DCTRI_IMAGE  image to test (default: localhost/dctri:dev)
#   SMOKE_PORT   host port (default 18090)
#
# It starts the helper itself, with the state file dctri would have written, so
# it needs no registry and never touches the official image's tags.
set -euo pipefail

ENGINE=${1:?usage: smoke-self-update.sh <docker|podman>}
IMAGE=${DCTRI_IMAGE:-localhost/dctri:dev}
PORT=${SMOKE_PORT:-18090}
NAME=dctri-smoke-self
REF=localhost/$NAME:latest
BASE=http://127.0.0.1:$PORT
ALPINE=docker.io/library/alpine:3
case "$ENGINE" in
  docker) SOCKET=/var/run/docker.sock ;;
  podman)
    SOCKET=${PODMAN_SOCKET:-/run/podman/podman.sock}
    [[ $(id -u) -eq 0 || -n ${PODMAN_SOCKET:-} ]] || SOCKET=${XDG_RUNTIME_DIR:?}/podman/podman.sock
    ;;
  *) echo "engine must be docker or podman" >&2; exit 2 ;;
esac

step() { printf '\n==> %s\n' "$*"; }
fail() {
  echo "FAIL: $*" >&2
  "$ENGINE" ps -a --filter "name=$NAME" >&2 || true
  "$ENGINE" logs "$NAME-dctri-update" 2>&1 | tail -n 20 >&2 || true
  exit 1
}
JAR=$(mktemp)
cleanup() {
  rm -f "$JAR"
  "$ENGINE" rm -f "$NAME-dctri-update" "$NAME" "$NAME-dctri-old" >/dev/null 2>&1 || true
  "$ENGINE" volume rm "$NAME-data" >/dev/null 2>&1 || true
  "$ENGINE" rmi -f "$REF" >/dev/null 2>&1 || true
}
trap cleanup EXIT
cleanup
JAR=$(mktemp)

field() { "$ENGINE" inspect --format "$1" "$NAME"; }
image_id() { "$ENGINE" image inspect --format '{{.Id}}' "$1" | sed 's/^sha256://'; }
running_image() { field '{{.Image}}' | sed 's/^sha256://'; }
in_data() { "$ENGINE" run --rm -i -v "$NAME-data:/data" "$ALPINE" "$@"; }
build() { "$ENGINE" build -q -t "$REF" - >/dev/null; }
session() { curl -sS -o /dev/null -w '%{http_code}' -b "$JAR" "$BASE/api/session"; }
wait_up() {
  for _ in $(seq 1 60); do curl -fsS "$BASE/api/health" >/dev/null 2>&1 && return; sleep 1; done
  fail "dctri doesn't answer"
}

run_helper() { # updates $NAME to the image $REF names now; prints the state file
  local old
  old=$(running_image)
  in_data sh -c 'mkdir -p /data/self-update && cat > /data/self-update/state.json' <<JSON
{"format":1,"id":"smoke","from":"1.0.0","to":"1.1.0","status":"running","step":"handover","imageRef":"$REF",
 "containerName":"$NAME","oldContainerId":"$(field '{{.Id}}')","oldImageId":"sha256:$old","newImageId":"sha256:$(image_id "$REF")",
 "recorded":true,"startedAt":"2026-01-01T00:00:00Z"}
JSON
  "$ENGINE" run -d --name "$NAME-dctri-update" --label io.dctri.self-update=smoke --network none --restart unless-stopped \
    --security-opt label=disable -v "$SOCKET:/var/run/docker.sock" -v "$NAME-data:/data" "$IMAGE" self-update >/dev/null
  for _ in $(seq 1 120); do
    "$ENGINE" container inspect "$NAME-dctri-update" >/dev/null 2>&1 || break
    # Podman without systemd timers never runs scheduled checks; trigger one.
    [[ $ENGINE == podman ]] && podman healthcheck run "$NAME" >/dev/null 2>&1 || true
    sleep 1
  done
  "$ENGINE" container inspect "$NAME-dctri-update" >/dev/null 2>&1 && fail "the helper is still there after 2 minutes"
  in_data cat /data/self-update/state.json
}

step "start dctri"
"$ENGINE" tag "$IMAGE" "$REF"
# See smoke.sh: Docker needs the image's own healthcheck, Podman the JSON form.
health=(--health-interval 2s)
[[ $ENGINE == podman ]] && health+=(--health-cmd '["/usr/local/bin/dctri","healthcheck"]')
"$ENGINE" run -d --name "$NAME" --restart unless-stopped -p "127.0.0.1:$PORT:8080" -e DCTRI_SCAN_TIMEOUT=7m -e DCTRI_UPDATE_CHECK=false \
  "${health[@]}" --security-opt label=disable -v "$SOCKET:/var/run/docker.sock" -v "$NAME-data:/data" "$REF" >/dev/null
wait_up
curl -fsS -o /dev/null -c "$JAR" -H 'Content-Type: application/json' "$BASE/api/setup" \
  -d '{"username":"smoke-admin","password":"smoke test password","passwordConfirm":"smoke test password"}'

step "update to a good version"
OLD_ID=$(field '{{.Id}}')
build <<EOF2
FROM $IMAGE
LABEL smoke=good
EOF2
GOOD=$(image_id "$REF")
STATE=$(run_helper)
[[ $STATE == *'"status": "succeeded"'* ]] || fail "state: $STATE"
[[ $(running_image) == "$GOOD" && $(field '{{.Id}}') != "$OLD_ID" ]] || fail "the container wasn't replaced"
[[ $(field '{{.Config.Env}}') == *DCTRI_SCAN_TIMEOUT=7m* ]] || fail "a setting was lost"
"$ENGINE" container inspect "$NAME-dctri-old" >/dev/null 2>&1 && fail "the old container is still there"
wait_up
[[ $(session) == 200 ]] || fail "the session was lost"
echo "updated: new image, settings and session kept, old container and helper gone"

step "roll back a version that changes the database and exits"
build <<EOF2
FROM $ALPINE
RUN apk add -q --no-cache sqlite
ENTRYPOINT ["sh", "-c", "sqlite3 /data/dctri.db 'CREATE TABLE smoke_broken (x)'; echo smoke-boom; exit 3"]
EOF2
STATE=$(run_helper)
[[ $STATE == *'"status": "rolled_back"'* && $STATE == *smoke-boom* && $STATE == *'"restoringDatabase": true'* ]] || fail "state: $STATE"
[[ $(running_image) == "$GOOD" && $(field '{{.State.Status}}') == running ]] || fail "the previous version isn't running"
[[ $(image_id "$REF") == "$GOOD" ]] || fail "$REF still names the version that failed"
wait_up
[[ $(session) == 200 ]] || fail "the session was lost in the rollback"
[[ $(in_data sh -c "grep -c smoke_broken /data/dctri.db || true") == 0 ]] || fail "the failed version's table is still in the database"
LEFT=$(in_data find /data/self-update -type f ! -name state.json)
[[ -z $LEFT ]] || fail "left behind: $LEFT"
echo "rolled back: previous image, database and session are back"

echo
echo "PASS: $ENGINE self-update helper"
```

- [ ] **Step 2: Make the script executable**

Run: `chmod +x scripts/smoke-self-update.sh`

- [ ] **Step 3: Run the tests and linters**

Run: `make image VERSION=dev IMAGE=localhost/dctri:dev && DCTRI_IMAGE=localhost/dctri:dev scripts/smoke-self-update.sh podman`

Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add .env.example .github/workflows/ci.yml Makefile README.md compose.podman.yaml compose.yaml scripts/smoke-self-update.sh
git commit -m "Docs: Describe updating dctri"
```

---

### Task 11: Check everything together

No new code. Fix what turns up in the task it belongs to.

- [ ] **Step 1: Run all checks**

These don't depend on each other, so run them at the same time:

```bash
make lint
go test ./...
go test -race ./internal/selfupdate ./internal/upgrade ./cmd/dctri
(cd web && npx ng test --watch=false)
(cd web && npx ng build --configuration production)
```

Expected: all pass. The race run takes the longest, under a minute.

- [ ] **Step 2: Run the existing smoke tests**

Run: `DCTRI_IMAGE=localhost/dctri:dev scripts/smoke.sh podman` and, on another port, `DCTRI_IMAGE=localhost/dctri:dev SMOKE_PORT=18180 scripts/smoke.sh podman --no-socket`

Expected: both end with `PASS`.

- [ ] **Step 3: Set up a separate Podman store**

It has its own images, containers and socket, so the host's own dctri isn't touched.

```bash
export T=$(mktemp -d) R=$XDG_RUNTIME_DIR/dctri-e2e
mkdir -p "$R" "$T/net"
pod() { podman --root "$T/pod" --runroot "$R/run" --network-config-dir "$T/net" "$@"; }
make image VERSION=0.9.0 IMAGE=localhost/dctri:0.9.0 ENGINE=podman
podman save localhost/dctri:0.9.0 | pod load
pod tag localhost/dctri:0.9.0 ghcr.io/minhducnguyen189/dctri:latest
pod system service -t 0 "unix://$R/podman.sock" & SERVICE=$!
pod run -d --name e2e --restart unless-stopped -p 127.0.0.1:18091:8080 --security-opt label=disable \
  --health-interval 2s --health-cmd '["/usr/local/bin/dctri","healthcheck"]' \
  -v "$R/podman.sock:/var/run/docker.sock" -v e2e-data:/data ghcr.io/minhducnguyen189/dctri:latest
```

Podman's timers don't reach a separate store, so trigger the healthcheck in a second terminal (with the same `T`, `R` and `pod`):

```bash
while sleep 1; do pod healthcheck run e2e; done
```

- [ ] **Step 4: Update from the UI**

Open `http://127.0.0.1:18091`, create the admin account and look at light and dark themes and a 360 px wide window.

1. The sidebar shows **Update available: 1.0.0** (or newer), and the release notes link opens.
2. Create a second user. That user sees the entry but no **Update now**.
3. As the admin, select **Update now**. The dialog shows the download, then **Restarting dctri…**.
4. Check from a terminal: `curl -s http://127.0.0.1:18091/api/health` reports `"version":"1.0.0"`, and `pod ps -a` shows only `e2e`.

When the target is 1.0.0, the dialog stays on **Restarting dctri…**, because that version has no `/api/update`. Reload the page: you are still signed in. From the first release with this feature on, the page reloads by itself.

- [ ] **Step 5: See a failed update in the UI**

```bash
pod rm -f e2e
pod tag localhost/dctri:0.9.0 ghcr.io/minhducnguyen189/dctri:latest
```

Start `e2e` again with the `pod run` command of step 3, and stop the healthcheck loop. Select **Update now**. After 5 minutes the update is rolled back; start the loop again to let the old container report healthy.

Expected: **Update failed** in the sidebar. The dialog says the new container wasn't healthy within 5 minutes, shows its log lines, and offers **Try again**. `/api/health` reports 0.9.0.

- [ ] **Step 6: Remove the separate store**

```bash
pod rm -f -a
kill "$SERVICE"
podman unshare rm -rf "$T" "$R"
```

- [ ] **Step 7: Confirm Docker in CI**

Docker isn't installed on the development machine. After the branch is pushed and a pull request is open, check that the CI step **Smoke test (Docker, self-update)** passes before merging. Until then, treat Docker as untested.

## Releasing

One-click updates work from the first release that contains this. Installations of 1.0.0 are updated by hand once; say so in the release notes.
