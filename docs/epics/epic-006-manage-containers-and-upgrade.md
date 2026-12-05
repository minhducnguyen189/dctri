---
epic: 006
status: draft
issue: 31
---

# Epic: Container lifecycle and upgrade

## Goal
The administrator can start, stop, restart and remove containers, pull a newer image tag, and upgrade a container to that tag with the same configuration. A failed upgrade is rolled back automatically.

## Success criteria
- Upgrading a running container keeps its name, ports, env, volumes and networks; the new image is scanned automatically.
- A deliberately broken upgrade (e.g. a tag that exits immediately) leaves the original container running again.

## Out of scope
- Editing or writing compose files (*decided: upgrade modes (a) pull and (b) recreate only*).
- Upgrading the dctri container itself from its own UI.
- Creating new containers from scratch, exec or shell, log streaming.
- Bulk upgrade of many containers at once.

## Stories
| Story doc | Depends on | Issue | Status |
|---|---|---|---|
| [story-019-control-container-lifecycle](../stories/story-019-control-container-lifecycle.md) | story-007, story-009 | #19 | todo |
| [story-020-pull-image-tag](../stories/story-020-pull-image-tag.md) | story-007 | #20 | todo |
| [story-021-recreate-container-on-new-image](../stories/story-021-recreate-container-on-new-image.md) | story-009, story-019, story-020 | #21 | todo |
