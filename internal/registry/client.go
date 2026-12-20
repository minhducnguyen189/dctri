package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Code classifies a registry failure; the API returns it as "code".
type Code string

const (
	CodeRateLimited  Code = "rate_limited" // 429
	CodeNotFound     Code = "not_found"    // 404
	CodeUnauthorized Code = "unauthorized" // 401/403 after the anonymous token
	CodeUnreachable  Code = "unreachable"  // DNS, TLS, connect, timeout
	CodeBadResponse  Code = "bad_response" // other status, bad JSON, bad challenge, body too large
)

// Error is a registry failure.
type Error struct {
	Code       Code
	Status     int           // HTTP status; 0 if there was none
	RetryAfter time.Duration // from Retry-After on 429; 0 if absent
	Err        error         // underlying cause, for logs
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("registry %s (status %d): %v", e.Code, e.Status, e.Err)
	}
	return fmt.Sprintf("registry %s (status %d)", e.Code, e.Status)
}

func (e *Error) Unwrap() error { return e.Err }

// Client lists tags with the OCI distribution API.
type Client struct {
	HTTP      *http.Client
	AuthHosts []string      // token realm hosts (host[:port]) the client may call
	MaxTags   int           // tags read before the list is truncated (registries page differently)
	MaxPages  int           // guard against endless paging; also truncates
	Timeout   time.Duration // for a whole Tags call, token and every page included; 0 = none
	UserAgent string
}

const (
	// PageSize is the n= of each tags/list request.
	PageSize = 1000
	// maxBody caps every response body the client reads.
	maxBody = 8 << 20
)

// NewClient returns the production client: 15 s per request and 30 s for a
// whole listing, redirects only within the same host, and the Docker Hub,
// ghcr.io and quay.io token hosts.
func NewClient(userAgent string) *Client {
	return &Client{
		HTTP: &http.Client{
			Timeout: 15 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 || req.URL.Host != via[0].URL.Host {
					return http.ErrUseLastResponse
				}
				return nil
			},
		},
		AuthHosts: authHosts,
		MaxTags:   20_000,
		MaxPages:  250, // quay.io serves 100 tags a page, Docker Hub and ghcr.io up to 1000
		Timeout:   30 * time.Second,
		UserAgent: userAgent,
	}
}

// Tags returns every tag of repo in registry order. truncated is true when
// MaxTags tags (or MaxPages pages) were read and the registry still had more. The first request
// is anonymous; on 401 the client reads the Bearer challenge, fetches an
// anonymous pull token from the realm and retries. Pages follow the Link
// header (same host only). Failures are *Error.
func (c *Client) Tags(ctx context.Context, repo Repo) ([]string, bool, error) {
	if c.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Timeout)
		defer cancel()
	}
	base, err := url.Parse(repo.API)
	if err != nil {
		return nil, false, &Error{Code: CodeBadResponse, Err: err}
	}
	next := base.JoinPath("v2", repo.Path, "tags", "list")
	next.RawQuery = "n=" + strconv.Itoa(PageSize)
	token := ""
	tags := []string{}
	for page := 0; next != nil; page++ {
		if page == c.MaxPages || (c.MaxTags > 0 && len(tags) >= c.MaxTags) {
			return tags, true, nil
		}
		resp, err := c.get(ctx, next.String(), token)
		if err != nil {
			return nil, false, err
		}
		if resp.StatusCode == http.StatusUnauthorized && token == "" {
			challenge := resp.Header.Get("WWW-Authenticate")
			drain(resp)
			if token, err = c.token(ctx, challenge, repo); err != nil {
				return nil, false, err
			}
			if resp, err = c.get(ctx, next.String(), token); err != nil {
				return nil, false, err
			}
		}
		if err := statusError(resp); err != nil {
			drain(resp)
			return nil, false, err
		}
		var body struct {
			Tags []string `json:"tags"` // may be null
		}
		err = readJSON(resp, &body)
		if err != nil {
			return nil, false, err
		}
		tags = append(tags, body.Tags...)
		next = nextPage(next, resp.Header.Get("Link"))
	}
	return tags, false, nil
}

func (c *Client) get(ctx context.Context, u, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, &Error{Code: CodeBadResponse, Err: err}
	}
	req.Header.Set("Accept", "application/json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, &Error{Code: CodeUnreachable, Err: err}
	}
	return resp, nil
}

// token fetches an anonymous pull token for repo from the challenge's realm.
func (c *Client) token(ctx context.Context, challenge string, repo Repo) (string, error) {
	params, ok := parseBearer(challenge)
	if !ok {
		return "", &Error{Code: CodeBadResponse, Status: http.StatusUnauthorized, Err: fmt.Errorf("bad challenge %q", challenge)}
	}
	realm, err := url.Parse(params["realm"])
	if err != nil || realm.Scheme != "https" || !slices.Contains(c.AuthHosts, realm.Host) {
		return "", &Error{Code: CodeBadResponse, Status: http.StatusUnauthorized, Err: fmt.Errorf("token realm %q not allowed", params["realm"])}
	}
	q := realm.Query()
	if s := params["service"]; s != "" {
		q.Set("service", s)
	}
	scope := params["scope"]
	if scope == "" {
		scope = "repository:" + repo.Path + ":pull"
	}
	q.Set("scope", scope)
	realm.RawQuery = q.Encode()
	resp, err := c.get(ctx, realm.String(), "")
	if err != nil {
		return "", err
	}
	if err := statusError(resp); err != nil {
		drain(resp)
		return "", err
	}
	var body struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := readJSON(resp, &body); err != nil {
		return "", err
	}
	if body.Token == "" {
		body.Token = body.AccessToken
	}
	if body.Token == "" {
		return "", &Error{Code: CodeBadResponse, Status: resp.StatusCode, Err: errors.New("token response without a token")}
	}
	return body.Token, nil
}

// parseBearer parses `Bearer realm="…",service="…",scope="…"`.
func parseBearer(h string) (map[string]string, bool) {
	scheme, rest, ok := strings.Cut(strings.TrimSpace(h), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return nil, false
	}
	params := map[string]string{}
	for rest = strings.TrimSpace(rest); rest != ""; {
		key, after, ok := strings.Cut(rest, "=")
		if !ok {
			return nil, false
		}
		key = strings.ToLower(strings.TrimSpace(key))
		var val string
		if strings.HasPrefix(after, `"`) {
			end := strings.Index(after[1:], `"`)
			if end < 0 {
				return nil, false
			}
			val, rest = after[1:end+1], after[end+2:]
		} else {
			val, rest, _ = strings.Cut(after, ",")
			rest = "," + rest
		}
		params[key] = val
		rest = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), ","))
	}
	return params, params["realm"] != ""
}

// statusError maps a non-200 response to *Error; nil for 200.
func statusError(resp *http.Response) error {
	switch s := resp.StatusCode; {
	case s == http.StatusOK:
		return nil
	case s == http.StatusTooManyRequests:
		return &Error{Code: CodeRateLimited, Status: s, RetryAfter: retryAfter(resp.Header.Get("Retry-After"), time.Now())}
	case s == http.StatusNotFound:
		return &Error{Code: CodeNotFound, Status: s}
	case s == http.StatusUnauthorized || s == http.StatusForbidden:
		return &Error{Code: CodeUnauthorized, Status: s}
	default:
		return &Error{Code: CodeBadResponse, Status: s}
	}
}

// retryAfter parses Retry-After as seconds or an HTTP date; 0 if absent or bad.
func retryAfter(v string, now time.Time) time.Duration {
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}

func readJSON(resp *http.Response, v any) error {
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return &Error{Code: CodeUnreachable, Status: resp.StatusCode, Err: err}
	}
	if len(b) > maxBody {
		return &Error{Code: CodeBadResponse, Status: resp.StatusCode, Err: errors.New("response body too large")}
	}
	if err := json.Unmarshal(b, v); err != nil {
		return &Error{Code: CodeBadResponse, Status: resp.StatusCode, Err: err}
	}
	return nil
}

func drain(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
}

// nextPage returns the rel="next" target of a Link header, resolved against
// cur, or nil when there is none or it points at another host.
func nextPage(cur *url.URL, link string) *url.URL {
	for _, part := range strings.Split(link, ",") {
		target, params, ok := strings.Cut(part, ";")
		if !ok || !strings.Contains(strings.ReplaceAll(params, " ", ""), `rel="next"`) {
			continue
		}
		target = strings.TrimSpace(target)
		if !strings.HasPrefix(target, "<") || !strings.HasSuffix(target, ">") {
			return nil
		}
		u, err := cur.Parse(target[1 : len(target)-1])
		if err != nil || u.Host != cur.Host || u.Scheme != cur.Scheme {
			return nil
		}
		return u
	}
	return nil
}
