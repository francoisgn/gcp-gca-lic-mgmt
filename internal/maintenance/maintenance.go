// Package maintenance serves the maintenance pages (APP_MODE=maintenance).
//
// The mode needs nothing but the binary: no database, no secret, no settings
// file, no Google API. Every request is answered with HTTP 503, a Retry-After
// header and a self-contained page (inline style, no asset); only /healthz
// answers 200 so the platform can start the container. The page depends on
// the host of the request: the license portal, the umbrella portal it may be
// published under, or a generic page for any other host.
package maintenance

import (
	"html/template"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Mode is the APP_MODE value selecting the maintenance pages.
const Mode = "maintenance"

// DefaultRetryAfter is announced to clients when MAINTENANCE_RETRY_AFTER is
// not set.
const DefaultRetryAfter = time.Hour

// Options configures the maintenance handler.
type Options struct {
	// PortalHosts are the host names of the license portal.
	PortalHosts []string
	// UmbrellaHosts are the host names of the umbrella portal, when the
	// license portal is published next to other tools.
	UmbrellaHosts []string
	// RetryAfter is the delay announced in the Retry-After header.
	RetryAfter time.Duration
}

// Enabled reports whether the process must serve the maintenance pages.
func Enabled() bool { return strings.TrimSpace(os.Getenv("APP_MODE")) == Mode }

// FromEnv reads the options from the environment. Nothing is required.
//
//	MAINTENANCE_PORTAL_HOSTS    comma-separated host names of the license portal
//	MAINTENANCE_UMBRELLA_HOSTS  comma-separated host names of the umbrella portal
//	MAINTENANCE_RETRY_AFTER     duration announced to clients (default 1h)
func FromEnv() Options {
	o := Options{
		PortalHosts:   hostList(os.Getenv("MAINTENANCE_PORTAL_HOSTS")),
		UmbrellaHosts: hostList(os.Getenv("MAINTENANCE_UMBRELLA_HOSTS")),
		RetryAfter:    DefaultRetryAfter,
	}
	if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv("MAINTENANCE_RETRY_AFTER"))); err == nil && d > 0 {
		o.RetryAfter = d
	}
	return o
}

type page struct {
	Title string
	Lead  string
	Note  string
}

var (
	portalPage = page{
		Title: "Gemini Code Assist license portal",
		Lead:  "The portal is under maintenance.",
		Note:  "License requests and renewals are paused for the duration of the maintenance. Please come back later.",
	}
	umbrellaPage = page{
		Title: "Portal under maintenance",
		Lead:  "The portal and the tools published under it are under maintenance.",
		Note:  "Please come back later.",
	}
	genericPage = page{
		Title: "Service under maintenance",
		Lead:  "This service is temporarily unavailable.",
		Note:  "Please come back later.",
	}
)

var tmpl = template.Must(template.New("maintenance").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>{{.Title}} — maintenance</title>
<style>
:root{color-scheme:light dark;--bg:#f6f7f9;--card:#fff;--fg:#1f2328;--muted:#59636e;--line:#d1d9e0;--accent:#9a6700}
@media (prefers-color-scheme:dark){:root{--bg:#0d1117;--card:#151b23;--fg:#f0f6fc;--muted:#9198a1;--line:#3d444d;--accent:#d29922}}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;padding:16px;background:var(--bg);color:var(--fg);font:16px/1.5 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}
main{max-width:520px;width:100%;background:var(--card);border:1px solid var(--line);border-radius:12px;padding:32px}
.tag{display:inline-block;margin:0 0 16px;padding:2px 10px;border:1px solid var(--accent);border-radius:999px;color:var(--accent);font-size:13px;font-weight:600;letter-spacing:.02em}
h1{margin:0 0 12px;font-size:22px;line-height:1.3}
p{margin:0 0 8px}
.muted{color:var(--muted)}
</style>
</head>
<body>
<main>
<p class="tag">Maintenance</p>
<h1>{{.Title}}</h1>
<p>{{.Lead}}</p>
<p class="muted">{{.Note}}</p>
</main>
</body>
</html>
`))

// Handler returns the maintenance handler: 200 on /healthz, 503 with
// Retry-After and the page of the requested host on everything else.
func Handler(o Options) http.Handler {
	retry := o.RetryAfter
	if retry <= 0 {
		retry = DefaultRetryAfter
	}
	retryAfter := strconv.Itoa(int((retry + time.Second - 1) / time.Second))
	pages := map[string]page{}
	for _, h := range o.UmbrellaHosts {
		pages[normalizeHost(h)] = umbrellaPage
	}
	for _, h := range o.PortalHosts {
		pages[normalizeHost(h)] = portalPage
	}

	// A plain handler, not a ServeMux: the mux redirects the paths it cleans
	// (repeated slashes, dot segments) before any handler runs, and a
	// maintenance answer is a 503 whatever the path.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			_, _ = w.Write([]byte("ok"))
			return
		}
		p, ok := pages[normalizeHost(r.Host)]
		if !ok {
			p = genericPage
		}
		h := w.Header()
		h.Set("Retry-After", retryAfter)
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
		w.WriteHeader(http.StatusServiceUnavailable)
		if r.Method == http.MethodHead {
			return
		}
		_ = tmpl.Execute(w, p)
	})
}

// normalizeHost lowercases a host name and drops the port and a trailing dot.
func normalizeHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.TrimSuffix(h, ".")
}

func hostList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = normalizeHost(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
