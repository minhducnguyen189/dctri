---
story: 019
epic: 006
status: todo
issue: 19
---

# Story: Start, stop, restart, and remove containers

## Story
As an administrator, I want to start, stop, restart, and remove containers from the UI, so that I don't need the CLI for routine operations.

## Acceptance criteria
- [ ] Given a stopped container, when I click Start, then it starts and the row state updates to running.
- [ ] Given a running container, when I click Stop or Restart, then the action completes and the state updates; Stop uses the runtime's default timeout.
- [ ] Given a container, when I click Remove and confirm (typing the container name), then it is removed; running containers must be stopped first (Remove disabled otherwise).
- [ ] Given an action fails, then I see the runtime's error message and the state is refreshed from the runtime.
- [ ] Given the app's own container is listed, when I view it, then Stop/Restart/Remove are disabled with "This is the dctri container".
- [ ] Given any action, when it completes, then an activity entry (user, action, container, result, time) is recorded.

## Dependencies
**Depends on:** story-007, story-009
**Blocks:** story-021 (reuses stop/start/remove)
