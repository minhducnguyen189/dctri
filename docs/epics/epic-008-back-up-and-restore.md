---
epic: 008
status: draft
issue: 33
---

# Epic: Backup and restore

## Goal
From the UI, the administrator can download a single backup file of all dctri data and restore it on the same or a new host, including straight from the first-run setup page.

## Success criteria
- Back up on host A, then restore on a fresh install on host B: users, scan history and schedules all appear and the same logins work.

## Out of scope
- Backing up container images, volumes or the Trivy cache.
- Scheduled or automatic backups, and remote backup targets such as S3 (*default chosen by Claude: manual only*).
- Encrypting the backup file.

## Stories
| Story doc | Depends on | Issue | Status |
|---|---|---|---|
| [story-024-download-backup](../stories/story-024-download-backup.md) | story-001, story-003 | #24 | todo |
| [story-025-restore-backup](../stories/story-025-restore-backup.md) | story-024, story-002 | #25 | todo |
