---
epic: 005
status: draft
issue: 30
---

# Epic: Upgrade advisor

## Goal
For a vulnerable image, the administrator sees which newer tags exist on its public registry, what CVEs each would fix, and which one is recommended, before changing anything.

## Success criteria
- For a Docker Hub image with known fixed CVEs, "Suggest" names a recommended tag and lists the CVEs it fixes.
- Works for Docker Hub, ghcr.io and quay.io public images.

## Out of scope
- Private registries and registry credentials (*decided: public first*).
- Auto-recommending a new major version (listed only, for manual evaluation).
- Fixing CVEs by rebuilding images or patching packages.

## Stories
| Story doc | Depends on | Issue | Status |
|---|---|---|---|
| [story-016-discover-candidate-tags](../stories/story-016-discover-candidate-tags.md) | story-001 | #16 | todo |
| [story-017-preview-cves-fixed-by-candidate](../stories/story-017-preview-cves-fixed-by-candidate.md) | story-010, story-015, story-016, story-020 | #17 | todo |
| [story-018-suggest-best-upgrade](../stories/story-018-suggest-best-upgrade.md) | story-016, story-017 | #18 | todo |
