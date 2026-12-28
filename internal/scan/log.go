package scan

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// logMax bounds a scan's log; the end is kept.
const logMax = 64 << 10

// logCut starts a log whose beginning was dropped.
const logCut = "… earlier output dropped\n"

// liveLog is the console log of the scan the worker ran last: dctri's steps
// and what Trivy prints, while it prints it.
type liveLog struct {
	id string // the scan

	mu  sync.Mutex
	buf tailBuffer
	cut bool
}

func newLiveLog(id string) *liveLog { return &liveLog{id: id, buf: tailBuffer{max: logMax}} }

func (l *liveLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.buf.buf)+len(p) > logMax {
		l.cut = true
	}
	return l.buf.Write(p)
}

// step adds a line of dctri's own, in Trivy's log format.
func (l *liveLog) step(at time.Time, level, msg string) {
	fmt.Fprintf(l, "%s\t%s\t[dctri] %s\n", at.Local().Format(time.RFC3339), level, msg)
}

// String returns the log so far, starting at a whole line.
func (l *liveLog) String() string {
	l.mu.Lock()
	s, cut := l.buf.String(), l.cut
	l.mu.Unlock()
	if cut {
		if _, rest, ok := strings.Cut(s, "\n"); ok {
			s = rest
		}
		s = logCut + s
	}
	return strings.ToValidUTF8(s, "\uFFFD")
}
