---
story: 022
epic: 007
status: todo
issue: 22
---

# Story: Create, edit, and delete scan schedules

## Story
As an administrator, I want to define when scans run automatically, so that my exposure stays current without me remembering to scan.

## Acceptance criteria
- [ ] Given I open Schedules, when I create a schedule, then I can choose frequency (daily at HH:MM, weekly on day + HH:MM, or a custom 5-field cron), a scope (all tagged images, or selected repositories), and an enabled toggle.
- [ ] Given an invalid cron expression, when I save, then I see a validation error and it is not saved.
- [ ] Given a saved schedule, when I view the list, then each shows its description, scope, next run time (in the server's timezone, shown in the UI), last run time, and last run outcome.
- [ ] Given I edit or disable a schedule, when I save, then the next run time updates immediately.
- [ ] Given I delete a schedule and confirm, then it no longer runs; past scans it triggered remain in history.

## Dependencies
**Depends on:** story-003
**Blocks:** story-023

## Notes
Timezone from the container's `TZ` env var, default UTC; shown in the UI so the admin isn't surprised.
