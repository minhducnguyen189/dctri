---
story: 021
epic: 006
status: todo
issue: 21
---

# Story: Upgrade a container by recreating it on a new image

## Story
As an administrator, I want to upgrade a running container to a newer image tag with the same configuration, so that I can fix CVEs without rebuilding the container by hand (upgrade mode b).

## Acceptance criteria
- [ ] Given a container and a locally available newer tag, when I click Upgrade and confirm, then the app stops the old container, renames it to `<name>-dctri-old`, creates a new container with the same name, env, ports, volumes/mounts, networks, labels, restart policy, and command, on the new image, and starts it.
- [ ] Given the new container is running (and healthy, if it has a healthcheck) within 60 s, then the old container is removed and the upgrade is recorded as succeeded.
- [ ] Given the new container fails to start or becomes unhealthy within 60 s, then the app removes the new container, renames and restarts the old one, and records "Upgrade failed — rolled back" with the new container's last 50 log lines.
- [ ] Given the container belongs to a compose project, when I click Upgrade, then the confirm dialog warns "Your compose file still references <old tag>; `compose up` will revert this upgrade."
- [ ] Given the upgrade succeeds, then a scan of the new image is enqueued (trigger = `upgrade`) so before/after appears in History.
- [ ] Given the target container is the dctri container itself, then Upgrade is disabled.

## Dependencies
**Depends on:** story-019, story-020, story-009
**Blocks:** none

## Notes
Default chosen by Claude (not confirmed in interview): **auto-rollback** on failure. Anonymous volumes must be re-attached to the new container (copy `Mounts` by volume name), not recreated empty — test this explicitly.
