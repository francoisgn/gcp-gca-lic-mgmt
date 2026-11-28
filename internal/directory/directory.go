// Package directory talks to the enterprise directory (ED): given an e-mail it
// returns the account status, the attachment site, the business unit and the
// role code. The role code drives the automatic approval (see policy).
//
// API contract (implemented by the real ED adapter and by the simulator):
//
//	GET {base}/v1/accounts?email=jane.doe@example.com
//	Authorization: Bearer {api key}
//	200 {"email":"jane.doe@example.com","status":"OK","site":"S01","businessUnit":"412","roleCode":"a3f09c1e"}
//	404 unknown account
//
// The same client optionally authenticates with an OAuth2 client-credentials
// token (oauth.go), resolves the role code with a second call and maps other
// answer shapes; Cached (cache.go) keeps answers for a while. All of it is off
// by default.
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
	"time"

	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/telemetry"
)

// Account is the directory view of a user.
type Account struct {
	Email        string `json:"email"`
	Status       string `json:"status"`       // OK | KO
	Site         string `json:"site"`         // site code (free text)
	BusinessUnit string `json:"businessUnit"` // business unit code (free text)
	RoleCode     string `json:"roleCode"`     // 8 hexadecimal characters
}

// Client looks accounts up.
type Client interface {
	Lookup(ctx context.Context, email string) (Account, error)
}

// ErrNotFound is returned for unknown accounts (functional KO, not an error
// of the directory itself).
var ErrNotFound = notFoundError{}

type notFoundError struct{}

func (notFoundError) Error() string  { return "account not found in the enterprise directory" }
func (notFoundError) NotFound() bool { return true }

// HTTPError is a non-2xx answer of the directory.
type HTTPError struct {
	Code int
	Body string
}

func (e *HTTPError) Error() string   { return fmt.Sprintf("directory: HTTP %d: %s", e.Code, e.Body) }
func (e *HTTPError) StatusCode() int { return e.Code }

// UnavailableError means the directory could not answer because a step around
// the person lookup failed (token endpoint, role code lookup). It never wraps
// ErrNotFound: a 404 of those steps is not an unknown account.
type UnavailableError struct {
	Op  string // "token request" | "role code lookup"
	Err error
}

func (e *UnavailableError) Error() string { return "directory: " + e.Op + ": " + e.Err.Error() }
func (e *UnavailableError) Unwrap() error { return e.Err }

// --- HTTP client ---------------------------------------------------------------

// HTTPOptions describes how to call the directory (from config/settings.yaml).
type HTTPOptions struct {
	BaseURL    string
	Path       string // "/v1/accounts" (e-mail as query parameter) or "/v1/accounts/{email}"
	EmailParam string // query parameter name when Path has no {email}
	AuthType   string // bearer | header | none
	AuthHeader string // header name when AuthType = header
	APIKey     string // from Secret Manager
	Fields     Fields // JSON field names of the answer

	// Optional extensions. The zero values keep the contract above.

	// OAuth2 is used when AuthType = oauth2. Without a token endpoint the
	// static APIKey is sent as bearer token.
	OAuth2 OAuth2Options
	// RoleCode resolves the role code with a second call (empty Path = the
	// role code is read in the person answer, field Fields.RoleCode).
	RoleCode RoleCodeOptions
	// ExistsField, when set, names a field of the person answer that must not
	// be empty: an answer without it means "not found" (directories answering
	// 200 with an empty result instead of 404).
	ExistsField string
	// StatusOKValues, when set, lists the raw status values (case-insensitive)
	// meaning an active account: the status becomes OK for these, KO otherwise.
	StatusOKValues []string
}

// RoleCodeOptions describes the optional second call resolving the role code
// from a key found in the person answer (a position, a cost centre...).
type RoleCodeOptions struct {
	BaseURL  string // default: the directory base URL
	Path     string // "/v1/positions/{key}", or without {key}: the key goes in KeyParam
	KeyParam string // query parameter name when Path has no {key} (default "key")
	KeyField string // field of the person answer holding the key
	Field    string // field of the second answer holding the role code
}

// Fields maps the directory JSON answer to Account. Dotted paths reach
// nested objects ("profile.roleCode"); a numeric segment indexes a list
// ("value.0.status").
type Fields struct {
	Status, Site, BusinessUnit, RoleCode string
}

// HTTPClient calls a directory exposing the contract above.
type HTTPClient struct {
	opts   HTTPOptions
	http   *http.Client
	tokens *tokenSource // nil unless OAuth2 with a token endpoint
}

// NewHTTPClient builds a client. The timeout is enforced by the caller's
// context; the http.Client timeout is only a safety net.
func NewHTTPClient(opts HTTPOptions) *HTTPClient {
	if opts.Path == "" {
		opts.Path = "/v1/accounts"
	}
	if opts.EmailParam == "" {
		opts.EmailParam = "email"
	}
	if opts.Fields == (Fields{}) {
		opts.Fields = Fields{Status: "status", Site: "site", BusinessUnit: "businessUnit", RoleCode: "roleCode"}
	}
	opts.BaseURL = strings.TrimRight(opts.BaseURL, "/")
	if opts.RoleCode.BaseURL == "" {
		opts.RoleCode.BaseURL = opts.BaseURL
	}
	opts.RoleCode.BaseURL = strings.TrimRight(opts.RoleCode.BaseURL, "/")
	if opts.RoleCode.KeyParam == "" {
		opts.RoleCode.KeyParam = "key"
	}
	c := &HTTPClient{opts: opts, http: &http.Client{Timeout: 30 * time.Second}}
	if opts.AuthType == "oauth2" && opts.OAuth2.TokenURL != "" {
		c.tokens = newTokenSource(opts.OAuth2)
	}
	return c
}

// lookupURL builds the request URL for an e-mail.
func (c *HTTPClient) lookupURL(email string) string {
	if strings.Contains(c.opts.Path, "{email}") {
		return c.opts.BaseURL + strings.ReplaceAll(c.opts.Path, "{email}", url.PathEscape(email))
	}
	return c.opts.BaseURL + c.opts.Path + "?" + url.Values{c.opts.EmailParam: {email}}.Encode()
}

// roleCodeURL builds the URL of the second call for a key.
func (c *HTTPClient) roleCodeURL(key string) string {
	rc := c.opts.RoleCode
	if strings.Contains(rc.Path, "{key}") {
		return rc.BaseURL + strings.ReplaceAll(rc.Path, "{key}", url.PathEscape(key))
	}
	return rc.BaseURL + rc.Path + "?" + url.Values{rc.KeyParam: {key}}.Encode()
}

// Lookup implements Client.
func (c *HTTPClient) Lookup(ctx context.Context, email string) (Account, error) {
	doc, err := c.getJSON(ctx, c.lookupURL(email))
	if err != nil {
		return Account{}, err
	}
	if c.opts.ExistsField != "" && pick(doc, c.opts.ExistsField) == "" {
		return Account{}, ErrNotFound
	}
	f := c.opts.Fields
	acc := Account{
		Email:        email,
		Status:       c.status(pick(doc, f.Status)),
		Site:         pick(doc, f.Site),
		BusinessUnit: pick(doc, f.BusinessUnit),
	}
	if c.opts.RoleCode.Path == "" {
		acc.RoleCode = pick(doc, f.RoleCode)
		return acc, nil
	}
	// Second call: the person answer only holds a key of the role code. A
	// person without key, or whose key is unknown, has no role code (the
	// person exists: this is not "not found"); any other failure means the
	// directory is unavailable.
	key := pick(doc, c.opts.RoleCode.KeyField)
	if key == "" {
		return acc, nil
	}
	rdoc, err := c.getJSON(ctx, c.roleCodeURL(key))
	switch {
	case IsNotFound(err):
		return acc, nil
	case err != nil:
		var ue *UnavailableError
		if errors.As(err, &ue) { // token failure: already explicit
			return Account{}, err
		}
		return Account{}, &UnavailableError{Op: "role code lookup", Err: err}
	}
	acc.RoleCode = pick(rdoc, c.opts.RoleCode.Field)
	return acc, nil
}

// status maps a raw status to OK / KO when StatusOKValues is configured.
func (c *HTTPClient) status(raw string) string {
	if len(c.opts.StatusOKValues) == 0 {
		return raw
	}
	for _, v := range c.opts.StatusOKValues {
		if strings.EqualFold(strings.TrimSpace(raw), v) {
			return "OK"
		}
	}
	return "KO"
}

// getJSON calls the directory and decodes a JSON object. 404 is ErrNotFound,
// any other non-2xx answer an *HTTPError. With an OAuth2 token endpoint, a
// 401 triggers one token refresh and one retry.
func (c *HTTPClient) getJSON(ctx context.Context, target string) (map[string]any, error) {
	code, body, used, err := c.get(ctx, target)
	if err == nil && code == http.StatusUnauthorized && c.tokens != nil {
		c.tokens.invalidate(used)
		code, body, _, err = c.get(ctx, target)
	}
	if err != nil {
		return nil, err
	}
	switch {
	case code == http.StatusNotFound:
		return nil, ErrNotFound
	case code >= 300:
		return nil, &HTTPError{Code: code, Body: string(body)}
	}
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("directory: invalid JSON answer: %w", err)
	}
	return doc, nil
}

// get performs one authenticated GET. It returns the OAuth2 token used, if
// any, so that the caller can invalidate exactly that one.
func (c *HTTPClient) get(ctx context.Context, target string) (code int, body []byte, token string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return 0, nil, "", err
	}
	req.Header.Set("Accept", "application/json")
	switch c.opts.AuthType {
	case "", "bearer":
		if c.opts.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+c.opts.APIKey)
		}
	case "header":
		req.Header.Set(c.opts.AuthHeader, c.opts.APIKey)
	case "oauth2":
		token = c.opts.APIKey // static token when there is no token endpoint
		if c.tokens != nil {
			if token, err = c.tokens.Token(ctx); err != nil {
				return 0, nil, "", err
			}
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, token, err
	}
	defer resp.Body.Close()
	body, _ = io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return resp.StatusCode, body, token, nil
}

// pick reads a dotted path in a JSON document and returns it as a string.
func pick(doc map[string]any, path string) string {
	var cur any = doc
	for _, k := range strings.Split(path, ".") {
		switch m := cur.(type) {
		case map[string]any:
			cur = m[k]
		case []any:
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i >= len(m) {
				return ""
			}
			cur = m[i]
		default:
			return ""
		}
	}
	switch v := cur.(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return fmt.Sprint(v)
	}
}

// --- Instrumentation -----------------------------------------------------------

type instrumented struct {
	next Client
	rec  *telemetry.Recorder
}

// Instrument wraps a Client with telemetry.
func Instrument(next Client, rec *telemetry.Recorder) Client {
	return &instrumented{next: next, rec: rec}
}

func (i *instrumented) Lookup(ctx context.Context, email string) (acc Account, err error) {
	err = i.rec.Observe(ctx, telemetry.TargetDirectory, "lookup", func(ctx context.Context) error {
		acc, err = i.next.Lookup(ctx, email)
		return err
	})
	return
}

// IsNotFound reports whether err means "unknown account".
func IsNotFound(err error) bool { return errors.Is(err, ErrNotFound) }

// IsUnavailable reports whether err means the directory could not answer
// (timeout, network, 5xx, 401, token failure, invalid answer): everything
// except "unknown account". Callers must not treat it as a functional KO.
func IsUnavailable(err error) bool { return err != nil && !IsNotFound(err) }
