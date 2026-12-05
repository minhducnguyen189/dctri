---
story: 009
epic: 002
status: todo
issue: 9
---

# Story: List containers and their status

## Story
As an administrator, I want to see all containers with their image and state, so that I know which running workloads are affected by vulnerable images.

## Acceptance criteria
- [ ] Given containers exist, when I open Containers, then I see name, image (repo:tag), state (running/exited/paused/created), status text, ports, and created date.
- [ ] Given "Show stopped" is off (default on), when I view the list, then only running containers are shown.
- [ ] Given a container belongs to a compose project, when I view it, then the compose project name is shown (from the `com.docker.compose.project` label).
- [ ] Given I click a container's image, when the image exists locally, then I navigate to that image's detail page.
- [ ] Given no containers exist, when I open Containers, then I see an empty state.

## Dependencies
**Depends on:** story-007, story-003
**Blocks:** story-019, story-021
