---
story: 013
epic: 003
status: todo
issue: 13
---

# Story: Show latest severity summary on the image list

## Story
As an administrator, I want each image row to show its latest scan's severity counts, so that I can see my exposure across the whole host at a glance.

## Acceptance criteria
- [ ] Given an image has a succeeded scan, when I view Images, then the row shows C/H/M/L badges with counts and "scanned <relative time>".
- [ ] Given an image was never scanned, when I view Images, then the row shows "Not scanned".
- [ ] Given I sort by severity, then images are ordered by CRITICAL count, then HIGH, descending.
- [ ] Given a dashboard header, when I view Images, then I see host totals: images scanned / total, and total CRITICAL and HIGH across latest scans.

## Dependencies
**Depends on:** story-008, story-012
**Blocks:** none
