# dctri

dctri scans the container images on a Docker or Podman host for CVEs with [Trivy](https://trivy.dev), shows what changed between scans, and helps you upgrade. It ships as a single container: a Go server with the web UI embedded, a pinned Trivy binary, and SQLite for storage.

## Quick start

### Docker

```bash
curl -fsSLO https://raw.githubusercontent.com/minhducnguyen189/dctri/main/compose.yaml
docker compose up -d
```

Open `http://<host>:8080`. On first launch you land on **Create the admin account** (see [First-run setup](#first-run-setup)); after that you sign in (see [Signing in](#signing-in)). The status page at `http://<host>:8080/status` should show **dctri is running** with all three checks green.

### Podman

Use `compose.podman.yaml` and point it at your Podman socket (see [Container runtime socket](#container-runtime-socket)):

```bash
curl -fsSLO https://raw.githubusercontent.com/minhducnguyen189/dctri/main/compose.podman.yaml
podman compose -f compose.podman.yaml up -d
```

> Both compose files run `:latest`, the newest release. To pin a version, set `DCTRI_IMAGE=ghcr.io/minhducnguyen189/dctri:1.0.0` in `.env`. Use the `:edge` tag instead to run the latest build from `main`.

## First-run setup

A fresh install has no users, so every page redirects to `/setup`, where you create the admin account (password at least 12 characters). You are signed in straight away. The admin is the only account that can manage other users.

Until that account exists, **whoever opens the page first becomes admin**. The same goes for [restoring a backup](#restore) there. Create the account right after `compose up`. On a host reachable from an untrusted network, bind the port to localhost until then (`DCTRI_PORT=127.0.0.1:8080` in `.env`, then reach it with an SSH tunnel), and switch back afterwards.

Moving from another host? Choose **Restore from backup** under the form instead of creating an account, and sign in with an account from the backup. See [Restore](#restore).

Once the admin exists, `/setup` redirects to the sign-in page and `POST /api/setup` answers `409`.

## Signing in

Every page except sign-in and the status page (`/status`) needs an account, and so does every API endpoint except `/api/health`, `/api/setup`, `/api/login` and, until the first account exists, `/api/setup/restore`. A session lasts 7 days from your last visit and survives container restarts. **Log out** in the top bar ends it on the server.

After 10 failed sign-ins for one username within 15 minutes, that username is locked for 15 minutes, even with the right password. Other usernames are unaffected.

Behind a reverse proxy, keep the original `Host` header (the default for nginx `proxy_pass` with `proxy_set_header Host $host`, Caddy and Traefik): write requests from browsers that don't send `Sec-Fetch-Site` are checked by comparing `Origin` with `Host`, and are refused with `403` if they differ.

The sun, moon and monitor buttons in the top bar switch between the **Light**, **Dark** and **Auto** themes. Auto, the default, follows your system. The choice is saved in the browser, not in the account.

## Container runtime socket

dctri talks to the Docker-compatible API through a unix socket. Both compose files mount it at `/var/run/docker.sock` inside the container. dctri finds the socket by trying `/var/run/docker.sock`, `/run/podman/podman.sock` and `/run/docker.sock` in that order, and tells Docker from Podman on its own. To use another path, set `DCTRI_RUNTIME_SOCKET` and dctri tries only that one. Pick the setup that matches your host:

| Host | Socket on the host | What to do |
| --- | --- | --- |
| Docker | `/var/run/docker.sock` | Nothing: `compose.yaml` mounts it. |
| Podman, rootful | `/run/podman/podman.sock` | `sudo systemctl enable --now podman.socket`, then run `sudo podman compose -f compose.podman.yaml up -d`. |
| Podman, rootless | `$XDG_RUNTIME_DIR/podman/podman.sock` | `systemctl --user enable --now podman.socket`, then put `PODMAN_SOCKET=/run/user/<uid>/podman/podman.sock` in `.env` next to the compose file (see `.env.example`). |

The container runs as root so it can read the socket. With rootless Podman, container root is your own user, so it gets no more access than you have.

Without a socket the app still starts: the UI loads, `/api/health` reports `"runtime":"unavailable"`, and the Images page shows a "Container runtime not reachable" banner with a link to this section. If the runtime stops while dctri is running (for example `systemctl restart docker`), the banner appears on the next request and goes away within 10 seconds of the runtime coming back. No restart is needed.

## Configuration

| Variable | Default | Purpose |
| --- | --- | --- |
| `DCTRI_ADDR` | `:8080` | Listen address inside the container. |
| `DCTRI_DATA_DIR` | `/data` | SQLite database directory (`dctri.db`). Volume `dctri-data`. |
| `TRIVY_CACHE_DIR` | `/cache/trivy` | Trivy vulnerability DB and cache. Volume `dctri-trivy-cache`. The first scan downloads the DB (about 80 MB). After that, a scan refreshes it first only when it is more than 24 hours old. |
| `DCTRI_RUNTIME_SOCKET` | auto-detect | Runtime API socket path inside the container. Unset: the first of `/var/run/docker.sock`, `/run/podman/podman.sock`, `/run/docker.sock` that answers. |
| `DCTRI_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. Logs are JSON on stdout. |
| `DCTRI_COOKIE_SECURE` | `auto` | Secure flag on the session cookie. `auto` sets it when the request came over HTTPS, directly or via a reverse proxy sending `X-Forwarded-Proto: https`. `true` always sets it (sign-in then works only over HTTPS), `false` never does. |
| `DCTRI_SCAN_TIMEOUT` | `15m` | Time limit for one scan, DB download included (a Go duration: `30m`, `1h`). A scan that runs over is stopped and marked failed. |
| `DCTRI_CONTAINER_ID` | auto-detect | dctri's own container ID (12 to 64 hex characters), protected from Stop, Restart, Upgrade and Remove. Set it only if the log says `dctri container not detected` while dctri runs in a container. |
| `DCTRI_UPDATE_CHECK` | `true` | Look for a new dctri release at startup and once a day (see [Updating dctri](#updating-dctri)). `false` turns these automatic checks off. |
| `TZ` | `UTC` | Timezone scan schedules run in and are shown in, an IANA name such as `Europe/Berlin`. dctri does not start with a name it doesn't know. |

Compose files also read `DCTRI_IMAGE` (image to run), `DCTRI_PORT` (host port, default 8080) and, for Podman, `PODMAN_SOCKET`.

Data lives in the named volumes `dctri-data` and `dctri-trivy-cache`, so `docker compose up -d --force-recreate` or pulling a new image keeps it. `docker compose down -v` deletes it.

## Health

`GET /api/health` is public and returns:

```json
{"status":"ok","version":"0.1.0","db":"ok","runtime":"docker","runtimeVersion":"27.3.1"}
```

`runtime` is `docker`, `podman` or `unavailable`. `runtimeVersion` is the engine version (the Podman release on Podman), or empty when unavailable. It answers 200 while the database works (even if the runtime is unavailable) and 503 with `"db":"error"` otherwise. The container healthcheck runs `dctri healthcheck`, which calls this endpoint.

## Images

**Images** (the landing page) lists every image on the host, read live from the runtime each time you open the page or select **Refresh**. Nothing is stored. Each `repository:tag` is its own row, so an image with two tags shows up twice with the same image ID. Columns: repository, tag, short image ID (hover for the full digest), size (decimal units, like `docker images`), created date and the number of containers (running or stopped) using that image.

- **Untagged** images (`<none>:<none>`, for example left behind by rebuilding a tag) are hidden until you turn on **Show untagged**.
- The **search** box filters as you type, matching any part of `repository:tag`, case-insensitively (`nginx`, `latest` and `nginx:1.25` all work).
- Names are shown exactly as the runtime reports them. On Podman that's usually the full name, like `docker.io/library/nginx`.

The page calls `GET /api/images` (signed in). It returns one entry per image with all its tags:

```json
{"images":[{"id":"sha256:a8758716bb6a…","tags":[{"repository":"nginx","tag":"1.25.3"},{"repository":"nginx","tag":"latest"}],"size":187000000,"created":"2024-02-14T10:21:07Z","containers":2}]}
```

`tags` is `[]` for an untagged image, and `created` is `null` when the runtime doesn't know it. When the runtime can't be reached it answers `503 {"error":"runtime_unavailable"}`, and the page shows the runtime banner, then reloads on its own once the runtime is back.

## Scanning

Any signed-in user can scan images for CVEs with Trivy, from **Images**:

- **Scan** on a row queues that image. Tick images and select **Scan** in the bar above the table to queue them all, and **Scan all** (after a confirmation) queues every tagged image. Ticking one tag of an image ticks its other tags too, because a scan is per image, not per tag.
- The **Latest scan** column follows each job without a reload: *Queued*, *Scanning…*, then either the severity counts (**C**ritical, **H**igh, **M**edium, **L**ow, **U**nknown) or *Scan failed*. Click *Scan failed* to read the error, and **Retry** to queue it again.
- **Delete…** in the same bar deletes the ticked images with all their tags, after a confirmation that lists them. Images a container uses, running or stopped, are kept, and so are past scan results.
- Scans run one at a time, oldest first. Asking again for an image that is already queued or running keeps the existing job.

**Scans** in the sidebar is the scan queue: every queued and running scan, then the last 50 finished, with who triggered each one. A scan by a user who was later deleted shows "(deleted user)", and a scheduled scan shows `schedule: <name>`. Click a running scan to follow its log. Every scan's log is kept: open it with **Log** in Scan history, or **Show log** on the scan's page. **Delete** takes a queued scan out of the queue, or deletes a finished scan and its results for good, also from Scan history; a running scan can be deleted once it finishes. To delete several, tick them in the queue and select **Delete…** above the table. Both pages check every 2 seconds while a scan is queued or running.

The API (signed in):

- `POST /api/scans` with `{"imageIds":["sha256:…"]}` (1–500 ids) answers `202 {"jobs":[…],"missing":[…]}`. Each job has `"created":false` when the image already had a queued or running scan, and `missing` lists ids that are no longer on the host. It answers `400 {"error":"invalid_image_ids"}` for a bad list, and `503 {"error":"runtime_unavailable"}` when the runtime can't be reached.
- `GET /api/scans` answers `{"active":[…],"recent":[…]}`.
- `GET /api/scans/latest` answers `{"scans":[…]}`, the newest job for each image.
- `DELETE /api/scans/{id}` deletes a queued or finished scan and its results, and answers `204`. It answers `404 {"error":"not_found"}` when there is no such scan, and `409 {"error":"scan_running"}` while the scan is running.
- `GET /api/scans/{id}/log` answers `{"log":"…"}`: dctri's steps and Trivy's output, live while the scan runs and stored with it afterwards (the last 64 KB). It is empty for queued scans and for scans made before logs were kept.

A job looks like this:

```json
{"id":"0193b…","imageId":"sha256:a8758716bb6a…","imageRef":"nginx:1.25.3","status":"succeeded","trigger":"user","triggeredBy":"alice","scheduleName":null,"queuedAt":"2026-12-12T10:14:00Z","startedAt":"2026-12-12T10:14:02Z","finishedAt":"2026-12-12T10:14:44Z","error":"","counts":{"critical":0,"high":2,"medium":5,"low":1,"unknown":0}}
```

`triggeredBy` is `null` for a scheduled scan, or once the user who triggered it has been deleted. `counts` is set only for a succeeded scan, and the same vulnerability in the same package and version counts once.

## Schedules

The admin manages scan schedules under **Schedules**: daily, weekly, or a 5-field cron expression, for all tagged images or for selected repositories. Times are in the server's timezone (`TZ`), which the page names.

- In a cron expression, weekdays are `0`–`6` (0 is Sunday) or names such as `MON-FRI`. When both the day and the weekday are set, it runs when either matches.
- When the clocks go forward, a time inside the skipped hour doesn't run that day. When they go back, daily and weekly schedules run once; a cron expression can run twice.
- Deleting a schedule keeps the scans it triggered, with its name.

When a schedule is due, dctri lists the host's images and queues one scan for each image in scope:

- An image that is already queued or being scanned isn't queued again; the run counts that scan.
- **Last run** shows the progress, then how many scans succeeded and failed. If the container runtime can't be reached, the run fails with that reason and isn't retried.
- Runs missed while dctri was down, or more than 5 minutes late, are skipped. The schedule continues with its next run.
- Deleting, disabling or editing a schedule doesn't cancel scans it already queued.

## Upgrade tags

Open an image and choose the **Upgrade** tab to see which newer tags its registry has. dctri reads public repositories on **Docker Hub**, **ghcr.io** and **quay.io** anonymously, so it needs outbound HTTPS to `registry-1.docker.io`, `auth.docker.io`, `ghcr.io` and `quay.io`. Private repositories and other registries aren't supported yet.

- Tags are grouped against the tag you're on: **Same minor** (`1.25.x`), **Same major** (`1.x`) and **Newer major**. Only tags with the same shape are compared, so `1.25.3-alpine` is compared with other `-alpine` three-part versions. Tags that aren't version numbers (`latest`, `mainline`, `alpine`) are listed under **Other tags**.
- A list is kept in memory for an hour. **Refresh** reads it again. Docker Hub's anonymous rate limit is honoured: after a `429`, dctri waits for its `Retry-After` (at least a minute) before asking again.
- When the registry can't be read, the tab says why and lets you type a tag instead.

The API (signed in) is `GET /api/registry/tags?ref=nginx:1.25.3` (add `&refresh=1` to skip the cache):

```json
{"ref":"nginx:1.25.3","repository":"docker.io/library/nginx","registry":"Docker Hub","current":"1.25.3","versioned":true,"fetchedAt":"2026-12-19T10:03:12Z","cached":true,"truncated":false,"sameMinor":["1.25.5","1.25.4"],"sameMajor":["1.27.3","1.26.3"],"newerMajor":[],"versions":[],"other":["latest","mainline"]}
```

It answers `400 {"error":"invalid_ref"}` for a reference without a tag, `422` for a registry other than the three above, and `502` when the registry fails, with `{"error":"registry","code":"rate_limited|not_found|unauthorized|unreachable|bad_response","registry":"Docker Hub","repository":"nginx","retryAfter":240}`.

### Evaluate a tag

**Evaluate** shows which CVEs a candidate tag would fix before you upgrade. dctri scans the current image (reusing its latest scan when it finished within 24 hours), pulls the candidate through the container engine, scans it, and shows the CVE counts per severity before and after, with the CVEs **fixed**, **added** and **in both**. The engine pulls with the host's own registry access, and **pulled candidates stay on the host**: remove them with `docker image rm` (or `podman image rm`) when you're done. Evaluations run one at a time per registry host; a dctri restart marks a running one as interrupted. **Evaluated tags** keeps the newest result per tag, so reopening the tab shows the counts without rescanning.

The API (signed in) is `POST /api/evaluations` with `{"imageId":"sha256:…","ref":"nginx:1.25.3","tag":"1.27.3"}` (`202`, or `200` with `"created":false` when that tag is already being evaluated), `GET /api/evaluations/{id}` to follow one (add `?rows=all` for every CVE instead of the first five per group), and `GET /api/evaluations?imageId=sha256:…` for an image's evaluated tags.

## Export results

**Export**, on a finished scan and on an open evaluation, copies the result as Markdown or downloads it as a Markdown (`.md`) or HTML (`.html`) file. Every export starts with the steps to fix or upgrade, so you can paste it into a coding agent or send it to a colleague.

- A scan's export contains the CVEs that match the page's filters. For a coding agent, choose a severity and turn on **Has fix** first: large images can have hundreds of CVEs.
- An evaluation's export contains every CVE that was fixed, added or is in both tags.
- Fixed versions are listed as Trivy reports them. Versions separated by commas belong to different release lines.
- Exports contain image names and file paths inside the image, but no usernames or logs.
- CVE titles come from public databases. Review what a coding agent changes, as with any text you didn't write.

## Containers

**Containers** lists every container on the host, running or stopped, read live from the runtime each time you open the page. Columns: name, image, state, status text (as `docker ps` shows it), published ports, compose project (from the `com.docker.compose.project` label) and created date. Running, paused and restarting containers come first.

- **Show stopped** is on by default. Turning it off keeps what `docker ps` (without `-a`) lists: running, paused and restarting. The setting is kept in the URL (`/containers?stopped=0`).
- The image is shown as `repository:tag`, with `docker.io/library/` left out. A container created from a digest shows its image's tag, or a shortened digest when the image has none.
- Click an image that's still on the host to open its page (`/images/<id>`): its tags, ID, size, created date and the containers using it.
- **Start**, **Stop**, **Restart** and **Remove** act on a container, for any signed-in user. Stop and Restart use the container's own stop timeout, or the engine's default. Remove asks you to type the container's name, keeps its named volumes, and is only offered once the container is stopped. If the engine refuses, its message is shown as-is and the list is read again.
- dctri's own container shows **This is the dctri container** instead of buttons, and the API refuses to act on it. dctri finds itself from `/proc/self/mountinfo` or its hostname; if that fails (custom setups), set `DCTRI_CONTAINER_ID`.
- Every action is recorded in the activity log (who, what, which container, result, time) in the database. There is no page to read it yet.

The actions are `POST /api/containers/{id}/start`, `…/stop`, `…/restart` and `DELETE /api/containers/{id}` (`{id}` = the 64-character container ID). They answer `204` when done, `404 container_not_found`, `409 self_container` or `container_running`, `422 {"error":"runtime_error","message":"…"}` with the engine's message, and `503 runtime_unavailable`.

The pages call `GET /api/containers` and `GET /api/images/{id}` (signed in, `{id}` = the 64 hex characters of the image ID). Both answer `503 {"error":"runtime_unavailable"}` when the runtime can't be reached, and `GET /api/images/{id}` answers `404 {"error":"not_found"}` for an unknown image:

```json
{"containers":[{"id":"3f1c…","name":"web","image":"nginx:1.25.3","imageId":"sha256:a8758716bb6a…","imageExists":true,"state":"running","status":"Up 3 days","ports":["0.0.0.0:80→80"],"composeProject":"blog","created":"2026-12-03T09:00:00Z","self":false}]}
```

### Upgrade a container

**Upgrade** on a running container recreates it on another build of the same repository that is already on the host (pull one on the image's Upgrade tab first). Any signed-in user can do it. The container is offline while it runs, and you can leave the page.

1. The old container is stopped and renamed to `<name>-dctri-old`.
2. A new one is created with the same name, ports, env, volumes, networks, labels, restart policy and command. Settings you never changed take the new image's defaults.
3. It must become healthy or, without a healthcheck, stay up for 10 seconds. The limit is 60 seconds, or longer (up to 5 minutes) when the healthcheck can't answer sooner.
4. Then the old container is removed and the new image is scanned. If anything fails, the new container is removed and the original is started again; **Recent upgrades** shows why, with the new container's last 50 log lines.

If dctri stops during an upgrade, it restores the original container when it starts again. Volumes are never removed.

Limits:

- **Compose**: your compose file isn't changed, so `compose up` goes back to the tag it names.
- **Podman pods**: the new container runs outside the pod. A container that uses its pod's network can't be upgraded.
- Containers started with `--rm`, managed by Swarm, systemd or Quadlet, or whose network another container uses can't be upgraded. dctri itself is updated [another way](#updating-dctri).
- A custom MAC address isn't carried over. Podman's API doesn't report static IPs, so on Podman the new container gets a new address.
- If the old container can't be removed, it stays as `<name>-dctri-old`. Remove it before the next upgrade.
- Podman without systemd doesn't run healthchecks on a schedule, so containers with one are rolled back.

The page uses `GET /api/containers/{id}/upgrade-options`, `POST /api/containers/{id}/upgrade` `{"ref":"…","imageId":"sha256:…"}` (`202` with the upgrade), `GET /api/upgrades` (the 10 newest) and `GET /api/upgrades/{id}` (adds `logTail`). While an upgrade runs, the other container actions answer `409 upgrade_in_progress`.

## Updating dctri

dctri reads its own tags on `ghcr.io/minhducnguyen189/dctri` at startup and once a day. That tells ghcr.io the host's IP address and, in the user agent, the dctri version. Set `DCTRI_UPDATE_CHECK=false` to turn these automatic checks off. When there is a newer release, **Update available** appears in the sidebar with a link to the release notes. Builds from `main` (`:edge`) aren't checked.

The running version is at the bottom of the sidebar and in **Settings → About**. There the admin can select **Check for updates** to look right away. This also works with `DCTRI_UPDATE_CHECK=false`, and then it is the only time dctri asks ghcr.io about its own releases.

### In one click

The admin selects **Update available**, then **Update now**. It is refused while a scan, evaluation, pull or container upgrade is running.

1. dctri pulls the new image. It keeps running, and if the pull fails nothing has changed.
2. It starts a helper container, `<name>-dctri-update`, from the image it runs now, and refuses other requests.
3. The helper stops dctri, copies the database to `/data/self-update/dctri.db`, renames the container to `<name>-dctri-old`, and starts the new version with the same name, ports, volumes and settings.
4. Once the new version is healthy (within 5 minutes), the helper removes the old container, the copy and itself. If not, it removes the new container and brings back the old one, the database copy and the old `:latest` image. **Update failed** in the sidebar shows why. Changes made in the new version until then are lost.

After a reboot in between, the helper continues. On Podman that needs `podman-restart.service`, as for dctri itself.

**Update now** needs a container created from `ghcr.io/minhducnguyen189/dctri:latest`. It isn't offered for a fixed version, an image from elsewhere, a container run with `--rm` or managed by Swarm, systemd or Quadlet, or when `DCTRI_CONTAINER_ID` is set.

### By hand

With a fixed version, first change it in `DCTRI_IMAGE` or your compose file. Download a [backup](#backup), then run:

```bash
docker compose pull
docker compose up -d
```

dctri 1.0.0 can't update itself, so update from it this way once.

### When dctri doesn't come back

```bash
docker ps -a
docker logs <name>-dctri-update
```

If the helper is still running, it is still working or waiting for the runtime. If it is gone and the old container is still called `<name>-dctri-old`:

1. Remove the new container if there is one: `docker rm -f <name>`.
2. If `/data/self-update/dctri.db` exists, put it back: `docker run --rm -v <data volume>:/data alpine sh -c 'cd /data && rm -f dctri.db-wal dctri.db-shm && mv self-update/dctri.db dctri.db'`.
3. `docker rename <name>-dctri-old <name>`, then `docker start <name>`.

The page uses `GET /api/update` (signed in), `POST /api/update` (admin, `202`) and `POST /api/update/check` (admin; `200` with the same body as `GET`, `409 not_a_release`, or `502 check_failed`). While dctri is being replaced, the API answers `503 {"error":"updating"}`.

## Users

The admin manages accounts under **Users** in the sidebar (other users don't see it). **Create user** takes a username (3–32 letters, numbers, dots, dashes or underscores, unique ignoring case) and an initial password of at least 12 characters. Share that password with the person: the first time they sign in, they have to choose their own before they can use anything else. Until then their row shows **Must change password**.

**Delete** on a user's row removes the account after a confirmation. They are signed out everywhere at once: their next request is refused and the app sends them to the sign-in page. Scans and other actions they triggered stay in history, shown as "(deleted user)". The admin can't delete their own account, so the Delete button on that row is disabled (the API answers `409`). The username becomes free again and can be used for a new account, which starts with no history.

Every account except the admin has full access to the rest of the app. Only user management, [schedules](#schedules) and [backups](#backup) are admin-only; the API answers `403` to anyone else.

## Backup

The admin downloads a backup under **Settings → Backup** (other users don't see the tab). The file, `dctri-backup-<YYYYMMDD-HHMMSS>.tar.gz` (time in `TZ`), holds:

- `dctri.db`: a snapshot of the database with users, scan history, schedules, settings and the activity log. Sign-in sessions and failed sign-in attempts are left out.
- `manifest.json`: app version, schema version and creation time (UTC).

Container images, volumes and the Trivy cache are not included. **The file contains password hashes and is not encrypted, so store it somewhere safe.**

Backups work while scans are running. While one downloads, the `dctri-data` volume needs free space of about the size of the database. Every backup is noted in the container log.

From a script, sign in for a session cookie and send `POST /api/backup`.

### Restore

The admin restores a backup under **Settings → Backup → Restore from backup…**. On a fresh install, use **Restore from backup** on the first-run page. dctri checks the uploaded file first and changes nothing until you type `RESTORE`.

- **Everything is replaced**: users, scan history, schedules, settings and the activity log. Everyone is signed out, and sign-in uses the accounts and passwords from the backup. Download a backup first if you want to keep the current data. Containers and images are not touched.
- dctri restarts on the restored data by itself, without restarting the container. Running scans are cancelled. Scans, evaluations and upgrades that were unfinished when the backup was made are marked failed. While a container upgrade runs, the restore is refused.
- If anything goes wrong, dctri goes back to the data it had.
- Backups from older versions are upgraded. A backup from a newer version with a newer database is refused: upgrade dctri first.
- The `dctri-data` volume needs free space of about twice the size of the backup's database.
- Behind a reverse proxy, allow uploads of the backup's size (nginx: `client_max_body_size`) and a response time of a few minutes.

From a script, upload the file, then confirm with the `id` in the answer. An upload is kept for 30 minutes. On a fresh install, use `/api/setup/restore` and no cookie.

```bash
curl -b cookies.txt -H 'Content-Type: application/gzip' --data-binary @dctri-backup-….tar.gz http://localhost:8080/api/restore
curl -b cookies.txt -X POST http://localhost:8080/api/restore/<id>
```

## Troubleshooting

- **"Container runtime not reachable" (Images page or status page)**: the socket is not mounted, or the path is wrong. The container log says which paths were tried and why each failed. Check the table above. On SELinux hosts (Fedora, RHEL) keep `security_opt: [label=disable]` from `compose.podman.yaml`; without it access is denied.
- **"Database problem" or the container keeps restarting**: check `docker compose logs dctri` (or `podman compose -f compose.podman.yaml logs dctri`). The `dctri-data` volume must be writable and the disk not full.
- **Signed out right after setup or sign-in, behind a reverse proxy**: with `DCTRI_COOKIE_SECURE=true` over plain HTTP the browser drops the cookie. Use `auto` (the default) and have the proxy send `X-Forwarded-Proto: https`.
- **"Too many failed attempts"**: wait the minutes shown; the lock is per username and lifts by itself. Restarting the container does not lift it. Wrong current passwords on **Choose a new password** count towards the same lock.
- **`403 {"error":"cross_origin"}` behind a reverse proxy**: the proxy rewrites `Host`. Pass the original `Host` through (see [Signing in](#signing-in)).
- **Port 8080 already in use**: set `DCTRI_PORT=8081` in `.env`.
- **Page does not load at all**: `docker compose ps` should show the container as `healthy`.

## Development

Step-by-step guide: [Run dctri locally, and build and use the image](docs/local-development.md).

Requirements: Go 1.27 (see `.tool-versions`), Node 24, and Docker or Podman for image work. To run scans from source, install Trivy too; the image already includes it.

```bash
make test          # Go and Angular unit tests
make lint          # gofmt, go vet, staticcheck (go tool)
make build         # Angular build embedded into bin/dctri
make run           # run the server locally with data under ./.data
make image         # build the container image (VERSION=… to tag)
make smoke         # compose end-to-end test against localhost/dctri:dev
```

For UI work, run `make run` and, in another shell, `cd web && npx ng serve`. The dev server proxies `/api` to `localhost:8080`.

`scripts/smoke.sh <docker|podman> [--no-socket]` runs the end-to-end checks: healthy container, UI served, runtime detected, pinned Trivy present, a backup downloaded and restored on a fresh install, and data kept across a recreate.

### Layout

```text
cmd/dctri/            entrypoint: serve, healthcheck, version; the swap during a restore
internal/backup/      the downloadable backup: snapshot, manifest, archive; checking an uploaded one
internal/config/      environment configuration
internal/db/          SQLite open + migrations (internal/db/migrations/NNNN_*.sql)
internal/engine/      container engine (Docker/Podman socket) probe
internal/httpapi/     JSON API routes
internal/registry/    public registry tag lists (Docker Hub, ghcr.io, quay.io)
internal/schedule/    scan schedules: validation, storage, next run, running them
internal/web/         embedded Angular build + SPA handler
web/                  Angular app (Angular Material, fabric theme in src/styles/)
docs/                 epics, stories and designs
```
