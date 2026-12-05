---
story: 008
epic: 002
status: todo
issue: 8
---

# Story: List all container images on the host

## Story
As an administrator, I want to see every image on my host, so that I know what I have before I scan it.

## Acceptance criteria
- [ ] Given the runtime has images, when I open Images, then I see each image with repository, tag, image ID (short), size, created date, and number of containers using it.
- [ ] Given an image has multiple tags, when I view the list, then each repo:tag is a row sharing the same image ID.
- [ ] Given dangling images (`<none>:<none>`), when I view the list, then they are hidden by default and shown when "Show untagged" is toggled.
- [ ] Given I type in the search box, when the text matches repository or tag, then the list filters immediately.
- [ ] Given the runtime has no images, when I open Images, then I see an empty state "No images found on this host."

## Dependencies
**Depends on:** story-007, story-003
**Blocks:** story-011, story-013

## Non-functional
List renders in < 2 s for 500 images.
