---
story: 006
epic: 001
status: todo
issue: 6
---

# Story: Change my own password

## Story
As any user, I want to change my password, so that I can replace the initial password the admin gave me.

## Acceptance criteria
- [ ] Given I am logged in, when I submit my current password and a valid new password, then the password is changed and my other sessions are invalidated.
- [ ] Given the current password is wrong, when I submit, then I see an error and the password is unchanged.
- [ ] Given the new password is shorter than 12 chars, when I submit, then I see a validation error.

## Dependencies
**Depends on:** story-003
**Blocks:** none

## Notes
**Net-new** — not in the original 9 points. Without it, the admin knows every user's password forever.
