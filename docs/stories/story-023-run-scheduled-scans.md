---
story: 023
epic: 007
status: todo
issue: 23
---

# Story: Execute scheduled scans

## Story
As an administrator, I want enabled schedules to enqueue scans at their time, so that scans happen while I'm not watching.

## Acceptance criteria
- [ ] Given an enabled schedule's time arrives, then one scan per image in its scope is enqueued with trigger = `schedule:<name>`.
- [ ] Given the scope is "all tagged images", then the image list is resolved at run time (new images are included, removed ones skipped).
- [ ] Given the app was down at the scheduled time, when it starts, then missed runs are **not** replayed; the next future run is used.
- [ ] Given a previous run's jobs are still queued, when the schedule fires again, then duplicate jobs for the same image are not created (story-010 dedup).
- [ ] Given a run completes, then the schedule's last-run time and outcome (N succeeded / M failed) are updated.

## Dependencies
**Depends on:** story-010, story-022
**Blocks:** none
