---
story: 018
epic: 005
status: todo
issue: 18
---

# Story: Auto-suggest the best upgrade candidate

## Story
As an administrator, I want the app to suggest which tag to upgrade to, so that I don't have to evaluate tags one by one.

## Acceptance criteria
- [ ] Given newer tags exist, when I click "Suggest", then the app evaluates at most two candidates: the newest tag in the same minor line and the newest in the same major line (deduplicated), using story-017.
- [ ] Given evaluations finish, then the candidate fixing the most CRITICAL+HIGH CVEs (tie-break: fewer introduced, then smaller version jump) is marked **Recommended** with a one-line reason.
- [ ] Given no candidate fixes any CVE, then the result says "No newer tag in this line reduces vulnerabilities".
- [ ] Given no semver-like newer tags exist, then Suggest is disabled with a tooltip explaining manual selection.

## Dependencies
**Depends on:** story-016, story-017
**Blocks:** none

## Notes
Newer-major candidates are listed for manual evaluation but never auto-recommended (breaking changes risk).
