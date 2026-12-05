---
story: 017
epic: 005
status: todo
issue: 17
---

# Story: Preview which CVEs a candidate tag would fix

## Story
As an administrator, I want to pick a candidate tag and see which CVEs upgrading to it would fix, so that I can choose an upgrade that actually helps.

## Acceptance criteria
- [ ] Given I pick a candidate tag and click "Evaluate", then the app pulls that tag, enqueues a scan (trigger = `candidate`), and shows progress.
- [ ] Given the candidate scan succeeds, then I see the comparison against the current image's latest scan: **Would fix**, **Would introduce**, **Still present**, with severity counts (reusing story-015's diff).
- [ ] Given the current image has never been scanned, when I click Evaluate, then the current image is scanned first, then the candidate.
- [ ] Given the pull fails (tag gone, network, rate limit), then the evaluation shows the pull error and no scan is created.
- [ ] Given evaluated candidates exist, when I reopen the Upgrade tab, then previously evaluated tags show their "would fix" counts without rescanning.

## Dependencies
**Depends on:** story-010, story-015, story-016, story-020 (pull)
**Blocks:** story-018

## Notes
Pulled candidate images stay on the host (they're needed if the admin then upgrades). Show disk size of what was pulled.
