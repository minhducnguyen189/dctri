---
story: 007
epic: 002
status: todo
issue: 7
---

# Story: Connect to the Docker or Podman runtime

## Story
As an administrator, I want the app to detect and connect to whichever runtime socket I mounted, so that the same image works on Docker and Podman hosts.

## Acceptance criteria
- [ ] Given the Docker socket is mounted, when the app starts, then `/api/health` reports `runtime: docker` and its version.
- [ ] Given a Podman socket is mounted, when the app starts, then `/api/health` reports `runtime: podman` and its version.
- [ ] Given `RUNTIME_SOCKET` env var is set, when the app starts, then that path is used instead of auto-detection.
- [ ] Given no socket is reachable, when I open any runtime page, then I see a banner "Container runtime not reachable" with a link to setup docs, instead of an error page.
- [ ] Given the socket becomes unreachable at runtime, when the next API call fails, then the banner appears without restarting the app, and disappears once it is reachable again.

## Dependencies
**Depends on:** story-001
**Blocks:** story-008, story-009, story-010, story-019, story-020

## Notes
Use the Docker Engine Go SDK against both — Podman's Docker-compatible API covers list/inspect/pull/create/start/stop/remove. Wrap behind a `Runtime` interface so Podman-specific quirks can be handled in one place.
