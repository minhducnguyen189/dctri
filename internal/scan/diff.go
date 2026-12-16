package scan

import (
	"cmp"
	"slices"
)

// DiffRow is one (vulnerability id, package) pair of a comparison (story 015).
type DiffRow struct {
	Severity        Severity // Fixed: the older scan's; New and Still: the newer scan's
	VulnerabilityID string
	PkgName         string
	OlderVersions   []string // distinct installed versions in the older scan; nil for New
	NewerVersions   []string // distinct installed versions in the newer scan; nil for Fixed
	FixedVersion    string   // first non-empty, from the newer side when it has one
	Title           string
	PrimaryURL      string
}

// DiffGroup is one group's rows, in compareFindings order, and their counts
// per severity.
type DiffGroup struct {
	Rows   []DiffRow // never nil
	Counts Counts    // one per row, by the row's Severity
}

// Comparison splits two scans' findings into the three story-015 groups.
type Comparison struct {
	Fixed DiffGroup // in the older scan only
	New   DiffGroup // in the newer scan only
	Still DiffGroup // in both
}

type diffKey struct{ vulnID, pkg string }

// side is one scan's findings for one diffKey, collapsed.
type side struct {
	severity   Severity // the most severe of the findings
	versions   []string // distinct, in finding order
	fixed      string   // first non-empty
	title, url string   // from the first finding
}

// Diff compares two scans' findings (as Store.Findings returns them),
// matching by (VulnerabilityID, PkgName). Installed version, severity and
// target are ignored for matching, so a version bump that keeps a CVE is
// Still present. A pair with several findings in one scan (several installed
// versions) becomes one row; its severity is the most severe of them.
func Diff(older, newer []Finding) Comparison {
	o, oKeys := collapse(older)
	n, nKeys := collapse(newer)
	c := Comparison{Fixed: DiffGroup{Rows: []DiffRow{}}, New: DiffGroup{Rows: []DiffRow{}}, Still: DiffGroup{Rows: []DiffRow{}}}
	for _, k := range oKeys {
		os := o[k]
		if ns, ok := n[k]; ok {
			c.Still.Rows = append(c.Still.Rows, DiffRow{
				Severity: ns.severity, VulnerabilityID: k.vulnID, PkgName: k.pkg,
				OlderVersions: os.versions, NewerVersions: ns.versions,
				FixedVersion: cmp.Or(ns.fixed, os.fixed),
				Title:        cmp.Or(ns.title, os.title), PrimaryURL: cmp.Or(ns.url, os.url),
			})
			continue
		}
		c.Fixed.Rows = append(c.Fixed.Rows, DiffRow{
			Severity: os.severity, VulnerabilityID: k.vulnID, PkgName: k.pkg,
			OlderVersions: os.versions, FixedVersion: os.fixed, Title: os.title, PrimaryURL: os.url,
		})
	}
	for _, k := range nKeys {
		if _, ok := o[k]; ok {
			continue
		}
		ns := n[k]
		c.New.Rows = append(c.New.Rows, DiffRow{
			Severity: ns.severity, VulnerabilityID: k.vulnID, PkgName: k.pkg,
			NewerVersions: ns.versions, FixedVersion: ns.fixed, Title: ns.title, PrimaryURL: ns.url,
		})
	}
	for _, g := range []*DiffGroup{&c.Fixed, &c.New, &c.Still} {
		slices.SortStableFunc(g.Rows, compareDiffRows)
		g.Counts = countRows(g.Rows)
	}
	return c
}

// collapse groups findings by diffKey, returning the keys in first-seen order.
func collapse(findings []Finding) (map[diffKey]*side, []diffKey) {
	m := map[diffKey]*side{}
	var keys []diffKey
	for _, f := range findings {
		k := diffKey{f.VulnerabilityID, f.PkgName}
		s, ok := m[k]
		if !ok {
			m[k] = &side{
				severity: f.Severity, versions: []string{f.InstalledVersion},
				fixed: f.FixedVersion, title: f.Title, url: f.PrimaryURL,
			}
			keys = append(keys, k)
			continue
		}
		if severityRank(f.Severity) < severityRank(s.severity) {
			s.severity = f.Severity
		}
		if !slices.Contains(s.versions, f.InstalledVersion) {
			s.versions = append(s.versions, f.InstalledVersion)
		}
		if s.fixed == "" {
			s.fixed = f.FixedVersion
		}
	}
	return m, keys
}

func compareDiffRows(a, b DiffRow) int {
	if c := cmp.Compare(severityRank(a.Severity), severityRank(b.Severity)); c != 0 {
		return c
	}
	if c := naturalCompare(a.VulnerabilityID, b.VulnerabilityID); c != 0 {
		return c
	}
	return naturalCompare(a.PkgName, b.PkgName)
}

func countRows(rows []DiffRow) Counts {
	var c Counts
	for _, r := range rows {
		switch r.Severity {
		case SeverityCritical:
			c.Critical++
		case SeverityHigh:
			c.High++
		case SeverityMedium:
			c.Medium++
		case SeverityLow:
			c.Low++
		default:
			c.Unknown++
		}
	}
	return c
}
