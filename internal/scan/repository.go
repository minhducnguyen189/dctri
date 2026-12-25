package scan

import (
	"strings"
	"unicode"

	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/natural"
)

// maxRepositoryLen caps a repository name, in bytes.
const maxRepositoryLen = 255

// Repository is ref without its tag: "nginx:1.27" → "nginx",
// "localhost:5000/app:1.0" → "localhost:5000/app", "" → "". The tag
// separator is the last ':' after the last '/'; a ref without one is
// returned as it is.
func Repository(ref string) string {
	i := strings.LastIndex(ref, ":")
	if i > strings.LastIndex(ref, "/") {
		return ref[:i]
	}
	return ref
}

// ValidRepository reports whether repo can name a repository (story 014):
// 1–255 bytes, no whitespace, no '@', and no ':' after the last '/', which
// would make it a tagged reference.
func ValidRepository(repo string) bool {
	if repo == "" || len(repo) > maxRepositoryLen || strings.ContainsRune(repo, '@') {
		return false
	}
	if strings.IndexFunc(repo, unicode.IsSpace) >= 0 {
		return false
	}
	return Repository(repo) == repo
}

// TagRef is the reference to scan an image under: the first of its tags in
// natural repository:tag order (the Images page's row order), or "" for an
// untagged image, which the worker then scans by its hex id.
func TagRef(tags []engine.ImageTag) string {
	best := ""
	for _, t := range tags {
		ref := t.Repository + ":" + t.Tag
		if best == "" || natural.Less(ref, best) {
			best = ref
		}
	}
	return best
}
