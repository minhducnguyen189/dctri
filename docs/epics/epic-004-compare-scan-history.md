---
epic: 004
status: draft
issue: 29
---

# Epic: Scan history and comparison

## Goal
The administrator can see how an image repository's vulnerabilities changed over time and compare any two scans, so they can confirm which CVEs an upgrade actually fixed.

## Success criteria
- After upgrading `nginx:1.25.3` to `nginx:1.27.x`, History shows both scans and Compare lists the fixed CVEs.

## Out of scope
- Trend charts over time (possible follow-up).
- Retention / automatic pruning of old scans.

## Stories
| Story doc | Depends on | Issue | Status |
|---|---|---|---|
| [story-014-view-scan-history](../stories/story-014-view-scan-history.md) | story-010 | #14 | todo |
| [story-015-compare-two-scans](../stories/story-015-compare-two-scans.md) | story-012, story-014 | #15 | todo |
