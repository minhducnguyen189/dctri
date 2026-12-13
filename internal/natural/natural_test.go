package natural

import "testing"

func TestLess(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"nginx:1.9", "nginx:1.10", true},
		{"nginx:1.10", "nginx:1.9", false},
		{"Alpine:3", "busybox:1", true},
		{"nginx:latest", "nginx:1", false},
		{"a:01", "a:1", false},
		{"a", "a:1", true},
		{"CVE-2024-999", "CVE-2024-10000", true},
		{"CVE-2024-10000", "CVE-2024-999", false},
		{"CVE-2023-50000", "CVE-2024-1", true},
		{"CVE-2024-1", "GHSA-2x5j-vhc8-9cwm", true},
		{"GHSA-2x5j-vhc8-9cwm", "CVE-2024-1", false},
	}
	for _, c := range cases {
		if got := Less(c.a, c.b); got != c.want {
			t.Errorf("Less(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
