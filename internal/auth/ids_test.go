package auth

import (
	"strings"
	"testing"
)

func TestNewID_IsUUIDv7AndUnique(t *testing.T) {
	seen := map[string]bool{}
	prev := ""
	for range 100 {
		id, err := newID()
		if err != nil {
			t.Fatal(err)
		}
		if !ValidID(id) || id[14] != '7' || !strings.ContainsRune("89ab", rune(id[19])) {
			t.Fatalf("newID = %q, want a canonical UUIDv7", id)
		}
		if seen[id] {
			t.Fatalf("duplicate id %s", id)
		}
		if id < prev {
			t.Fatalf("ids not time-ordered: %s after %s", id, prev)
		}
		seen[id], prev = true, id
	}
}

func TestValidID(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want bool
	}{
		{"01900000-0000-7000-8000-000000000000", true},
		{"01900000000070008000000000000000", false}, // no dashes
		{"{01900000-0000-7000-8000-000000000000}", false},
		{"urn:uuid:01900000-0000-7000-8000-000000000000", false},
		{"1", false},
		{"", false},
		{"0190000z-0000-7000-8000-000000000000", false},
	} {
		if got := ValidID(tc.in); got != tc.want {
			t.Errorf("ValidID(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}
