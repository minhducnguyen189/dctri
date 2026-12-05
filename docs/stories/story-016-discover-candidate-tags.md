---
story: 016
epic: 005
status: todo
issue: 16
---

# Story: Discover newer tags from public registries

## Story
As an administrator, I want to see the newer tags available for an image, so that I know what versions I could upgrade to.

## Acceptance criteria
- [ ] Given an image from Docker Hub (including official images like `nginx`), when I open its Upgrade tab, then I see tags newer than the current one, fetched from the registry.
- [ ] Given an image from `ghcr.io` or `quay.io` (public), when I open the Upgrade tab, then newer tags are listed via the OCI distribution tags API with anonymous token auth.
- [ ] Given semver-like tags, when listed, then they are grouped as **same minor**, **same major**, **newer major**, and non-version tags (e.g. `latest`, `alpine`) are shown separately; tag suffix variants (e.g. `-alpine`) are matched to the current tag's suffix.
- [ ] Given a private registry or a registry error / rate limit, when I open the tab, then I see "Could not fetch tags: <reason>" and a field to type a tag manually.
- [ ] Given tags were fetched in the last hour, when I reopen the tab, then a cached list is shown with a Refresh button.

## Dependencies
**Depends on:** story-001
**Blocks:** story-017, story-018

## Notes
Public registries only in v1 (decided in interview). Docker Hub anonymous pull rate limits apply — cache aggressively.
