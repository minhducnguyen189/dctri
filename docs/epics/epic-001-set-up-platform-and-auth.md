---
epic: 001
status: draft
issue: 26
---

# Epic: Platform foundation and authentication

## Goal
An administrator can deploy dctri on a Docker or Podman host with one `compose up -d`, create the admin account on first visit, and let the admin add or remove other users. Every user except the admin has full access to the app; only user management is admin-only. Everything else is built on this.

## Success criteria
- On a fresh host, `compose up -d` → `/setup` → logged in as admin in under 2 minutes.
- No API endpoint except setup, login and health is reachable without a session.
- The admin can create and delete users; deleted users lose access immediately.

## Out of scope
- LDAP / OIDC / SSO, MFA.
- Roles and permissions beyond "admin manages users".
- Password reset via email (no email integration).
- TLS termination (put a reverse proxy in front).

## Stories
| Story doc | Depends on | Issue | Status |
|---|---|---|---|
| [story-001-scaffold-single-container-app](../stories/story-001-scaffold-single-container-app.md) | none | #1 | todo |
| [story-002-set-up-first-admin](../stories/story-002-set-up-first-admin.md) | story-001 | #2 | todo |
| [story-003-log-in-and-out](../stories/story-003-log-in-and-out.md) | story-002 | #3 | todo |
| [story-004-create-user](../stories/story-004-create-user.md) | story-003 | #4 | todo |
| [story-005-delete-user](../stories/story-005-delete-user.md) | story-004 | #5 | todo |
| [story-006-change-own-password](../stories/story-006-change-own-password.md) | story-003 *(net-new)* | #6 | todo |
