---
story: 002
epic: 001
status: todo
issue: 2
---

# Story: Set up the first admin account on first launch

## Story
As the person installing the app, I want to be forced to create the admin account on first visit, so that the app is never reachable without authentication.

## Acceptance criteria
- [ ] Given no users exist, when I open any URL in the app, then I am redirected to `/setup`.
- [ ] Given I am on `/setup`, when I submit a username and a password (min 12 chars) with matching confirmation, then the admin account is created and I am logged in.
- [ ] Given a password shorter than 12 chars or a mismatched confirmation, when I submit, then I see a validation error and no account is created.
- [ ] Given an admin already exists, when anyone requests `/setup` or `POST /api/setup`, then the page redirects to login and the API returns 409.
- [ ] Given two setup requests arrive concurrently, when both are processed, then exactly one admin is created.

## Dependencies
**Depends on:** story-001
**Blocks:** story-003

## Notes
Passwords hashed with bcrypt or argon2id. The first account is flagged `is_admin = true`; it is the only role distinction in the system.
