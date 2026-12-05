---
story: 024
epic: 008
status: todo
issue: 24
---

# Story: Download a backup from the UI

## Story
As an administrator, I want to download a backup of the app's data with one click, so that I can recover if the host or volume is lost.

## Acceptance criteria
- [ ] Given I open Settings → Backup, when I click "Download backup", then a file `dctri-backup-<YYYYMMDD-HHMMSS>.tar.gz` downloads.
- [ ] Given the backup file, when inspected, then it contains a consistent SQLite snapshot (users with password hashes, sessions excluded, scans, schedules, settings, activity log) and a `manifest.json` with app version, schema version, and creation time.
- [ ] Given scans are running during backup, when the backup is taken, then it still succeeds and is internally consistent (SQLite online backup / `VACUUM INTO`).
- [ ] Given the backup, when inspected, then it does **not** contain container images, container volumes, or the Trivy cache.

## Dependencies
**Depends on:** story-001, story-003
**Blocks:** story-025

## Notes
Default chosen by Claude (not confirmed in interview): manual download only, no scheduled backups in v1. The file holds password hashes — the UI shows a note to store it securely.
