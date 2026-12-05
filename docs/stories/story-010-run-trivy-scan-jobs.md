---
story: 010
epic: 003
status: todo
issue: 10
---

# Story: Run Trivy scans as queued background jobs

## Story
As an administrator, I want scans to run in a background queue and their results saved, so that scans don't block the UI and results are kept for history.

## Acceptance criteria
- [ ] Given a scan is enqueued for an image, when the worker picks it up, then it runs Trivy against the local image (no registry pull) and stores every vulnerability (CVE ID, package, installed version, fixed version, severity, title, primary URL) linked to the image ID, repo:tag, and scan timestamp.
- [ ] Given several scans are enqueued, when the worker runs, then they execute one at a time in FIFO order, and each has status queued → running → succeeded/failed.
- [ ] Given the same image is already queued or running, when another scan is requested, then no duplicate job is created and the existing job is returned.
- [ ] Given Trivy fails (e.g. DB download fails, image removed), when the job ends, then status is `failed` with Trivy's error message stored.
- [ ] Given the app restarts while a job is `running`, when it starts again, then that job is marked `failed` ("interrupted by restart") and queued jobs continue.
- [ ] Given the Trivy vulnerability DB is older than 24 h, when a scan starts, then Trivy updates it first; the DB version/date is recorded on each scan.

## Dependencies
**Depends on:** story-007
**Blocks:** story-011, story-012, story-014, story-017, story-023

## Notes
- Invoke `trivy image --format json --image-src docker <ref>` with `DOCKER_HOST` pointing at the mounted socket — works for Podman's compat socket too. Verify Podman early; fallback is `--image-src podman`.
- Trivy cache dir on the persistent volume.
- Severities stored as Trivy reports them: CRITICAL, HIGH, MEDIUM, LOW, UNKNOWN.
