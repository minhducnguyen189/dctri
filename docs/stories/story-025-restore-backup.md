---
story: 025
epic: 008
status: todo
issue: 25
---

# Story: Restore a backup from the UI

## Story
As an administrator, I want to upload a backup file to restore the app's data, so that I can move to a new host or recover after data loss.

## Acceptance criteria
- [ ] Given I upload a valid backup and confirm by typing `RESTORE`, then all current app data is replaced with the backup's, all sessions are invalidated, and I'm redirected to login.
- [ ] Given a backup from an older schema version, when restored, then migrations run and the restore succeeds.
- [ ] Given a backup from a newer app version, a corrupted file, or a non-backup file, when uploaded, then it is rejected with a clear reason and current data is untouched.
- [ ] Given the restore fails midway, then the previous data is still intact (restore into a temp file, swap atomically).
- [ ] Given a fresh install that is still on the `/setup` page, when I choose "Restore from backup" there, then I can restore without creating an admin first.

## Dependencies
**Depends on:** story-024, story-002
**Blocks:** none

## Notes
Scan jobs queued/running at restore time are cancelled before the swap.
