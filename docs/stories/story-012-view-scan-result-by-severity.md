---
story: 012
epic: 003
status: todo
issue: 12
---

# Story: View a scan result grouped by severity

## Story
As an administrator, I want to see a scan's CVEs broken down by CRITICAL, HIGH, MEDIUM, LOW, UNKNOWN, so that I know what to fix first.

## Acceptance criteria
- [ ] Given a succeeded scan, when I open it, then I see a count per severity (CRITICAL, HIGH, MEDIUM, LOW, UNKNOWN) with distinct colours, and the scan date and Trivy DB date.
- [ ] Given the CVE table, when I view it, then each row shows CVE ID (linked to its URL), severity, package, installed version, fixed version (or "no fix"), and title, sorted by severity then CVE ID.
- [ ] Given I click a severity count or use the filter, then the table shows only that severity; a "Has fix" toggle hides CVEs without a fixed version.
- [ ] Given a scan with zero vulnerabilities, when I open it, then I see "No vulnerabilities found" with all counts at 0.
- [ ] Given a failed scan, when I open it, then I see the error instead of the table.

## Dependencies
**Depends on:** story-010
**Blocks:** story-013, story-015
