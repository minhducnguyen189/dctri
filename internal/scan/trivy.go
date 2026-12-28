package scan

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Runner runs the Trivy CLI. Every error's text is the message stored on a
// failed job. Tests use a fake.
type Runner interface {
	// DBInfo reports the Trivy version and the cached vulnerability DB.
	DBInfo(ctx context.Context) (DBInfo, error)
	// UpdateDB downloads the vulnerability DB. Trivy's output goes to log.
	UpdateDB(ctx context.Context, log io.Writer) error
	// Scan scans a local image through the engine socket, never a registry.
	// Trivy's log output goes to log as it is printed.
	Scan(ctx context.Context, socket, ref string, log io.Writer) (Report, error)
}

// DBInfo describes the Trivy binary and its vulnerability DB.
type DBInfo struct {
	TrivyVersion string    // "0.77.0"
	Present      bool      // false: no DB downloaded yet
	Version      int       // DB schema version, e.g. 2
	UpdatedAt    time.Time // when the DB was built
}

// Report is the part of Trivy's JSON report dctri stores.
type Report struct {
	Metadata struct {
		ImageID string
	}
	Results []struct {
		Target          string
		Vulnerabilities []struct {
			VulnerabilityID  string
			PkgName          string
			InstalledVersion string
			FixedVersion     string
			Severity         string
			Title            string
			PrimaryURL       string
		}
	}
}

// TrivyRunner runs the trivy binary.
type TrivyRunner struct {
	Bin      string // name on PATH or a path; "" means "trivy"
	CacheDir string // TRIVY_CACHE_DIR: the DB and the scan cache
}

// stderrMax bounds the stderr kept per command (the tail is kept).
const stderrMax = 64 << 10

// errMax bounds a stored error message.
const errMax = 4 << 10

func (r *TrivyRunner) DBInfo(ctx context.Context) (DBInfo, error) {
	out, err := r.run(ctx, nil, io.Discard, "version", "--format", "json")
	if err != nil {
		return DBInfo{}, err
	}
	return parseVersion(out)
}

func (r *TrivyRunner) UpdateDB(ctx context.Context, log io.Writer) error {
	_, err := r.run(ctx, nil, log, "image", "--download-db-only", "--no-progress", "--skip-version-check")
	return err
}

func (r *TrivyRunner) Scan(ctx context.Context, socket, ref string, log io.Writer) (Report, error) {
	out, err := r.run(ctx, []string{"DOCKER_HOST=unix://" + socket}, log,
		"image", "--format", "json", "--image-src", "docker", "--scanners", "vuln",
		"--skip-db-update", "--no-progress", "--skip-version-check", ref)
	if err != nil {
		return Report{}, err
	}
	return parseReport(out)
}

// run executes trivy with an environment built from scratch: PATH, HOME,
// TRIVY_CACHE_DIR and extra. Nothing else from dctri's environment leaks in.
// Its stderr is copied to log while it runs.
func (r *TrivyRunner) run(ctx context.Context, extra []string, log io.Writer, args ...string) ([]byte, error) {
	bin := r.Bin
	if bin == "" {
		bin = "trivy"
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return nil, errors.New("trivy not found on PATH")
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = append([]string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.TempDir(),
		"TRIVY_CACHE_DIR=" + r.CacheDir,
	}, extra...)
	cmd.WaitDelay = 5 * time.Second // don't hang on pipes after a kill
	var stdout bytes.Buffer
	stderr := &tailBuffer{max: stderrMax}
	cmd.Stdout, cmd.Stderr = &stdout, io.MultiWriter(stderr, log)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if msg := trivyError(stderr.String()); msg != "" {
			return nil, errors.New(msg)
		}
		return nil, fmt.Errorf("trivy %s: %v", args[0], err)
	}
	return stdout.Bytes(), nil
}

func parseVersion(b []byte) (DBInfo, error) {
	var v struct {
		Version         string
		VulnerabilityDB *struct {
			Version   int
			UpdatedAt time.Time
		}
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return DBInfo{}, fmt.Errorf("could not read Trivy version: %v", err)
	}
	info := DBInfo{TrivyVersion: v.Version}
	if v.VulnerabilityDB != nil {
		info.Present, info.Version, info.UpdatedAt = true, v.VulnerabilityDB.Version, v.VulnerabilityDB.UpdatedAt.UTC()
	}
	return info, nil
}

func parseReport(b []byte) (Report, error) {
	var r Report
	if err := json.Unmarshal(b, &r); err != nil {
		return Report{}, fmt.Errorf("could not read Trivy report: %v", err)
	}
	return r, nil
}

// vulnerabilities flattens a report into rows, mapping odd severities to
// UNKNOWN. odd lists the severities it had to map.
func (r Report) vulnerabilities(scanID string) (vulns []Vulnerability, odd []string) {
	for _, res := range r.Results {
		for _, v := range res.Vulnerabilities {
			sev, ok := normalizeSeverity(v.Severity)
			if !ok {
				odd = append(odd, v.Severity)
			}
			vulns = append(vulns, Vulnerability{
				ScanID: scanID, Target: res.Target, VulnerabilityID: v.VulnerabilityID,
				PkgName: v.PkgName, InstalledVersion: v.InstalledVersion, FixedVersion: v.FixedVersion,
				Severity: sev, Title: v.Title, PrimaryURL: v.PrimaryURL,
			})
		}
	}
	return vulns, odd
}

// trivyError turns Trivy's stderr into the stored message. Trivy logs a fatal
// error as "<time>\tFATAL\tFatal error\t<message>" with details on the lines
// after it, so the message runs from the last FATAL line to the end. Without
// one, the tail of stderr without Trivy's progress lines is used.
func trivyError(stderr string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		first, ok := cutFatalPrefix(lines[i])
		if !ok {
			continue
		}
		msg := strings.TrimSpace(strings.Join(append([]string{first}, lines[i+1:]...), "\n"))
		return truncateHead(msg, errMax)
	}
	lines = slices.DeleteFunc(lines, func(l string) bool {
		return strings.Contains(l, "\tINFO\t") || strings.Contains(l, "\tWARN\t")
	})
	return truncateTail(strings.TrimSpace(strings.Join(lines, "\n")), errMax)
}

func cutFatalPrefix(line string) (string, bool) {
	_, rest, ok := strings.Cut(line, "\tFATAL\t")
	if !ok {
		return "", false
	}
	if after, ok := strings.CutPrefix(rest, "Fatal error\t"); ok {
		rest = after
	}
	return rest, true
}

// truncateHead keeps the first max bytes of s, on a rune boundary.
func truncateHead(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

// truncateTail keeps the last max bytes of s, on a rune boundary.
func truncateTail(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := len(s) - max
	for cut < len(s) && !utf8.RuneStart(s[cut]) {
		cut++
	}
	return "…" + s[cut:]
}

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	max int
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - t.max; over > 0 {
		t.buf = append(t.buf[:0], t.buf[over:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string { return string(t.buf) }
