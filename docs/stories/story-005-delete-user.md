---
story: 005
epic: 001
status: todo
issue: 5
---

# Story: Admin deletes a user

## Story
As the admin, I want to delete a user account, so that people who should no longer have access are locked out.

## Acceptance criteria
- [ ] Given I am the admin, when I delete a user and confirm, then the user is removed and all their active sessions are invalidated immediately.
- [ ] Given I am the admin, when I try to delete my own account, then the delete action is disabled and the API returns 409.
- [ ] Given the deleted user had triggered scans or upgrades, when I view history, then those records remain and show the username as "(deleted user)".
- [ ] Given I am a non-admin user, when I call `DELETE /api/users/{id}`, then the API returns 403.

## Dependencies
**Depends on:** story-004
**Blocks:** none
