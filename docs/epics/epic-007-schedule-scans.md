---
epic: 007
status: draft
issue: 32
---

# Epic: Scheduled scans

## Goal
The administrator sets schedules (daily, weekly or custom cron) so that images are rescanned automatically and the exposure shown stays current without manual effort.

## Success criteria
- A daily schedule for "all images" produces a new scan per image every day; scan history shows the trigger as the schedule.

## Out of scope
- Notifications on new CRITICAL CVEs (strong candidate for a follow-up epic).
- Replaying missed runs after downtime.

## Stories
| Story doc | Depends on | Issue | Status |
|---|---|---|---|
| [story-022-manage-scan-schedules](../stories/story-022-manage-scan-schedules.md) | story-003 | #22 | todo |
| [story-023-run-scheduled-scans](../stories/story-023-run-scheduled-scans.md) | story-010, story-022 | #23 | todo |
