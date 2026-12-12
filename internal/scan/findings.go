package scan

import (
	"cmp"
	"context"
	"slices"

	"github.com/minhducnguyen189/dctri/internal/natural"
)

// Findings returns a scan's vulnerabilities grouped into findings, sorted by
// severity (CRITICAL first), then vulnerability id and package in natural
// order, then installed version. It returns an empty, non-nil slice when the
// scan has none.
func (s *Store) Findings(ctx context.Context, scanID string) ([]Finding, error) {
	vulns, err := s.Vulnerabilities(ctx, scanID)
	if err != nil {
		return nil, err
	}
	return groupFindings(vulns), nil
}

type findingKey struct {
	sev                    Severity
	vulnID, pkg, installed string
}

// groupFindings groups vulns (in id order) by findingKey and sorts the result.
func groupFindings(vulns []Vulnerability) []Finding {
	out := []Finding{}
	idx := map[findingKey]int{}
	for _, v := range vulns {
		k := findingKey{v.Severity, v.VulnerabilityID, v.PkgName, v.InstalledVersion}
		i, ok := idx[k]
		if !ok {
			idx[k] = len(out)
			out = append(out, Finding{
				Severity: v.Severity, VulnerabilityID: v.VulnerabilityID, PkgName: v.PkgName,
				InstalledVersion: v.InstalledVersion, FixedVersion: v.FixedVersion,
				Title: v.Title, PrimaryURL: v.PrimaryURL, Targets: []string{v.Target},
			})
			continue
		}
		f := &out[i]
		if f.FixedVersion == "" {
			f.FixedVersion = v.FixedVersion
		}
		if !slices.Contains(f.Targets, v.Target) {
			f.Targets = append(f.Targets, v.Target)
		}
	}
	slices.SortStableFunc(out, compareFindings)
	return out
}

func compareFindings(a, b Finding) int {
	if c := cmp.Compare(severityRank(a.Severity), severityRank(b.Severity)); c != 0 {
		return c
	}
	if c := naturalCompare(a.VulnerabilityID, b.VulnerabilityID); c != 0 {
		return c
	}
	if c := naturalCompare(a.PkgName, b.PkgName); c != 0 {
		return c
	}
	return naturalCompare(a.InstalledVersion, b.InstalledVersion)
}

func naturalCompare(a, b string) int {
	switch {
	case natural.Less(a, b):
		return -1
	case natural.Less(b, a):
		return 1
	default:
		return 0
	}
}
