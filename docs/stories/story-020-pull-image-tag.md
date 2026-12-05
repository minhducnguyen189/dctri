---
story: 020
epic: 006
status: todo
issue: 20
---

# Story: Pull a newer image tag

## Story
As an administrator, I want to pull a specific newer tag of an image, so that it is available locally for scanning and upgrading (upgrade mode a).

## Acceptance criteria
- [ ] Given an image and a tag (from story-016's list or typed), when I click Pull, then the image is pulled and appears in Images.
- [ ] Given the pull is in progress, then I see progress (layers / bytes) and can navigate away without cancelling it.
- [ ] Given the pull fails, then I see the registry error message.
- [ ] Given the tag is already present locally with the same digest, then the pull reports "Already up to date".
- [ ] Given "Scan after pull" is checked (default), when the pull succeeds, then a scan is enqueued for the new tag.

## Dependencies
**Depends on:** story-007
**Blocks:** story-017, story-021
