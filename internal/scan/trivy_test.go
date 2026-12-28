package scan

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseReport(t *testing.T) {
	r, err := parseReport(readFixture(t, "report-dctri.json"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Metadata.ImageID != "sha256:5e062b820aff4e61cf01bcc61e8cea47ec3ee4e7c4c11bdc587f0e1ae5bf572c" {
		t.Fatalf("ImageID = %q", r.Metadata.ImageID)
	}
	vulns, odd := r.vulnerabilities("scan-1")
	if len(vulns) != 6 || len(odd) != 0 {
		t.Fatalf("got %d vulns, odd %v; want 6, none", len(vulns), odd)
	}
	want := Vulnerability{
		ScanID: "scan-1", Target: "localhost/dctri:dev (debian 12.15)", VulnerabilityID: "DLA-4845-1",
		PkgName: "ca-certificates", InstalledVersion: "20250419~deb12u1", FixedVersion: "20250419~deb12u2",
		Severity: SeverityUnknown, Title: "ca-certificates - security update",
	}
	if vulns[0] != want {
		t.Fatalf("vulns[0] = %+v\nwant      %+v", vulns[0], want)
	}
	if v := vulns[2]; v.Target != "usr/local/bin/dctri" || v.VulnerabilityID != "CVE-2026-97044" ||
		v.Severity != SeverityCritical || v.PrimaryURL != "https://avd.aquasec.com/nvd/cve-2026-97044" {
		t.Fatalf("vulns[2] = %+v", v)
	}
	var sevs []Severity
	for _, v := range vulns {
		sevs = append(sevs, v.Severity)
	}
	if !reflect.DeepEqual(sevs, []Severity{"UNKNOWN", "UNKNOWN", "CRITICAL", "HIGH", "MEDIUM", "LOW"}) {
		t.Fatalf("severities = %v", sevs)
	}
}

func TestParseReport_Empty(t *testing.T) {
	r, err := parseReport(readFixture(t, "report-empty.json"))
	if err != nil {
		t.Fatal(err)
	}
	if vulns, _ := r.vulnerabilities("s"); len(vulns) != 0 {
		t.Fatalf("got %d vulns, want 0", len(vulns))
	}
}

func TestParseReport_Invalid(t *testing.T) {
	if _, err := parseReport([]byte("not json")); err == nil || !strings.HasPrefix(err.Error(), "could not read Trivy report: ") {
		t.Fatalf("err = %v", err)
	}
}

func TestParseVersion(t *testing.T) {
	info, err := parseVersion(readFixture(t, "version.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := DBInfo{TrivyVersion: "0.77.0", Present: true, Version: 2,
		UpdatedAt: time.Date(2026, 12, 12, 1, 13, 3, 771656443, time.UTC)}
	if info != want {
		t.Fatalf("DBInfo = %+v, want %+v", info, want)
	}

	info, err = parseVersion(readFixture(t, "version-nodb.json"))
	if err != nil || info != (DBInfo{TrivyVersion: "0.77.0"}) {
		t.Fatalf("no-DB DBInfo = %+v, %v", info, err)
	}
}

func TestNormalizeSeverity(t *testing.T) {
	for in, want := range map[string]Severity{
		"CRITICAL": SeverityCritical, "high": SeverityHigh, " Medium ": SeverityMedium,
		"LOW": SeverityLow, "UNKNOWN": SeverityUnknown,
	} {
		if got, ok := normalizeSeverity(in); got != want || !ok {
			t.Errorf("normalizeSeverity(%q) = %s, %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "NEGLIGIBLE", "SEVERE"} {
		if got, ok := normalizeSeverity(in); got != SeverityUnknown || ok {
			t.Errorf("normalizeSeverity(%q) = %s, %v; want UNKNOWN, false", in, got, ok)
		}
	}
}

func TestTrivyError(t *testing.T) {
	got := trivyError(string(readFixture(t, "stderr-fatal.txt")))
	if !strings.HasPrefix(got, "run error: image scan error: ") {
		t.Fatalf("prefix not stripped: %q", got)
	}
	if !strings.Contains(got, "No such image") || !strings.Contains(got, "\n\t* docker error:") {
		t.Fatalf("continuation lines dropped: %q", got)
	}

	noisy := "2026-12-12T05:17:24Z\tINFO\tNeed to update DB\n" +
		"2026-12-12T05:17:25Z\tFATAL\tFatal error\tinit error: DB error: failed to download vulnerability DB\n"
	if got := trivyError(noisy); got != "init error: DB error: failed to download vulnerability DB" {
		t.Fatalf("got %q", got)
	}

	// Without --quiet Trivy logs its progress too; that is no error message.
	chatty := "2026-12-12T05:17:24Z\tINFO\tscanning\n2026-12-12T05:17:24Z\tWARN\tslow\npanic: oops\n"
	if got := trivyError(chatty); got != "panic: oops" {
		t.Fatalf("progress kept: got %q", got)
	}

	if got := trivyError("  just some output\n"); got != "just some output" {
		t.Fatalf("no FATAL: got %q", got)
	}

	long := strings.Repeat("é", 5000) // 10 000 bytes, 2 bytes per rune
	if got := trivyError(long); len(got) > errMax+len("…") || !strings.HasPrefix(got, "…") || !strings.HasSuffix(got, "é") {
		t.Fatalf("tail not capped: %d bytes", len(got))
	}
	if got := trivyError("x\tFATAL\t" + long); len(got) > errMax+len("…") || !strings.HasPrefix(got, "é") || !strings.HasSuffix(got, "…") {
		t.Fatalf("FATAL message not capped: %d bytes", len(got))
	}
}

func TestTailBuffer(t *testing.T) {
	b := &tailBuffer{max: 5}
	for _, s := range []string{"abc", "defg", "h"} {
		if n, err := b.Write([]byte(s)); n != len(s) || err != nil {
			t.Fatal(n, err)
		}
	}
	if b.String() != "defgh" {
		t.Fatalf("tail = %q", b.String())
	}
}

// fakeTrivy writes a shell script that records its arguments and
// environment into the cache dir and answers like trivy. failOn is the first
// argument (or "--download-db-only") that should fail with a FATAL line.
func fakeTrivy(t *testing.T, failOn string) (runner *TrivyRunner, cacheDir string) {
	t.Helper()
	dir := t.TempDir()
	cacheDir = filepath.Join(dir, "cache")
	if err := os.Mkdir(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	version, _ := filepath.Abs("testdata/version.json")
	report, _ := filepath.Abs("testdata/report-dctri.json")
	script := `#!/bin/sh
printf '%s\n' "$@" > "$TRIVY_CACHE_DIR/args"
env | sort > "$TRIVY_CACHE_DIR/env"
case " $* " in *" ` + failOn + ` "*)
  printf '2026-12-12T05:17:24Z\tFATAL\tFatal error\tboom: %s\n\tdetail line\n' "$1" >&2; exit 1;;
esac
case "$1" in
  version) cat '` + version + `';;
  image) case " $* " in *" --download-db-only "*) ;; *) cat '` + report + `';; esac;;
esac
`
	bin := filepath.Join(dir, "trivy")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return &TrivyRunner{Bin: bin, CacheDir: cacheDir}, cacheDir
}

func recorded(t *testing.T, cacheDir, name string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(cacheDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func TestTrivyRunner_Scan(t *testing.T) {
	t.Setenv("DCTRI_SECRET_FOR_TEST", "leak")
	r, cache := fakeTrivy(t, "never")
	report, err := r.Scan(context.Background(), "/var/run/docker.sock", "nginx:1.27", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if report.Metadata.ImageID == "" || len(report.Results) != 3 {
		t.Fatalf("report = %+v", report.Metadata)
	}
	wantArgs := []string{"image", "--format", "json", "--image-src", "docker", "--scanners", "vuln",
		"--skip-db-update", "--no-progress", "--skip-version-check", "nginx:1.27"}
	if args := recorded(t, cache, "args"); !reflect.DeepEqual(args, wantArgs) {
		t.Fatalf("args = %q\nwant   %q", args, wantArgs)
	}
	env := recorded(t, cache, "env")
	for _, want := range []string{"DOCKER_HOST=unix:///var/run/docker.sock", "TRIVY_CACHE_DIR=" + cache, "HOME=" + os.TempDir()} {
		if !slices.Contains(env, want) {
			t.Errorf("env lacks %s: %q", want, env)
		}
	}
	for _, kv := range env {
		if strings.HasPrefix(kv, "DCTRI_") {
			t.Errorf("dctri's environment leaked into trivy: %s", kv)
		}
	}
}

func TestTrivyRunner_DBInfoAndUpdate(t *testing.T) {
	r, cache := fakeTrivy(t, "never")
	ctx := context.Background()
	info, err := r.DBInfo(ctx)
	if err != nil || !info.Present || info.TrivyVersion != "0.77.0" {
		t.Fatalf("DBInfo = %+v, %v", info, err)
	}
	if args := recorded(t, cache, "args"); !reflect.DeepEqual(args, []string{"version", "--format", "json"}) {
		t.Fatalf("version args = %q", args)
	}
	if err := r.UpdateDB(ctx, io.Discard); err != nil {
		t.Fatal(err)
	}
	if args := recorded(t, cache, "args"); !reflect.DeepEqual(args, []string{"image", "--download-db-only", "--no-progress", "--skip-version-check"}) {
		t.Fatalf("update args = %q", args)
	}
	for _, kv := range recorded(t, cache, "env") {
		if strings.HasPrefix(kv, "DOCKER_HOST=") {
			t.Errorf("UpdateDB set %s", kv)
		}
	}
}

func TestTrivyRunner_Failure_ReturnsFatalMessage(t *testing.T) {
	r, _ := fakeTrivy(t, "--download-db-only")
	err := r.UpdateDB(context.Background(), io.Discard)
	if err == nil || err.Error() != "boom: image\n\tdetail line" {
		t.Fatalf("err = %q", err)
	}
}

func TestTrivyRunner_NotFound(t *testing.T) {
	r := &TrivyRunner{Bin: filepath.Join(t.TempDir(), "no-trivy")}
	if _, err := r.DBInfo(context.Background()); err == nil || err.Error() != "trivy not found on PATH" {
		t.Fatalf("err = %v", err)
	}
}

func TestTrivyRunner_Cancelled_ReturnsContextError(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "trivy")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec sleep 10\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := (&TrivyRunner{Bin: bin}).DBInfo(ctx)
	if err != context.DeadlineExceeded || time.Since(start) > 5*time.Second {
		t.Fatalf("err = %v after %s", err, time.Since(start))
	}
}
