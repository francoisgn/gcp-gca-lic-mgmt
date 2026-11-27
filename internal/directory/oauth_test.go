package directory

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/telemetry"
)

// gateway is a fake OAuth2 token endpoint plus a directory protected by it.
type gateway struct {
	t   *testing.T
	srv *httptest.Server

	tokenCalls  atomic.Int32 // token requests
	personCalls atomic.Int32 // person lookups carrying a valid token
	roleCalls   atomic.Int32 // role code lookups carrying a valid token

	mu          sync.Mutex
	valid       string        // access token currently accepted by the directory
	expiresIn   string        // raw JSON value of expires_in
	tokenStatus int           // != 0: the token endpoint fails with it
	tokenDelay  time.Duration // latency of the token endpoint
	roleStatus  int           // != 0: the role code endpoint fails with it
}

const (
	testClientID     = "portal client"
	testClientSecret = "s3cr3t/+value"
)

func newGateway(t *testing.T) *gateway {
	g := &gateway{t: t, expiresIn: "3600"}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /oauth/token", g.token)
	mux.HandleFunc("GET /people", g.person)
	mux.HandleFunc("GET /positions/{key}", g.roleCode)
	g.srv = httptest.NewServer(mux)
	t.Cleanup(g.srv.Close)
	return g
}

func (g *gateway) token(w http.ResponseWriter, r *http.Request) {
	n := g.tokenCalls.Add(1)
	g.mu.Lock()
	status, delay, expiresIn := g.tokenStatus, g.tokenDelay, g.expiresIn
	g.mu.Unlock()
	time.Sleep(delay)
	if status != 0 {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"error":"invalid_client","error_description":"secret ` + testClientSecret + ` rejected"}`))
		return
	}
	// RFC 6749, section 2.3.1: HTTP Basic with form-encoded values.
	id, secret, ok := r.BasicAuth()
	if !ok || id != "portal+client" || secret != "s3cr3t%2F%2Bvalue" {
		g.t.Errorf("token request: unexpected client authentication (basic=%v)", ok)
	}
	if r.FormValue("grant_type") != "client_credentials" || r.FormValue("scope") != "people.read roles.read" ||
		r.FormValue("audience") != "directory" || r.FormValue("client_secret") != "" {
		g.t.Errorf("token request: unexpected form %v", r.Form)
	}
	tok := fmt.Sprintf("token-%d", n)
	g.mu.Lock()
	g.valid = tok
	g.mu.Unlock()
	_, _ = w.Write([]byte(`{"access_token":"` + tok + `","token_type":"Bearer","expires_in":` + expiresIn + `}`))
}

func (g *gateway) authorized(w http.ResponseWriter, r *http.Request) bool {
	g.mu.Lock()
	valid := g.valid
	g.mu.Unlock()
	if valid == "" || r.Header.Get("Authorization") != "Bearer "+valid {
		http.Error(w, "invalid token", http.StatusUnauthorized)
		return false
	}
	return true
}

func (g *gateway) person(w http.ResponseWriter, r *http.Request) {
	if !g.authorized(w, r) {
		return
	}
	g.personCalls.Add(1)
	email := r.URL.Query().Get("mail")
	switch {
	case strings.HasPrefix(email, "ghost"):
		http.Error(w, "unknown", http.StatusNotFound)
	case strings.HasPrefix(email, "empty"):
		_, _ = w.Write([]byte(`{"items":[]}`))
	case strings.HasPrefix(email, "down"):
		http.Error(w, "backend down", http.StatusBadGateway)
	case strings.HasPrefix(email, "nokey"):
		_, _ = w.Write([]byte(`{"items":[{"id":"7","state":"active","site":"PRS","unit":"412"}]}`))
	case strings.HasPrefix(email, "left"):
		_, _ = w.Write([]byte(`{"items":[{"id":"8","state":"Terminated","site":"PRS","unit":"412","position":{"id":"P 1/2"}}]}`))
	case strings.HasPrefix(email, "orphan"):
		_, _ = w.Write([]byte(`{"items":[{"id":"9","state":"active","site":"PRS","unit":"412","position":{"id":"missing"}}]}`))
	default:
		_, _ = w.Write([]byte(`{"items":[{"id":"1","state":"Active","site":"PRS","unit":"412","position":{"id":"P 1/2"}}]}`))
	}
}

func (g *gateway) roleCode(w http.ResponseWriter, r *http.Request) {
	if !g.authorized(w, r) {
		return
	}
	g.roleCalls.Add(1)
	g.mu.Lock()
	status := g.roleStatus
	g.mu.Unlock()
	switch {
	case status != 0:
		http.Error(w, "role code backend down", status)
	case r.PathValue("key") == "P 1/2" && r.URL.EscapedPath() == "/positions/P%201%2F2":
		_, _ = w.Write([]byte(`{"role":{"code":"a3f09c1e"}}`))
	default:
		http.Error(w, "unknown position", http.StatusNotFound)
	}
}

func (g *gateway) set(f func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	f()
}

// client builds a directory client on the gateway: OAuth2 token, list-shaped
// person answer, role code resolved by a second call.
func (g *gateway) client(mod func(*HTTPOptions)) *HTTPClient {
	opts := HTTPOptions{
		BaseURL: g.srv.URL, Path: "/people", EmailParam: "mail", AuthType: "oauth2",
		Fields: Fields{Status: "items.0.state", Site: "items.0.site", BusinessUnit: "items.0.unit", RoleCode: "items.0.unused"},
		OAuth2: OAuth2Options{TokenURL: g.srv.URL + "/oauth/token", ClientID: testClientID, ClientSecret: testClientSecret,
			Scopes: []string{"people.read", "roles.read"}, Params: map[string]string{"audience": "directory"}},
		RoleCode:       RoleCodeOptions{Path: "/positions/{key}", KeyField: "items.0.position.id", Field: "role.code"},
		ExistsField:    "items.0.id",
		StatusOKValues: []string{"active"},
	}
	if mod != nil {
		mod(&opts)
	}
	return NewHTTPClient(opts)
}

// Person lookup, then the role code by a second call, with one token.
func TestOAuth2TwoStepLookup(t *testing.T) {
	g := newGateway(t)
	c := g.client(nil)
	ctx := context.Background()
	a, err := c.Lookup(ctx, "jane.doe+test@example.com")
	if err != nil {
		t.Fatal(err)
	}
	want := Account{Email: "jane.doe+test@example.com", Status: "OK", Site: "PRS", BusinessUnit: "412", RoleCode: "a3f09c1e"}
	if a != want {
		t.Fatalf("account = %+v, want %+v", a, want)
	}
	if g.tokenCalls.Load() != 1 || g.personCalls.Load() != 1 || g.roleCalls.Load() != 1 {
		t.Fatalf("calls: token=%d person=%d role=%d", g.tokenCalls.Load(), g.personCalls.Load(), g.roleCalls.Load())
	}

	// A status outside status_ok_values is KO.
	if a, err := c.Lookup(ctx, "left@example.com"); err != nil || a.Status != "KO" || a.RoleCode != "a3f09c1e" {
		t.Fatalf("terminated account = %+v, %v", a, err)
	}
	// No key, or a key unknown to the second endpoint: the person exists and
	// has no role code (functional KO downstream), no error.
	for _, email := range []string{"nokey@example.com", "orphan@example.com"} {
		a, err := c.Lookup(ctx, email)
		if err != nil || a.Status != "OK" || a.RoleCode != "" {
			t.Fatalf("%s: %+v, %v", email, a, err)
		}
	}
	if g.roleCalls.Load() != 3 { // nokey makes no second call
		t.Fatalf("role code calls = %d, want 3", g.roleCalls.Load())
	}
	if g.tokenCalls.Load() != 1 {
		t.Fatalf("token requested %d times, want 1 (cached)", g.tokenCalls.Load())
	}
}

// The query string carries the escaped e-mail.
func TestLookupURLEscapesEmail(t *testing.T) {
	c := NewHTTPClient(HTTPOptions{BaseURL: "https://directory.example.com", Path: "/people", EmailParam: "mail"})
	if got := c.lookupURL("a+b&c=d@example.com"); got != "https://directory.example.com/people?mail=a%2Bb%26c%3Dd%40example.com" {
		t.Fatalf("query URL = %s", got)
	}
	c = NewHTTPClient(HTTPOptions{BaseURL: "https://directory.example.com", Path: "/people/{email}/profile"})
	if got := c.lookupURL("a/b?c#d@example.com"); got != "https://directory.example.com/people/a%2Fb%3Fc%23d@example.com/profile" {
		t.Fatalf("path URL = %s", got)
	}
	c = NewHTTPClient(HTTPOptions{BaseURL: "https://directory.example.com", RoleCode: RoleCodeOptions{Path: "/positions", KeyParam: "id"}})
	if got := c.roleCodeURL("P 1/2&x"); got != "https://directory.example.com/positions?id=P+1%2F2%26x" {
		t.Fatalf("role code URL = %s", got)
	}
}

// "Not found" (404, or an empty answer with exists_field) is never confused
// with "unavailable" (5xx, network, token failure, role code step failure).
func TestUnavailableVersusNotFound(t *testing.T) {
	g := newGateway(t)
	c := g.client(nil)
	ctx := context.Background()

	for _, email := range []string{"ghost@example.com", "empty@example.com"} {
		if _, err := c.Lookup(ctx, email); !IsNotFound(err) || IsUnavailable(err) {
			t.Fatalf("%s: err = %v, want not found", email, err)
		}
	}

	unavailable := func(name string, err error) {
		t.Helper()
		if err == nil || IsNotFound(err) || !IsUnavailable(err) {
			t.Fatalf("%s: err = %v, want unavailable", name, err)
		}
		if out := telemetry.Classify(err); out == telemetry.OutcomeOK || out == telemetry.OutcomeNotFound {
			t.Fatalf("%s: telemetry outcome %q", name, out)
		}
	}
	_, err := c.Lookup(ctx, "down@example.com")
	unavailable("5xx", err)

	// The role code endpoint fails: unavailable. It must not yield an account
	// without role code (that would be a functional KO).
	g.set(func() { g.roleStatus = http.StatusServiceUnavailable })
	_, err = c.Lookup(ctx, "jane.doe@example.com")
	unavailable("role code 503", err)
	var ue *UnavailableError
	if !errors.As(err, &ue) || ue.Op != "role code lookup" {
		t.Fatalf("role code failure not explicit: %v", err)
	}
	g.set(func() { g.roleStatus = 0 })

	// Token endpoint failures, 404 included, are "unavailable".
	for _, status := range []int{http.StatusNotFound, http.StatusUnauthorized, http.StatusInternalServerError} {
		g.set(func() { g.tokenStatus = status })
		_, err = g.client(nil).Lookup(ctx, "jane.doe@example.com")
		unavailable(fmt.Sprintf("token %d", status), err)
		if !errors.As(err, &ue) || ue.Op != "token request" {
			t.Fatalf("token failure not explicit: %v", err)
		}
		var he *TokenError
		if !errors.As(err, &he) || he.Code != status || he.Reason != "invalid_client" {
			t.Fatalf("token failure detail: %v", err)
		}
		// Neither the secret nor the answer body leak into the error.
		if msg := err.Error(); strings.Contains(msg, testClientSecret) || strings.Contains(msg, "rejected") {
			t.Fatalf("token error leaks: %s", msg)
		}
	}
	g.set(func() { g.tokenStatus = 0 })

	// Network failure: the server is gone.
	g.srv.Close()
	_, err = g.client(nil).Lookup(ctx, "jane.doe@example.com")
	unavailable("network", err)
	if strings.Contains(err.Error(), testClientSecret) {
		t.Fatalf("network error leaks the secret: %v", err)
	}
}

// The token is kept until shortly before its expiry.
func TestOAuth2TokenCachedUntilExpiry(t *testing.T) {
	g := newGateway(t)
	g.set(func() { g.expiresIn = `"300"` }) // some servers send a string
	c := g.client(func(o *HTTPOptions) { o.OAuth2.ExpiryMargin = 30 * time.Second; o.RoleCode = RoleCodeOptions{} })
	now := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	c.tokens.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	lookup := func() {
		t.Helper()
		if _, err := c.Lookup(context.Background(), "jane.doe@example.com"); err != nil {
			t.Fatal(err)
		}
	}
	lookup()
	advance(269 * time.Second) // 1 s before expiry - margin
	lookup()
	if n := g.tokenCalls.Load(); n != 1 {
		t.Fatalf("token requests = %d, want 1", n)
	}
	advance(2 * time.Second) // inside the margin: renewed before it expires
	lookup()
	if n := g.tokenCalls.Load(); n != 2 {
		t.Fatalf("token requests = %d, want 2", n)
	}
	if n := g.personCalls.Load(); n != 3 {
		t.Fatalf("person lookups = %d, want 3", n)
	}
}

// Concurrent callers share one token request.
func TestOAuth2ConcurrentCallersShareOneTokenRequest(t *testing.T) {
	g := newGateway(t)
	g.set(func() { g.tokenDelay = 100 * time.Millisecond })
	c := g.client(nil)
	const callers = 40
	var wg sync.WaitGroup
	errs := make(chan error, callers)
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.Lookup(context.Background(), fmt.Sprintf("user%d@example.com", i))
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := g.tokenCalls.Load(); n != 1 {
		t.Fatalf("token requests = %d, want 1", n)
	}
	if n := g.personCalls.Load(); n != callers {
		t.Fatalf("person lookups = %d, want %d", n, callers)
	}
}

// A caller giving up does not fail the token request the others wait for.
func TestOAuth2TokenRequestSurvivesFirstCallerCancellation(t *testing.T) {
	g := newGateway(t)
	g.set(func() { g.tokenDelay = 150 * time.Millisecond })
	c := g.client(nil)
	short, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	first := make(chan error, 1)
	go func() { _, err := c.Lookup(short, "first@example.com"); first <- err }()
	time.Sleep(5 * time.Millisecond) // the first caller starts the token request
	if _, err := c.Lookup(context.Background(), "second@example.com"); err != nil {
		t.Fatalf("second caller: %v", err)
	}
	if err := <-first; !errors.Is(err, context.DeadlineExceeded) || IsNotFound(err) {
		t.Fatalf("first caller: %v", err)
	}
	if n := g.tokenCalls.Load(); n != 1 {
		t.Fatalf("token requests = %d, want 1", n)
	}
}

// A 401 of the directory triggers one token refresh and one retry.
func TestOAuth2RefreshOn401(t *testing.T) {
	g := newGateway(t)
	c := g.client(nil)
	ctx := context.Background()
	if _, err := c.Lookup(ctx, "jane.doe@example.com"); err != nil {
		t.Fatal(err)
	}
	// The directory revokes the token before its expiry.
	g.set(func() { g.valid = "revoked-elsewhere" })
	a, err := c.Lookup(ctx, "jane.doe@example.com")
	if err != nil || a.RoleCode != "a3f09c1e" {
		t.Fatalf("after revocation: %+v, %v", a, err)
	}
	if n := g.tokenCalls.Load(); n != 2 {
		t.Fatalf("token requests = %d, want 2", n)
	}

	// Still 401 with a fresh token: one refresh only, then "unavailable".
	denied := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "denied", http.StatusUnauthorized)
	}))
	defer denied.Close()
	before := g.tokenCalls.Load()
	c = g.client(func(o *HTTPOptions) { o.BaseURL = denied.URL })
	_, err = c.Lookup(ctx, "jane.doe@example.com")
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != http.StatusUnauthorized || IsNotFound(err) {
		t.Fatalf("persistent 401: %v", err)
	}
	if n := g.tokenCalls.Load() - before; n != 2 {
		t.Fatalf("token requests on persistent 401 = %d, want 2 (initial + one refresh)", n)
	}
}

// Many callers hit by the same revoked token trigger a single refresh.
func TestOAuth2ConcurrentRefreshOn401(t *testing.T) {
	g := newGateway(t)
	c := g.client(func(o *HTTPOptions) { o.RoleCode = RoleCodeOptions{} })
	ctx := context.Background()
	if _, err := c.Lookup(ctx, "jane.doe@example.com"); err != nil {
		t.Fatal(err)
	}
	g.set(func() { g.valid = "revoked-elsewhere"; g.tokenDelay = 100 * time.Millisecond })
	var wg sync.WaitGroup
	var failed atomic.Int32
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.Lookup(ctx, "jane.doe@example.com"); err != nil {
				failed.Add(1)
			}
		}()
	}
	wg.Wait()
	if failed.Load() != 0 {
		t.Fatalf("%d lookups failed", failed.Load())
	}
	if n := g.tokenCalls.Load(); n != 2 {
		t.Fatalf("token requests = %d, want 2", n)
	}
}

// Client authentication in the form body.
func TestOAuth2BodyAuthStyle(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _, basic := r.BasicAuth()
			got = fmt.Sprintf("%v|%s|%s", basic, r.FormValue("client_id"), r.FormValue("client_secret"))
			_, _ = w.Write([]byte(`{"access_token":"t","expires_in":60}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"OK"}`))
	}))
	defer srv.Close()
	c := NewHTTPClient(HTTPOptions{BaseURL: srv.URL, AuthType: "oauth2",
		OAuth2: OAuth2Options{TokenURL: srv.URL + "/token", ClientID: testClientID, ClientSecret: testClientSecret, AuthStyle: "body"}})
	if _, err := c.Lookup(context.Background(), "jane.doe@example.com"); err != nil {
		t.Fatal(err)
	}
	if got != "false|"+testClientID+"|"+testClientSecret {
		t.Fatalf("token request authentication = %s", got)
	}
}

// Without token endpoint, the static key is the bearer token: no token
// request, and no retry on 401.
func TestOAuth2StaticTokenFallback(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer static-token" {
			http.Error(w, "denied", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"status":"OK","site":"PRS","businessUnit":"412","roleCode":"a3f09c1e"}`))
	}))
	defer srv.Close()
	ctx := context.Background()
	c := NewHTTPClient(HTTPOptions{BaseURL: srv.URL, AuthType: "oauth2", APIKey: "static-token"})
	if c.tokens != nil {
		t.Fatal("a token source was built without token endpoint")
	}
	if a, err := c.Lookup(ctx, "jane.doe@example.com"); err != nil || a.RoleCode != "a3f09c1e" {
		t.Fatalf("static token: %+v, %v", a, err)
	}
	calls.Store(0)
	c = NewHTTPClient(HTTPOptions{BaseURL: srv.URL, AuthType: "oauth2", APIKey: "wrong"})
	var he *HTTPError
	if _, err := c.Lookup(ctx, "jane.doe@example.com"); !errors.As(err, &he) || he.Code != http.StatusUnauthorized {
		t.Fatalf("wrong static token: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("directory called %d times, want 1 (no retry without token endpoint)", calls.Load())
	}
}

// countingClient counts the lookups reaching the directory.
type countingClient struct {
	calls atomic.Int32
	err   error
}

func (c *countingClient) Lookup(_ context.Context, email string) (Account, error) {
	n := c.calls.Add(1)
	if c.err != nil {
		return Account{}, c.err
	}
	return Account{Email: email, Status: "OK", Site: fmt.Sprintf("S%02d", n)}, nil
}

func TestCacheTTL(t *testing.T) {
	next := &countingClient{}
	if Cached(next, 0, 0) != Client(next) {
		t.Fatal("ttl 0 must not wrap the client")
	}
	c := Cached(next, time.Minute, 0).(*cached)
	now := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	ctx := context.Background()

	a, _ := c.Lookup(ctx, "jane.doe@example.com")
	b, _ := c.Lookup(ctx, " Jane.Doe@example.com")
	if next.calls.Load() != 1 || a.Site != b.Site || b.Email != " Jane.Doe@example.com" {
		t.Fatalf("not served from the cache: calls=%d a=%+v b=%+v", next.calls.Load(), a, b)
	}
	now = now.Add(59 * time.Second)
	if _, _ = c.Lookup(ctx, "jane.doe@example.com"); next.calls.Load() != 1 {
		t.Fatal("entry dropped before the TTL")
	}
	now = now.Add(time.Second)
	if a, _ = c.Lookup(ctx, "jane.doe@example.com"); next.calls.Load() != 2 || a.Site != "S02" {
		t.Fatalf("entry served after the TTL: calls=%d %+v", next.calls.Load(), a)
	}
}

// Failures and "not found" are never cached.
func TestCacheKeepsOnlyAnswers(t *testing.T) {
	ctx := context.Background()
	for _, failure := range []error{ErrNotFound, &HTTPError{Code: 503}, &UnavailableError{Op: "token request", Err: errors.New("x")}} {
		next := &countingClient{err: failure}
		c := Cached(next, time.Minute, 0)
		for range 2 {
			if _, err := c.Lookup(ctx, "jane.doe@example.com"); !errors.Is(err, failure) {
				t.Fatalf("err = %v, want %v", err, failure)
			}
		}
		if next.calls.Load() != 2 {
			t.Fatalf("%v cached: %d calls", failure, next.calls.Load())
		}
		next.err = nil
		if _, err := c.Lookup(ctx, "jane.doe@example.com"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCacheIsBounded(t *testing.T) {
	next := &countingClient{}
	c := Cached(next, time.Minute, 3).(*cached)
	now := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	ctx := context.Background()
	for i := range 10 {
		if _, err := c.Lookup(ctx, fmt.Sprintf("user%d@example.com", i)); err != nil {
			t.Fatal(err)
		}
		if len(c.entries) > 3 {
			t.Fatalf("cache holds %d entries, max 3", len(c.entries))
		}
	}
	// Expired entries are evicted first: the fresh one survives.
	now = now.Add(30 * time.Second)
	_, _ = c.Lookup(ctx, "fresh@example.com")
	now = now.Add(31 * time.Second) // the 3 older ones (at most) are expired
	_, _ = c.Lookup(ctx, "new1@example.com")
	_, _ = c.Lookup(ctx, "new2@example.com")
	calls := next.calls.Load()
	if _, _ = c.Lookup(ctx, "fresh@example.com"); next.calls.Load() != calls {
		t.Fatal("a live entry was evicted while expired ones remained")
	}
}

// Field paths index lists.
func TestPickIndexesLists(t *testing.T) {
	doc := map[string]any{"value": []any{map[string]any{"a": "x"}, map[string]any{"a": 2.0}}, "n": map[string]any{"0": "key"}}
	for path, want := range map[string]string{"value.0.a": "x", "value.1.a": "2", "value.2.a": "", "value.-1.a": "", "value.a": "", "n.0": "key"} {
		if got := pick(doc, path); got != want {
			t.Errorf("pick(%q) = %q, want %q", path, got, want)
		}
	}
}
