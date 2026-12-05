---
epic: 002
status: draft
issue: 27
---

# Epic: Container runtime inventory

## Goal
The administrator sees every image and container on the host, whether it runs Docker or Podman, so they know what they have before they scan it.

## Success criteria
- The same dctri image lists images and containers correctly on Docker, rootful Podman, and rootless Podman.
- A missing or broken socket shows a clear banner instead of an error page.

## Out of scope
- Multiple or remote hosts.
- Kubernetes, containerd/CRI-O directly.
- Deleting images (only containers are removed, in epic 006).

## Stories
| Story doc | Depends on | Issue | Status |
|---|---|---|---|
| [story-007-connect-to-container-runtime](../stories/story-007-connect-to-container-runtime.md) | story-001 | #7 | todo |
| [story-008-list-local-images](../stories/story-008-list-local-images.md) | story-007, story-003 | #8 | todo |
| [story-009-list-containers](../stories/story-009-list-containers.md) | story-007, story-003 | #9 | todo |
