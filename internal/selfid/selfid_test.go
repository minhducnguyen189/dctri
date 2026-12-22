package selfid

import (
	"os"
	"strings"
	"testing"
)

const (
	dockerID = "a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90"
	podmanID = "0f9e8d7c6b5a49382716051f2e3d4c5b6a7980f1e2d3c4b5a69788f0e1d2c3b4"
)

func open(t *testing.T, name string) *os.File {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestDetect_OverrideWins(t *testing.T) {
	if got := Detect(" ABCDEF123456 ", open(t, "mountinfo-docker.txt"), "0123456789ab"); got != "abcdef123456" {
		t.Fatalf("Detect = %q, want the override, lowercased and trimmed", got)
	}
}

func TestDetect_DockerMountinfo(t *testing.T) {
	if got := Detect("", open(t, "mountinfo-docker.txt"), "custom-name"); got != dockerID {
		t.Fatalf("Detect = %q, want %q (not the overlay2 layer id)", got, dockerID)
	}
}

func TestDetect_PodmanMountinfo(t *testing.T) {
	if got := Detect("", open(t, "mountinfo-podman.txt"), "custom-name"); got != podmanID {
		t.Fatalf("Detect = %q, want %q", got, podmanID)
	}
}

func TestDetect_HostnameFallback(t *testing.T) {
	mi := strings.NewReader("1 0 8:1 / / rw - ext4 /dev/sda1 rw\n")
	if got := Detect("", mi, "a1b2c3d4e5f6"); got != "a1b2c3d4e5f6" {
		t.Fatalf("Detect = %q, want the hostname", got)
	}
	if got := Detect("", nil, "a1b2c3d4e5f6"); got != "a1b2c3d4e5f6" {
		t.Fatalf("Detect without mountinfo = %q, want the hostname", got)
	}
}

func TestDetect_NothingFound(t *testing.T) {
	for _, h := range []string{"", "my-laptop", "a1b2c3", "A1B2C3D4E5F6"} {
		if got := Detect("", strings.NewReader(""), h); got != "" {
			t.Errorf("Detect(hostname %q) = %q, want \"\"", h, got)
		}
	}
}

func TestMatches(t *testing.T) {
	cases := []struct {
		self, id string
		want     bool
	}{
		{dockerID, dockerID, true},
		{dockerID[:12], dockerID, true},
		{dockerID[:12], podmanID, false},
		{"", dockerID, false},
	}
	for _, c := range cases {
		if got := Matches(c.self, c.id); got != c.want {
			t.Errorf("Matches(%q, %q) = %v, want %v", c.self, c.id, got, c.want)
		}
	}
}
