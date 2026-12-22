// Package selfid finds the container dctri itself runs in, so the
// Containers page can mark it and the API can refuse to stop or remove it
// (story 019).
package selfid

import (
	"bufio"
	"io"
	"regexp"
	"strings"
)

// containerPath matches the per-container directory Docker
// (".../containers/<id>/") and Podman (".../overlay-containers/<id>/") bind
// /etc/hostname, /etc/hosts and /etc/resolv.conf from.
var containerPath = regexp.MustCompile(`/(?:overlay-)?containers/([0-9a-f]{64})/`)

// boundFiles are the mount points whose source names the container.
var boundFiles = map[string]bool{"/etc/hostname": true, "/etc/hosts": true, "/etc/resolv.conf": true}

// Detect returns dctri's container ID, a full 64-character ID or a 12+
// character prefix of one, or "" when it can't tell (not in a container, or
// a setup it doesn't recognise). In order it uses:
//
//  1. override (DCTRI_CONTAINER_ID), when set;
//  2. the container directory behind /etc/hostname, /etc/hosts or
//     /etc/resolv.conf in mountinfo (/proc/self/mountinfo; nil to skip);
//  3. hostname, when it looks like a short container ID (both engines
//     default the hostname to the first 12 characters of the ID).
func Detect(override string, mountinfo io.Reader, hostname string) string {
	if id := strings.ToLower(strings.TrimSpace(override)); id != "" {
		return id
	}
	if mountinfo != nil {
		if id := fromMountinfo(mountinfo); id != "" {
			return id
		}
	}
	if IsID(hostname) {
		return hostname
	}
	return ""
}

// IsID reports whether s is 12 to 64 lowercase hex characters: a container
// ID or a prefix of one long enough to be unambiguous in practice.
func IsID(s string) bool {
	if len(s) < 12 || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

// Matches reports whether container id is dctri's own container. self is
// what Detect returned; "" matches nothing.
func Matches(self, id string) bool {
	return self != "" && strings.HasPrefix(id, self)
}

// fromMountinfo reads lines of the form
//
//	36 35 98:0 <root> <mount point> <options> ... - <fs> <source> <super options>
//
// and returns the ID in the root of the first bound file it recognises.
func fromMountinfo(r io.Reader) string {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 5 || !boundFiles[f[4]] {
			continue
		}
		if m := containerPath.FindStringSubmatch(f[3]); m != nil {
			return m[1]
		}
	}
	return ""
}
