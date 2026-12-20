package registry

import "context"

// Result is one image reference's tag list, classified (story 016).
type Result struct {
	Repo    Repo
	Current string // the reference's tag
	List    List
	Groups  Groups
}

// Service resolves an image reference, reads its tags through the cache and
// classifies them.
type Service struct {
	Cache *Cache
}

// New returns the production service: a Client behind a one-hour Cache.
func New(userAgent string) *Service {
	return &Service{Cache: &Cache{Fetch: NewClient(userAgent)}}
}

// Tags returns ref's classified tags. ErrInvalidRef and *UnsupportedError
// come from Resolve (no request is made); registry failures are *Error.
func (s *Service) Tags(ctx context.Context, ref string, refresh bool) (Result, error) {
	repo, tag, err := Resolve(ref)
	if err != nil {
		return Result{}, err
	}
	l, err := s.Cache.Tags(ctx, repo, refresh)
	if err != nil {
		return Result{Repo: repo, Current: tag}, err
	}
	return Result{Repo: repo, Current: tag, List: l, Groups: Classify(tag, l.Tags)}, nil
}
