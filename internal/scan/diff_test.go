package scan

import (
	"slices"
	"testing"
)

func fnd(id, pkg, installed, fixed string, sev Severity) Finding {
	return Finding{VulnerabilityID: id, PkgName: pkg, InstalledVersion: installed, FixedVersion: fixed,
		Severity: sev, Title: "title " + id, PrimaryURL: "https://example.test/" + id}
}

func keysOf(g DiffGroup) []string {
	out := []string{}
	for _, r := range g.Rows {
		out = append(out, r.VulnerabilityID+"/"+r.PkgName)
	}
	return out
}

func TestDiffSplitsIntoThreeGroups(t *testing.T) {
	older := []Finding{fnd("CVE-1", "a", "1", "2", SeverityHigh), fnd("CVE-2", "b", "1", "", SeverityLow)}
	newer := []Finding{fnd("CVE-2", "b", "1", "", SeverityLow), fnd("CVE-3", "c", "1", "", SeverityMedium)}
	c := Diff(older, newer)
	if got := keysOf(c.Fixed); !slices.Equal(got, []string{"CVE-1/a"}) {
		t.Fatalf("fixed = %v", got)
	}
	if got := keysOf(c.New); !slices.Equal(got, []string{"CVE-3/c"}) {
		t.Fatalf("new = %v", got)
	}
	if got := keysOf(c.Still); !slices.Equal(got, []string{"CVE-2/b"}) {
		t.Fatalf("still = %v", got)
	}
	f := c.Fixed.Rows[0]
	if f.NewerVersions != nil || !slices.Equal(f.OlderVersions, []string{"1"}) || f.FixedVersion != "2" ||
		f.Title != "title CVE-1" || f.PrimaryURL != "https://example.test/CVE-1" {
		t.Fatalf("fixed row = %+v", f)
	}
	if n := c.New.Rows[0]; n.OlderVersions != nil || !slices.Equal(n.NewerVersions, []string{"1"}) {
		t.Fatalf("new row = %+v", n)
	}
}

func TestDiffVersionBumpIsStillPresent(t *testing.T) {
	c := Diff(
		[]Finding{fnd("CVE-1", "libssl3", "3.0.11", "", SeverityHigh)},
		[]Finding{fnd("CVE-1", "libssl3", "3.0.15", "", SeverityHigh)},
	)
	if len(c.Fixed.Rows) != 0 || len(c.New.Rows) != 0 || len(c.Still.Rows) != 1 {
		t.Fatalf("comparison = %+v", c)
	}
	r := c.Still.Rows[0]
	if !slices.Equal(r.OlderVersions, []string{"3.0.11"}) || !slices.Equal(r.NewerVersions, []string{"3.0.15"}) {
		t.Fatalf("still row = %+v", r)
	}
}

func TestDiffSameCVEOtherPackageIsFixedAndNew(t *testing.T) {
	c := Diff(
		[]Finding{fnd("CVE-1", "openssl", "3", "", SeverityHigh)},
		[]Finding{fnd("CVE-1", "libssl3", "3", "", SeverityHigh)},
	)
	if !slices.Equal(keysOf(c.Fixed), []string{"CVE-1/openssl"}) || !slices.Equal(keysOf(c.New), []string{"CVE-1/libssl3"}) ||
		len(c.Still.Rows) != 0 {
		t.Fatalf("comparison = %+v", c)
	}
}

func TestDiffIdenticalScansHaveNoFixedOrNew(t *testing.T) {
	fs := []Finding{fnd("CVE-1", "a", "1", "", SeverityHigh), fnd("CVE-2", "b", "1", "", SeverityLow)}
	c := Diff(fs, fs)
	if len(c.Fixed.Rows) != 0 || len(c.New.Rows) != 0 || len(c.Still.Rows) != 2 {
		t.Fatalf("comparison = %+v", c)
	}
	if c.Fixed.Counts != (Counts{}) || c.New.Counts != (Counts{}) || c.Still.Counts != (Counts{High: 1, Low: 1}) {
		t.Fatalf("counts = %+v %+v %+v", c.Fixed.Counts, c.New.Counts, c.Still.Counts)
	}
}

func TestDiffEmptyScans(t *testing.T) {
	c := Diff(nil, []Finding{})
	if c.Fixed.Rows == nil || c.New.Rows == nil || c.Still.Rows == nil {
		t.Fatalf("groups must be non-nil: %+v", c)
	}
	c = Diff(nil, []Finding{fnd("CVE-1", "a", "1", "", SeverityLow)})
	if len(c.New.Rows) != 1 || len(c.Fixed.Rows) != 0 || len(c.Still.Rows) != 0 {
		t.Fatalf("comparison = %+v", c)
	}
	c = Diff([]Finding{fnd("CVE-1", "a", "1", "", SeverityLow)}, nil)
	if len(c.Fixed.Rows) != 1 || len(c.New.Rows) != 0 || len(c.Still.Rows) != 0 {
		t.Fatalf("comparison = %+v", c)
	}
}

func TestDiffCollapsesInstalledVersions(t *testing.T) {
	c := Diff([]Finding{
		fnd("CVE-1", "a", "1.0", "", SeverityMedium),
		fnd("CVE-1", "a", "1.1", "1.2", SeverityHigh),
		fnd("CVE-1", "a", "1.0", "", SeverityMedium),
	}, nil)
	if len(c.Fixed.Rows) != 1 {
		t.Fatalf("fixed = %+v", c.Fixed.Rows)
	}
	r := c.Fixed.Rows[0]
	if r.Severity != SeverityHigh || !slices.Equal(r.OlderVersions, []string{"1.0", "1.1"}) || r.FixedVersion != "1.2" {
		t.Fatalf("row = %+v", r)
	}
	if c.Fixed.Counts != (Counts{High: 1}) {
		t.Fatalf("counts = %+v", c.Fixed.Counts)
	}
}

func TestDiffSeverityFromNewerForStill(t *testing.T) {
	c := Diff(
		[]Finding{fnd("CVE-1", "a", "1", "", SeverityLow)},
		[]Finding{fnd("CVE-1", "a", "1", "", SeverityCritical)},
	)
	if c.Still.Rows[0].Severity != SeverityCritical || c.Still.Counts != (Counts{Critical: 1}) {
		t.Fatalf("still = %+v", c.Still)
	}
}

func TestDiffFixedVersionPrefersNewer(t *testing.T) {
	c := Diff(
		[]Finding{fnd("CVE-1", "a", "1", "1.5", SeverityLow), fnd("CVE-2", "b", "1", "2.0", SeverityLow)},
		[]Finding{fnd("CVE-1", "a", "1", "1.6", SeverityLow), fnd("CVE-2", "b", "1", "", SeverityLow)},
	)
	if c.Still.Rows[0].FixedVersion != "1.6" || c.Still.Rows[1].FixedVersion != "2.0" {
		t.Fatalf("still = %+v", c.Still.Rows)
	}
}

func TestDiffCountsMatchRows(t *testing.T) {
	older := []Finding{
		fnd("CVE-1", "a", "1", "", SeverityCritical), fnd("CVE-2", "a", "1", "", SeverityHigh),
		fnd("CVE-3", "a", "1", "", SeverityMedium), fnd("CVE-4", "a", "1", "", SeverityLow),
		fnd("CVE-5", "a", "1", "", SeverityUnknown), fnd("CVE-6", "a", "1", "", SeverityLow),
	}
	c := Diff(older, nil)
	if c.Fixed.Counts != (Counts{Critical: 1, High: 1, Medium: 1, Low: 2, Unknown: 1}) {
		t.Fatalf("counts = %+v", c.Fixed.Counts)
	}
}

func TestDiffRowOrder(t *testing.T) {
	c := Diff(nil, []Finding{
		fnd("CVE-2024-10000", "b", "1", "", SeverityHigh),
		fnd("CVE-2024-1", "z", "1", "", SeverityUnknown),
		fnd("CVE-2024-999", "b", "1", "", SeverityHigh),
		fnd("CVE-2024-999", "a", "1", "", SeverityHigh),
		fnd("CVE-2025-5", "a", "1", "", SeverityCritical),
	})
	want := []string{"CVE-2025-5/a", "CVE-2024-999/a", "CVE-2024-999/b", "CVE-2024-10000/b", "CVE-2024-1/z"}
	if got := keysOf(c.New); !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

func TestDiffGroupsNeverNil(t *testing.T) {
	c := Diff(nil, nil)
	for name, g := range map[string]DiffGroup{"fixed": c.Fixed, "new": c.New, "still": c.Still} {
		if g.Rows == nil {
			t.Fatalf("%s rows are nil", name)
		}
	}
}
