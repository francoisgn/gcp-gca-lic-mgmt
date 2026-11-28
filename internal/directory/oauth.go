package directory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// OAuth2Options describes the client-credentials grant (RFC 6749, section
// 4.4) protecting the directory. The token is requested on first use, kept
// until ExpiryMargin before its expiry, and requested again after a 401 of
// the directory.
type OAuth2Options struct {
	TokenURL     string            // empty = no token request: the static API key is the bearer token
	ClientID     string            // public identifier of the portal at the token endpoint
	ClientSecret string            // from Secret Manager
	Scopes       []string          // optional, sent space-separated
	Params       map[string]string // optional extra form parameters (audience, resource...)
	AuthStyle    string            // header (HTTP Basic, default) | body (client_id / client_secret in the form)
	ExpiryMargin time.Duration     // renew this long before the expiry (default 60s)
	Timeout      time.Duration     // of one token request (default 10s)
	// DefaultLifetime applies when the token answer has no expires_in
	// (default 5m).
	DefaultLifetime time.Duration
}

// TokenError is a non-2xx answer of the token endpoint. It carries the HTTP
// status and the OAuth2 error code ("invalid_client"), never the answer body.
type TokenError struct {
	Code   int
	Reason string
}

func (e *TokenError) Error() string {
	if e.Reason == "" {
		return fmt.Sprintf("HTTP %d", e.Code)
	}
	return fmt.Sprintf("HTTP %d (%s)", e.Code, e.Reason)
}

// StatusCode feeds the technical KPIs. A 404 of the token endpoint is a wrong
// URL, not an unknown account: it is not reported as an HTTP status (0), so
// that it is never counted as an answer of the directory.
func (e *TokenError) StatusCode() int {
	if e.Code == http.StatusNotFound {
		return 0
	}
	return e.Code
}

// tokenSource caches the access token. Concurrent callers share one token
// request: the first one starts it, the others wait for its result.
type tokenSource struct {
	opts OAuth2Options
	http *http.Client
	now  func() time.Time

	mu       sync.Mutex
	token    string
	expiry   time.Time // margin already deducted
	inflight *tokenCall
}

type tokenCall struct {
	done  chan struct{}
	token string
	err   error
}

func newTokenSource(opts OAuth2Options) *tokenSource {
	if opts.ExpiryMargin <= 0 {
		opts.ExpiryMargin = time.Minute
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 10 * time.Second
	}
	if opts.DefaultLifetime <= 0 {
		opts.DefaultLifetime = 5 * time.Minute
	}
	return &tokenSource{
		opts: opts,
		now:  time.Now,
		// The credentials are never replayed to another location.
		http: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

// Token returns a valid access token, requesting one when needed. Failures
// are *UnavailableError: the directory cannot be asked, which says nothing
// about the account.
func (s *tokenSource) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	if s.token != "" && s.now().Before(s.expiry) {
		t := s.token
		s.mu.Unlock()
		return t, nil
	}
	call := s.inflight
	if call == nil {
		call = &tokenCall{done: make(chan struct{})}
		s.inflight = call
		// Detached from the first caller: its cancellation must not fail
		// the callers waiting for the same request.
		go s.refresh(context.WithoutCancel(ctx), call)
	}
	s.mu.Unlock()
	select {
	case <-call.done:
		return call.token, call.err
	case <-ctx.Done():
		return "", &UnavailableError{Op: "token request", Err: ctx.Err()}
	}
}

// invalidate forgets the token if it is still the one the caller used (a
// concurrent caller may already have replaced it).
func (s *tokenSource) invalidate(used string) {
	s.mu.Lock()
	if s.token == used {
		s.token = ""
	}
	s.mu.Unlock()
}

func (s *tokenSource) refresh(ctx context.Context, call *tokenCall) {
	ctx, cancel := context.WithTimeout(ctx, s.opts.Timeout)
	defer cancel()
	token, lifetime, err := s.request(ctx)
	s.mu.Lock()
	if err == nil {
		s.token, s.expiry = token, s.now().Add(lifetime-s.opts.ExpiryMargin)
		call.token = token
	} else {
		s.token = ""
		call.err = &UnavailableError{Op: "token request", Err: err}
	}
	s.inflight = nil
	s.mu.Unlock()
	close(call.done)
}

// request performs the client-credentials grant. Errors never contain the
// credentials nor the answer body (only the HTTP status and the OAuth2 error
// code).
func (s *tokenSource) request(ctx context.Context) (string, time.Duration, error) {
	form := url.Values{}
	for k, v := range s.opts.Params {
		form.Set(k, v)
	}
	form.Set("grant_type", "client_credentials")
	if len(s.opts.Scopes) > 0 {
		form.Set("scope", strings.Join(s.opts.Scopes, " "))
	}
	if s.opts.AuthStyle == "body" {
		form.Set("client_id", s.opts.ClientID)
		form.Set("client_secret", s.opts.ClientSecret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.opts.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, errors.New("invalid token URL")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if s.opts.AuthStyle != "body" {
		// RFC 6749, section 2.3.1: both values are form-encoded first.
		req.SetBasicAuth(url.QueryEscape(s.opts.ClientID), url.QueryEscape(s.opts.ClientSecret))
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var doc struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   any    `json:"expires_in"`
		Error       string `json:"error"`
	}
	jsonErr := json.Unmarshal(body, &doc)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", 0, &TokenError{Code: resp.StatusCode, Reason: oauthErrorCode(doc.Error)}
	}
	if jsonErr != nil || doc.AccessToken == "" {
		return "", 0, errors.New("the token endpoint answered without access_token")
	}
	lifetime := s.opts.DefaultLifetime
	switch v := doc.ExpiresIn.(type) { // a number; some servers send a string
	case float64:
		lifetime = time.Duration(v * float64(time.Second))
	case string:
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			lifetime = time.Duration(n * float64(time.Second))
		}
	}
	return doc.AccessToken, lifetime, nil
}

// oauthErrorCode keeps a well-formed OAuth2 error code ("invalid_client") and
// drops anything else an endpoint could echo.
func oauthErrorCode(code string) string {
	if code == "" || len(code) > 64 {
		return ""
	}
	for _, r := range code {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return ""
		}
	}
	return code
}
