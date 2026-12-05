---
story: 015
epic: 004
status: todo
issue: 15
---

# Story: Compare two scans to see fixed and new CVEs

## Story
As an administrator, I want to compare two scans side by side, so that I can see which CVEs were fixed and which appeared after an upgrade.

## Acceptance criteria
- [ ] Given I select two scans in History and click Compare, then I see three groups: **Fixed** (in older only), **New** (in newer only), **Still present** (in both), each with counts per severity.
- [ ] Given a CVE appears in both scans on different packages/versions, when compared, then matching is by (CVE ID, package name) so a package version bump that keeps the CVE is "Still present".
- [ ] Given the two scans are compared, then the header shows both tags, image IDs, and scan dates, with older always on the left regardless of selection order.
- [ ] Given two identical scans, when compared, then Fixed and New show "None".
- [ ] Given I open a compare URL, when I share or reload it, then the same comparison renders (scan IDs in the URL).

## Dependencies
**Depends on:** story-012, story-014
**Blocks:** story-017 (reuses the diff logic)
