package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func logOf(t *testing.T, q *Queue, id string) string {
	t.Helper()
	s, err := q.Log(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func inOrder(t *testing.T, log string, want ...string) {
	t.Helper()
	rest := log
	for _, w := range want {
		_, after, ok := strings.Cut(rest, w)
		if !ok {
			t.Fatalf("log lacks %q in order:\n%s", w, log)
		}
		rest = after
	}
}

func TestLog_SucceededIsStored(t *testing.T) {
	q, c, conn := newTestQueue(t)
	r := &fakeRunner{db: DBInfo{TrivyVersion: "0.77.0"}, updated: freshDB(c), report: reportFor(t, imageID("a"))}
	j := runOne(t, q, newWorker(q, r))
	// A new queue has no log in memory: this one comes from the database.
	log := logOf(t, NewQueue(&Store{DB: conn}, c.now), j.ID)
	inOrder(t, log, "\tINFO\t[dctri] Scan of nginx:1.27 started\n", "Downloading the vulnerability DB", "downloading DB\n",
		"Scanning the image", "trivy says hi\n", "Scan succeeded: 6 vulnerabilities\n")
}

func TestLog_FailedIsStoredWithItsError(t *testing.T) {
	q, c, conn := newTestQueue(t)
	j := runOne(t, q, newWorker(q, &fakeRunner{db: freshDB(c), scanErr: errors.New("no such image")}))
	inOrder(t, logOf(t, NewQueue(&Store{DB: conn}, c.now), j.ID), "trivy says hi\n", "\tERROR\t[dctri] Scan failed: no such image\n")
}

func TestLog_LiveWhileRunning_KeptOnShutdown(t *testing.T) {
	q, c, conn := newTestQueue(t)
	w := newWorker(q, &fakeRunner{db: freshDB(c), block: true})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	j := mustEnqueue(t, q, scheduleReq(imageID("a")))
	if got := logOf(t, q, j.ID); got != "" {
		t.Fatalf("queued log = %q", got)
	}
	claimed, _, err := q.store.claimNext(ctx, c.now())
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { w.runJob(ctx, claimed); close(done) }()
	waitFor(t, func() bool { return strings.Contains(logOf(t, q, j.ID), "trivy says hi") })
	cancel()
	<-done
	inOrder(t, logOf(t, NewQueue(&Store{DB: conn}, c.now), j.ID), "trivy says hi\n", "dctri stopped")
}

func TestLog_UnknownAndDeleted(t *testing.T) {
	q, c, _ := newTestQueue(t)
	j := runOne(t, q, newWorker(q, &fakeRunner{db: freshDB(c), report: reportFor(t, imageID("a"))}))
	if err := q.Delete(context.Background(), j.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Log(context.Background(), j.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Log = %v, want ErrNotFound", err)
	}
}

func TestLiveLog_KeepsTheEndInWholeLines(t *testing.T) {
	l := newLiveLog("x")
	line := strings.Repeat("é", 50) + "\n"
	for range 2 * logMax / len(line) {
		_, _ = l.Write([]byte(line))
	}
	got := l.String()
	rest, ok := strings.CutPrefix(got, logCut)
	if !ok || len(rest) > logMax || len(rest) < logMax-len(line) || strings.ReplaceAll(rest, line, "") != "" {
		t.Fatalf("log = %d bytes, starts %q", len(got), got[:80])
	}
}

func TestTrivyRunner_StreamsOutput(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "trivy")
	script := "#!/bin/sh\necho first >&2\nwhile [ ! -e " + dir + "/go ]; do sleep 0.01; done\necho '{}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	l := newLiveLog("x")
	done := make(chan error, 1)
	go func() {
		_, err := (&TrivyRunner{Bin: bin, CacheDir: dir}).Scan(ctx, "/s", "nginx:1", l)
		done <- err
	}()
	waitFor(t, func() bool { return l.String() == "first\n" }) // before trivy ends
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
