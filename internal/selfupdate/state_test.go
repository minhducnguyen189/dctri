package selfupdate

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestStore(t *testing.T) {
	s := NewStore(t.TempDir())
	if _, err := s.Load(); !errors.Is(err, ErrNoState) {
		t.Fatalf("err = %v, want ErrNoState", err)
	}
	if err := s.Save(State{ID: "x", Step: StepPulling}); err != nil {
		t.Fatal(err)
	}
	if st, err := s.Load(); err != nil || st.ID != "x" || st.Format != 1 {
		t.Errorf("st = %+v, err = %v", st, err)
	}
	if fi, err := os.Stat(s.file()); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, err = %v", fi.Mode(), err)
	}
	if left, _ := filepath.Glob(filepath.Join(s.Dir, "*.tmp")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	for _, bad := range []string{`{"format":1,"id"`, `{"format":2}`, ``} {
		if err := os.WriteFile(s.file(), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Load(); err == nil || errors.Is(err, ErrNoState) {
			t.Errorf("%q: err = %v, want a read error", bad, err)
		}
	}
}
