---
story: 001
epic: 001
status: todo
issue: 1
---

# Story: Scaffold the Go + Angular single-container app

## Story
As an administrator, I want to start the app with one `docker compose up -d` (or `podman compose up -d`), so that installing it takes no more than a minute.

## Acceptance criteria
- [ ] Given a host with Docker and the provided `compose.yaml`, when I run `docker compose up -d`, then the container becomes healthy and the UI loads at `http://<host>:8080`.
- [ ] Given a host with rootless or rootful Podman and the provided `compose.podman.yaml`, when I run `podman compose up -d`, then the container becomes healthy and the UI loads.
- [ ] Given the image is built, when I inspect it, then it contains the Go binary with the compiled Angular app embedded, and a pinned `trivy` binary.
- [ ] Given the container is recreated, when it starts again, then the SQLite database and Trivy cache persist via named volumes.
- [ ] Given the runtime socket is not mounted, when the app starts, then it still serves the UI and `/api/health` reports `runtime: unavailable`. It does not crash.

## Dependencies
**Depends on:** none
**Blocks:** every other story

## Notes
- Backend: Go, SQLite (pure-Go driver such as `modernc.org/sqlite` to keep the image CGO-free), DB migrations on startup.
- Frontend: Angular + Angular Material, built in a multi-stage Dockerfile and embedded via `embed.FS`.
- Docker socket: `/var/run/docker.sock`. Podman rootful: `/run/podman/podman.sock`. Podman rootless: `$XDG_RUNTIME_DIR/podman/podman.sock` (requires `systemctl --user enable --now podman.socket`). Document all three in the README.
