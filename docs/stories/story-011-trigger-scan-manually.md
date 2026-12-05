---
story: 011
epic: 003
status: todo
issue: 11
---

# Story: Trigger a scan manually from the UI

## Story
As an administrator, I want to click "Scan" on one or more images, so that I can check their CVEs on demand.

## Acceptance criteria
- [ ] Given I am on Images, when I click Scan on a row, then a job is enqueued and the row shows "Queued", then "Scanning…", then the result, without a page reload.
- [ ] Given I select multiple images and click "Scan selected", then one job per image is enqueued.
- [ ] Given a "Scan all" button, when I click it and confirm, then every tagged image is enqueued.
- [ ] Given a scan fails, when I view the row, then it shows "Scan failed" with the error message on hover/click.
- [ ] Given I open Scan queue, when jobs exist, then I see queued/running/recent jobs with who triggered them (user or schedule).

## Dependencies
**Depends on:** story-008, story-010
**Blocks:** none

## Notes
Status updates via polling (every 2 s while jobs are active) or SSE — implementer's choice.
