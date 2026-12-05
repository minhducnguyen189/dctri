---
epic: 003
status: draft
issue: 28
---

# Epic: CVE scanning with Trivy

## Goal
The administrator, who doesn't scan at all today, can scan any local image with Trivy and see its vulnerabilities by severity (CRITICAL, HIGH, MEDIUM, LOW, UNKNOWN). The image list shows the host's overall exposure at a glance.

## Success criteria
- Scanning a typical image (e.g. `nginx`) from a click to a severity breakdown takes under 2 minutes, Trivy DB download included on first scan.
- The image list shows a severity summary for every scanned image.

## Out of scope
- Scanners other than Trivy; misconfiguration, secret or license scanning.
- SBOM export, report export (PDF/CSV).
- Notifications (email, Slack, webhooks).
- Offline or air-gapped Trivy DB (*default chosen by Claude: the host is assumed to have internet access*).
- Parallel scans (*default: one at a time*).

## Stories
| Story doc | Depends on | Issue | Status |
|---|---|---|---|
| [story-010-run-trivy-scan-jobs](../stories/story-010-run-trivy-scan-jobs.md) | story-007 | #10 | todo |
| [story-011-trigger-scan-manually](../stories/story-011-trigger-scan-manually.md) | story-008, story-010 | #11 | todo |
| [story-012-view-scan-result-by-severity](../stories/story-012-view-scan-result-by-severity.md) | story-010 | #12 | todo |
| [story-013-show-severity-summary-on-images](../stories/story-013-show-severity-summary-on-images.md) | story-008, story-012 | #13 | todo |
