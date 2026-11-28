package maintenance

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func do(t *testing.T, h http.Handler, method, host, path string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, "http://"+host+path, nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// Every path answers 503 with Retry-After; only /healthz answers 200.
func TestHandlerStatus(t *testing.T) {
	h := Handler(Options{RetryAfter: 90 * time.Second})
	for _, c := range []struct{ method, path string }{
		{"GET", "/"}, {"GET", "/admin"}, {"GET", "/static/app.css"}, {"POST", "/api/requests"}, {"POST", "/healthz"},
		// Paths a ServeMux would redirect (301/307) instead of serving.
		{"GET", "/admin//settings"}, {"POST", "/api//requests"}, {"GET", "/a/../b"}, {"GET", "/healthz/"}, {"GET", "//healthz"},
	} {
		w := do(t, h, c.method, "portal.example.com", c.path)
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s %s = %d, want 503", c.method, c.path, w.Code)
		}
		if got := w.Header().Get("Retry-After"); got != "90" {
			t.Fatalf("%s %s Retry-After = %q, want 90", c.method, c.path, got)
		}
		if got := w.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("%s %s Cache-Control = %q", c.method, c.path, got)
		}
	}
	w := do(t, h, "GET", "portal.example.com", "/healthz")
	if w.Code != http.StatusOK || w.Body.String() != "ok" || w.Header().Get("Retry-After") != "" {
		t.Fatalf("/healthz = %d %q", w.Code, w.Body.String())
	}
	if w := do(t, h, "HEAD", "portal.example.com", "/healthz"); w.Code != http.StatusOK {
		t.Fatalf("HEAD /healthz = %d", w.Code)
	}
	if w := do(t, h, "HEAD", "portal.example.com", "/"); w.Code != http.StatusServiceUnavailable || w.Body.Len() != 0 {
		t.Fatalf("HEAD / = %d, %d bytes", w.Code, w.Body.Len())
	}
}

// The page depends on the host; unknown hosts get the generic page. Pages
// are self-contained: no external asset, no script.
func TestHandlerPagePerHost(t *testing.T) {
	h := Handler(Options{PortalHosts: []string{"licenses.example.com"}, UmbrellaHosts: []string{"Tools.Example.com."}})
	for host, want := range map[string]string{
		"licenses.example.com":      portalPage.Lead,
		"LICENSES.example.com:8443": portalPage.Lead,
		"tools.example.com":         umbrellaPage.Lead,
		"other.example.com":         genericPage.Lead,
	} {
		body := do(t, h, "GET", host, "/any/path").Body.String()
		if !strings.Contains(body, want) {
			t.Fatalf("host %s: page does not contain %q", host, want)
		}
		for _, forbidden := range []string{"<script", "<link", "<img", "src=", "href="} {
			if strings.Contains(body, forbidden) {
				t.Fatalf("host %s: page is not self-contained (%s)", host, forbidden)
			}
		}
	}
}

// Nothing is required from the environment.
func TestFromEnv(t *testing.T) {
	t.Setenv("APP_MODE", "")
	t.Setenv("MAINTENANCE_PORTAL_HOSTS", "")
	t.Setenv("MAINTENANCE_UMBRELLA_HOSTS", "")
	t.Setenv("MAINTENANCE_RETRY_AFTER", "")
	if Enabled() {
		t.Fatal("maintenance must be off by default")
	}
	if o := FromEnv(); o.RetryAfter != DefaultRetryAfter || len(o.PortalHosts)+len(o.UmbrellaHosts) != 0 {
		t.Fatalf("defaults = %+v", o)
	}
	if got := do(t, Handler(Options{}), "GET", "x.example.com", "/").Header().Get("Retry-After"); got != "3600" {
		t.Fatalf("default Retry-After = %q, want 3600", got)
	}

	t.Setenv("APP_MODE", " maintenance ")
	t.Setenv("MAINTENANCE_PORTAL_HOSTS", " A.example.com , b.example.com:443,")
	t.Setenv("MAINTENANCE_UMBRELLA_HOSTS", "c.example.com")
	t.Setenv("MAINTENANCE_RETRY_AFTER", "15m")
	if !Enabled() {
		t.Fatal("APP_MODE=maintenance not detected")
	}
	o := FromEnv()
	if strings.Join(o.PortalHosts, "|") != "a.example.com|b.example.com" || strings.Join(o.UmbrellaHosts, "|") != "c.example.com" || o.RetryAfter != 15*time.Minute {
		t.Fatalf("options = %+v", o)
	}
	t.Setenv("MAINTENANCE_RETRY_AFTER", "soon")
	if o := FromEnv(); o.RetryAfter != DefaultRetryAfter {
		t.Fatalf("invalid duration must fall back to the default, got %v", o.RetryAfter)
	}
}
