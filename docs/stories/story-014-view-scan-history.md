---
story: 014
epic: 004
status: todo
issue: 14
---

# Story: View scan history for an image

## Story
As an administrator, I want to see all past scans of an image repository, so that I can track how its exposure changes over time.

## Acceptance criteria
- [ ] Given an image repository (e.g. `nginx`) with several scans across tags, when I open its History tab, then I see every scan with date, tag, image ID, severity counts, trigger (user/schedule/upgrade), and status, newest first.
- [ ] Given I click a history row, then the full scan result (story-012 view) opens.
- [ ] Given an image was deleted from the host, when I open History via the global Scans page, then its past scans are still listed.
- [ ] Given a repository with a single scan, when I open History, then the "Compare" action is disabled with a tooltip "Need at least two scans".

## Dependencies
**Depends on:** story-010
**Blocks:** story-015

## Notes
History is keyed by repository (name without tag) so scans of `nginx:1.25` and `nginx:1.27` appear together — that is what makes "before vs after upgrade" comparable.
