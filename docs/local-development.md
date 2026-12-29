# Run dctri locally, and build and use the image

Run every command from the repository root unless a step says otherwise.

- [Run from source](#run-from-source): for changing the code.
- [Build the image](#build-the-image) and [run it](#run-the-image): for running dctri the way users do.

Scans need [Trivy](https://trivy.dev). The image includes it; **from source you install it yourself** (step 1).

## Run from source

### 1. Install the tools

| Tool | Version | Notes |
| --- | --- | --- |
| Go | 1.27.5 | Pinned in `.tool-versions` and `go.mod`. With asdf: `asdf install golang 1.27.5`. |
| Node | 24 | Comes with npm. |
| Docker or Podman | any recent | The engine dctri reads images and containers from. |
| Trivy | 0.77.0 | Needed for scans. Without it everything else works, but every scan fails with `trivy not found on PATH`. |

Install the same Trivy version as the image (pinned in the `Dockerfile`) by copying it out of the official one. With Docker, replace `podman` with `docker`:

```bash
mkdir -p ~/.local/bin
podman create --name trivy-copy docker.io/aquasec/trivy:0.77.0
podman cp trivy-copy:/usr/local/bin/trivy ~/.local/bin/trivy
podman rm trivy-copy
trivy --version
```

If the last command says `command not found`, add `~/.local/bin` to your `PATH`. The first scan takes longer, because Trivy downloads its vulnerability database.

### 2. Build the web UI

The Go server embeds the UI, so build it once before the first start, and again whenever you want the server to serve your UI changes:

```bash
make web
```

### 3. Start the server

Docker, or rootful Podman with a socket you can read:

```bash
make run
```

Rootless Podman. Its socket isn't auto-detected, so name it:

```bash
systemctl --user enable --now podman.socket
DCTRI_RUNTIME_SOCKET=$XDG_RUNTIME_DIR/podman/podman.sock make run
```

Open <http://localhost:8080> and create the admin account (password at least 12 characters). Stop the server with Ctrl+C.

The server listens on every network interface. To keep it on your machine, put `DCTRI_ADDR=127.0.0.1:8080` in front of `make run`.

Check that it works:

```bash
curl http://localhost:8080/api/health
```

`"db":"ok"` and `"runtime":"docker"` or `"podman"` mean it is ready.

Data is kept in `.data/`. To start over, stop the server and delete `.data/data`.

### 4. Work on the UI with live reload

Keep the server from step 3 running on port 8080. In a second terminal:

```bash
cd web
npx ng serve
```

Open <http://localhost:4200>. UI changes reload on save, and `/api` calls go to the server on port 8080. For Go changes, restart `make run`.

### 5. Before you commit

```bash
make lint
make test
```

## Build the image

You need only Docker or Podman: Go, Node and Trivy come from the build stages. The finished image includes Trivy, so scans work without installing anything on the host.

```bash
make image IMAGE=localhost/dctri:dev
```

- `make` uses Docker if it is installed, otherwise Podman. Add `ENGINE=podman` to choose.
- Add `VERSION=0.1.0` to set the version the app reports (default `dev`).
- Without `IMAGE=…`, the image is named `ghcr.io/minhducnguyen189/dctri:<VERSION>`.
- Podman warns that `HEALTHCHECK is not supported for OCI image format`. You can ignore it: the compose file defines the healthcheck too.

To test the image end to end (needs port 18080; removes what it creates):

```bash
make smoke
```

## Run the image

### With compose

Create `.env` next to the compose files:

```bash
cp .env.example .env
```

Then set these in it:

```ini
DCTRI_IMAGE=localhost/dctri:dev
# Reachable from this machine only. Use 8080 to open it to the network.
DCTRI_PORT=127.0.0.1:8080
# Rootless Podman only. Replace 1000 with the output of `id -u`.
PODMAN_SOCKET=/run/user/1000/podman/podman.sock
```

| | Docker | Podman |
| --- | --- | --- |
| Start | `docker compose up -d` | `podman compose -f compose.podman.yaml up -d` |
| Logs | `docker compose logs -f` | `podman compose -f compose.podman.yaml logs -f` |
| Stop, keep data | `docker compose down` | `podman compose -f compose.podman.yaml down` |
| Stop, **delete all data** | `docker compose down -v` | `podman compose -f compose.podman.yaml down -v` |

Open <http://localhost:8080>. After rebuilding the image, run `down` and then the start command to use the new build. Your data stays in the volumes.

### Without compose

Rootless Podman:

```bash
podman run -d --name dctri \
  -p 127.0.0.1:8080:8080 \
  -v dctri-data:/data \
  -v dctri-trivy-cache:/cache/trivy \
  -v "$XDG_RUNTIME_DIR/podman/podman.sock:/var/run/docker.sock" \
  --security-opt label=disable \
  localhost/dctri:dev
```

Docker:

```bash
docker run -d --name dctri \
  -p 127.0.0.1:8080:8080 \
  -v dctri-data:/data \
  -v dctri-trivy-cache:/cache/trivy \
  -v /var/run/docker.sock:/var/run/docker.sock \
  localhost/dctri:dev
```

### Use a published image instead

Skip the build and leave `DCTRI_IMAGE` out of `.env` to run `ghcr.io/minhducnguyen189/dctri:latest`, the newest release. CI publishes it, along with version tags such as `:1.0.0`, when a `v*` tag is pushed. For the latest build from `main`, set `DCTRI_IMAGE=ghcr.io/minhducnguyen189/dctri:edge`.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `No version is set for command go` | Go 1.27.5 isn't installed: `asdf install golang 1.27.5`. |
| "Container runtime not reachable" in the UI | Check the socket: `systemctl --user status podman.socket` or `systemctl status docker`. From source with rootless Podman, set `DCTRI_RUNTIME_SOCKET`. |
| A scan fails with `trivy not found on PATH` | Only happens from source. [Install Trivy](#1-install-the-tools), then select **Retry** on the image. No restart is needed if the folder was already on the server's `PATH`. |
| Port 8080 is in use | Compose: change `DCTRI_PORT`. From source: `DCTRI_ADDR=127.0.0.1:8090 make run`, and change the port in `web/proxy.conf.json` if you use `ng serve`. |
| The page is missing or outdated from source | Run `make web`, then restart `make run`. |

Every setting is listed under [Configuration](../README.md#configuration).
