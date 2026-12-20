package registry

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/minhducnguyen189/dctri/internal/natural"
)

// Version is a parsed version-like tag: "1.25.3", "v2.1", "15.4-alpine".
type Version struct {
	V      bool   // "v" prefix
	Parts  []int  // 1–4 numbers
	Suffix string // after the "-" that follows the numbers; "" if none
}

var versionPattern = regexp.MustCompile(`^(v?)(\d+(?:\.\d+){0,3})(?:-([A-Za-z0-9][A-Za-z0-9._-]*))?$`)

// ParseVersion parses a version-like tag. "latest", "18beta1" and
// "1.2.3.4.5" are not versions.
func ParseVersion(tag string) (Version, bool) {
	m := versionPattern.FindStringSubmatch(tag)
	if m == nil {
		return Version{}, false
	}
	nums := strings.Split(m[2], ".")
	v := Version{V: m[1] == "v", Parts: make([]int, len(nums)), Suffix: m[3]}
	for i, n := range nums {
		x, err := strconv.Atoi(n)
		if err != nil { // out of range
			return Version{}, false
		}
		v.Parts[i] = x
	}
	return v, true
}

// Compare orders by Parts, numerically. When one is a prefix of the other,
// the one with more parts is greater ("1.27.3" > "1.27").
func (v Version) Compare(o Version) int {
	for i := 0; i < len(v.Parts) && i < len(o.Parts); i++ {
		if v.Parts[i] != o.Parts[i] {
			if v.Parts[i] < o.Parts[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(v.Parts) < len(o.Parts):
		return -1
	case len(v.Parts) > len(o.Parts):
		return 1
	}
	return 0
}

// Groups is a tag list split relative to the current tag (story 016 AC 3).
// Every slice is non-nil.
type Groups struct {
	Versioned  bool     // the current tag parsed as a version
	SameMinor  []string // newest first; only when the current tag has 3+ parts
	SameMajor  []string // newest first; only when the current tag has 2+ parts
	NewerMajor []string // newest first
	Versions   []string // only when !Versioned: the highest suffix-less version tags
	Other      []string // tags that aren't version numbers; "latest" first
}

// MaxVersions caps Groups.Versions.
const MaxVersions = 10

type parsedTag struct {
	tag string
	v   Version
}

// Classify splits tags into upgrade candidates for current. A candidate has
// the current tag's "v" prefix, number of parts and exact suffix, and is
// strictly newer. Tags that don't start with a number go to Other, except
// signature and attestation tags ("sha256-….sig"), which are dropped.
func Classify(current string, tags []string) Groups {
	g := Groups{SameMinor: []string{}, SameMajor: []string{}, NewerMajor: []string{}, Versions: []string{}, Other: []string{}}
	var versions []parsedTag
	for _, t := range tags {
		if t == current || isArtifactTag(t) {
			continue
		}
		if v, ok := ParseVersion(t); ok {
			versions = append(versions, parsedTag{t, v})
		} else if !startsWithNumber(t) {
			g.Other = append(g.Other, t)
		}
	}
	slices.SortFunc(g.Other, func(a, b string) int {
		switch {
		case a == b:
			return 0
		case a == "latest":
			return -1
		case b == "latest":
			return 1
		case natural.Less(a, b):
			return -1
		case natural.Less(b, a):
			return 1
		}
		return strings.Compare(a, b)
	})
	slices.SortFunc(versions, func(a, b parsedTag) int { // newest first
		if c := b.v.Compare(a.v); c != 0 {
			return c
		}
		return strings.Compare(a.tag, b.tag)
	})

	cur, ok := ParseVersion(current)
	g.Versioned = ok
	if !ok {
		for _, p := range versions {
			if len(g.Versions) == MaxVersions {
				break
			}
			if !p.v.V && p.v.Suffix == "" {
				g.Versions = append(g.Versions, p.tag)
			}
		}
		return g
	}
	n := len(cur.Parts)
	for _, p := range versions {
		v := p.v
		if v.V != cur.V || len(v.Parts) != n || v.Suffix != cur.Suffix || v.Compare(cur) <= 0 {
			continue
		}
		switch {
		case n >= 3 && v.Parts[0] == cur.Parts[0] && v.Parts[1] == cur.Parts[1]:
			g.SameMinor = append(g.SameMinor, p.tag)
		case n >= 2 && v.Parts[0] == cur.Parts[0]:
			g.SameMajor = append(g.SameMajor, p.tag)
		default:
			g.NewerMajor = append(g.NewerMajor, p.tag)
		}
	}
	return g
}

// isArtifactTag reports cosign/OCI referrer tags: "sha256-<hex>.sig" and friends.
func isArtifactTag(t string) bool {
	return strings.HasPrefix(t, "sha256-") ||
		strings.HasSuffix(t, ".sig") || strings.HasSuffix(t, ".att") || strings.HasSuffix(t, ".sbom")
}

func startsWithNumber(t string) bool {
	t = strings.TrimPrefix(t, "v")
	return t != "" && t[0] >= '0' && t[0] <= '9'
}
