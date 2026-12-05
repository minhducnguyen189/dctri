---
story: 004
epic: 001
status: todo
issue: 4
---

# Story: Admin creates a user

## Story
As the admin, I want to create additional user accounts, so that other people can use the app with their own login.

## Acceptance criteria
- [ ] Given I am the admin, when I open Users, then I see a list of all users with username and created date.
- [ ] Given I am the admin, when I create a user with a unique username and a valid password, then the user appears in the list and can log in.
- [ ] Given the username already exists, when I submit, then I see "Username already taken" and nothing is created.
- [ ] Given I am a non-admin user, when I open Users or call `POST /api/users`, then the menu entry is hidden and the API returns 403.

## Dependencies
**Depends on:** story-003
**Blocks:** story-005

## Notes
All non-admin users have full access to everything else (by design — decided in interview). Only user management is admin-only.
