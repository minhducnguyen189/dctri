---
story: 003
epic: 001
status: todo
issue: 3
---

# Story: Log in and log out

## Story
As a user, I want to log in with my username and password and log out, so that only people with accounts can manage my containers.

## Acceptance criteria
- [ ] Given valid credentials, when I log in, then I land on the images page and a secure, HttpOnly, SameSite session cookie is set.
- [ ] Given invalid credentials, when I log in, then I see "Invalid username or password" (no hint which one was wrong).
- [ ] Given I am not logged in, when I call any `/api/*` endpoint except setup, login and health, then I get 401 and the UI redirects to `/login`.
- [ ] Given I am logged in, when I click Log out, then my session is invalidated server-side and I return to `/login`.
- [ ] Given 10 failed logins for one username within 15 minutes, when another attempt is made, then it is rejected for 15 minutes.

## Dependencies
**Depends on:** story-002
**Blocks:** story-004, story-005, and all UI stories behind login

## Non-functional
Session lifetime 7 days sliding; sessions stored in SQLite so they survive restarts.
