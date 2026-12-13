package scan

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/minhducnguyen189/dctri/internal/auth"
)

func vuln(target, id, pkg, installed, fixed string, sev Severity) Vulnerability {
	return Vulnerability{Target: target, VulnerabilityID: id, PkgName: pkg, InstalledVersion: installed,
		FixedVersion: fixed, Severity: sev, Title: "title " + id, PrimaryURL: "https://example.test/" + id}
}

// findingsOf runs one scan to success with vulns and returns its findings.
func findingsOf(t *testing.T, vulns ...Vulnerability) []Finding {
	t.Helper()
	q, c, _ := newTestQueue(t)
	mustEnqueue(t, q, scheduleReq(imageID("a")))
	j := runToEnd(t, q, c, true, vulns)
	got, err := q.Findings(context.Background(), j.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestFindingsGroupsAcrossTargets(t *testing.T) {
	got := findingsOf(t,
		vuln("app/b.lock", "CVE-1", "lodash", "1.0", "", SeverityHigh),
		vuln("app/a.lock", "CVE-1", "lodash", "1.0", "", SeverityHigh),
		vuln("app/b.lock", "CVE-1", "lodash", "1.0", "", SeverityHigh), // repeated target
	)
	if len(got) != 1 {
		t.Fatalf("findings = %+v, want 1", got)
	}
	if want := []string{"app/b.lock", "app/a.lock"}; !slices.Equal(got[0].Targets, want) {
		t.Fatalf("targets = %v, want %v", got[0].Targets, want)
	}
	if got[0].Title != "title CVE-1" || got[0].PrimaryURL != "https://example.test/CVE-1" {
		t.Fatalf("finding = %+v", got[0])
	}
}

func TestFindingsKeepsDifferentVersionsApart(t *testing.T) {
	got := findingsOf(t,
		vuln("os", "CVE-1", "openssl", "3.0.1", "", SeverityHigh),
		vuln("os", "CVE-1", "openssl", "3.0.2", "", SeverityHigh),
	)
	if len(got) != 2 || got[0].InstalledVersion != "3.0.1" || got[1].InstalledVersion != "3.0.2" {
		t.Fatalf("findings = %+v", got)
	}
}

func TestFindingsFirstNonEmptyFix(t *testing.T) {
	got := findingsOf(t,
		vuln("a", "CVE-1", "zlib", "1.0", "", SeverityLow),
		vuln("b", "CVE-1", "zlib", "1.0", "1.1", SeverityLow),
		vuln("c", "CVE-1", "zlib", "1.0", "1.2", SeverityLow),
	)
	if len(got) != 1 || got[0].FixedVersion != "1.1" {
		t.Fatalf("findings = %+v, want fix 1.1", got)
	}
}

func TestFindingsSortOrder(t *testing.T) {
	got := findingsOf(t,
		vuln("os", "CVE-2024-10000", "b", "1", "", SeverityHigh),
		vuln("os", "CVE-2024-1", "z", "1", "", SeverityUnknown),
		vuln("os", "CVE-2024-999", "b", "1", "", SeverityHigh),
		vuln("os", "CVE-2024-999", "a", "1", "", SeverityHigh),
		vuln("os", "CVE-2020-1", "a", "1", "", SeverityLow),
		vuln("os", "CVE-2025-5", "a", "1", "", SeverityCritical),
		vuln("os", "CVE-2019-1", "a", "1", "", SeverityMedium),
	)
	var order []string
	for _, f := range got {
		order = append(order, string(f.Severity)+" "+f.VulnerabilityID+" "+f.PkgName)
	}
	want := []string{
		"CRITICAL CVE-2025-5 a",
		"HIGH CVE-2024-999 a",
		"HIGH CVE-2024-999 b",
		"HIGH CVE-2024-10000 b",
		"MEDIUM CVE-2019-1 a",
		"LOW CVE-2020-1 a",
		"UNKNOWN CVE-2024-1 z",
	}
	if !slices.Equal(order, want) {
		t.Fatalf("order =\n%v\nwant\n%v", order, want)
	}
}

func TestFindingsMatchCounts(t *testing.T) {
	q, c, _ := newTestQueue(t)
	ctx := context.Background()
	mustEnqueue(t, q, scheduleReq(imageID("a")))
	vulns, _ := reportFor(t, imageID("a")).vulnerabilities("")
	// Repeat every row under a second target: counts and findings must both ignore it.
	for _, v := range slices.Clone(vulns) {
		v.Target = "copy/" + v.Target
		vulns = append(vulns, v)
	}
	j := runToEnd(t, q, c, true, vulns)
	view, err := q.View(ctx, j.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := q.Findings(ctx, j.ID)
	if err != nil {
		t.Fatal(err)
	}
	per := map[Severity]int{}
	for _, f := range got {
		per[f.Severity]++
	}
	n := view.Counts
	want := map[Severity]int{SeverityCritical: n.Critical, SeverityHigh: n.High, SeverityMedium: n.Medium,
		SeverityLow: n.Low, SeverityUnknown: n.Unknown}
	for sev, w := range want {
		if per[sev] != w {
			t.Errorf("%s: %d findings, counts say %d", sev, per[sev], w)
		}
	}
	if len(got) == 0 {
		t.Fatal("fixture produced no findings")
	}
}

func TestFindingsEmpty(t *testing.T) {
	got := findingsOf(t)
	if got == nil || len(got) != 0 {
		t.Fatalf("findings = %#v, want empty non-nil", got)
	}
}

func TestGetViewSucceededHasCounts(t *testing.T) {
	q, c, _ := newTestQueue(t)
	mustEnqueue(t, q, scheduleReq(imageID("a")))
	j := runToEnd(t, q, c, true, []Vulnerability{vuln("os", "CVE-1", "a", "1", "", SeverityCritical)})
	v, err := q.View(context.Background(), j.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Status != StatusSucceeded || v.Counts == nil || *v.Counts != (Counts{Critical: 1}) || v.TrivyVersion != "0.77.0" {
		t.Fatalf("view = %+v counts %+v", v, v.Counts)
	}
}

func TestGetViewFailedNoCounts(t *testing.T) {
	q, c, _ := newTestQueue(t)
	mustEnqueue(t, q, scheduleReq(imageID("a")))
	j := runToEnd(t, q, c, false, nil)
	v, err := q.View(context.Background(), j.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Status != StatusFailed || v.Counts != nil || v.Error != "boom" {
		t.Fatalf("view = %+v", v)
	}
}

func TestGetViewDeletedUser(t *testing.T) {
	q, _, conn := newTestQueue(t)
	ctx := context.Background()
	bob := createUser(t, conn, "bob")
	j := mustEnqueue(t, q, Request{ImageID: imageID("a"), ImageRef: "nginx:1.27", Trigger: TriggerUser, UserID: &bob})
	v, err := q.View(ctx, j.ID)
	if err != nil || v.Username == nil || *v.Username != "bob" {
		t.Fatalf("view = %+v, %v", v, err)
	}
	if _, err := (&auth.UserStore{DB: conn}).Delete(ctx, bob); err != nil {
		t.Fatal(err)
	}
	v, err = q.View(ctx, j.ID)
	if err != nil || v.Username != nil || v.Trigger != TriggerUser {
		t.Fatalf("after delete: view = %+v, %v", v, err)
	}
}

func TestGetViewNotFound(t *testing.T) {
	q, _, _ := newTestQueue(t)
	_, err := q.View(context.Background(), "0193a000-0000-7000-8000-000000000000")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}
