package web

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/auth"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/config"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/domain"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/jobs"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/store"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/testenv"
)

// newServer wires the HTTP server on a seeded demo database.
func newServer(t *testing.T, opts ...testenv.Option) (*httptest.Server, *testenv.Env) {
	t.Helper()
	e := testenv.New(t, 12, opts...)
	if err := e.Svc.SeedDemo(context.Background()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	srv, err := New(e.Cfg, e.Svc, jobs.NewRunner(e.DB), e.Roles, auth.Dev{DefaultUser: "jane.doe@example.com"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, e
}

func get(t *testing.T, ts *httptest.Server, user, path string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
	req.AddCookie(&http.Cookie{Name: auth.DevCookie, Value: user})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// Every demo identity gets its landing page, with the expected state.
func TestHomeStates(t *testing.T) {
	ts, _ := newServer(t)
	expect := map[string]string{
		"olivia.brown@example.com": "Your license is active",
		"noah.wilson@example.com":  "you are in the waiting list",
		"mia.ko@example.com":       "Waiting for an administrator",
		"liam.ko@example.com":      "Your last request was rejected",
		"sofia.slow@example.com":   "being processed with priority",
		"jane.doe@example.com":     "Pool exhausted",
		"paul.new@example.com":     "Request a license",
	}
	for _, u := range devUsers {
		code, body := get(t, ts, u.Email, "/")
		if code != http.StatusOK {
			t.Fatalf("%s: HTTP %d", u.Email, code)
		}
		if want, ok := expect[u.Email]; ok && !strings.Contains(body, want) {
			t.Errorf("%s: page does not contain %q", u.Email, want)
		}
	}
	// Previous license history is shown when not licensed (jane had one).
	if _, body := get(t, ts, "jane.doe@example.com", "/"); !strings.Contains(body, "Previous licenses") {
		t.Error("history missing")
	}
}

func TestPagesAndAuthorization(t *testing.T) {
	ts, _ := newServer(t)
	for _, c := range []struct {
		user, path string
		want       int
	}{
		{"jane.doe@example.com", "/feedback", 200},
		{"jane.doe@example.com", "/admin", 403},
		{"jane.doe@example.com", "/observability", 403},
		{"jane.doe@example.com", "/api/obs/summary", 403},
		{"alex.martin@example.com", "/admin", 200},
		{"alex.martin@example.com", "/observability", 200},
		{"alex.martin@example.com", "/api/obs/flows?days=30", 200},
		{"alex.martin@example.com", "/api/obs/tech", 200},
		{"alex.martin@example.com", "/api/obs/depths", 200},
		{"alex.martin@example.com", "/api/obs/deviations", 200},
		{"alex.martin@example.com", "/api/obs/consumption?by=bu", 200},
		{"alex.martin@example.com", "/api/obs/consumption?by=role_code", 200},
		{"alex.martin@example.com", "/api/obs/consumption?by=site", 400},
		{"jane.doe@example.com", "/api/obs/consumption?by=bu", 403},
		{"super.admin@example.com", "/observability", 200},
		{"super.admin@example.com", "/static/css/app.css", 200},
	} {
		if code, _ := get(t, ts, c.user, c.path); code != c.want {
			t.Errorf("%s %s: HTTP %d, want %d", c.user, c.path, code, c.want)
		}
	}
	// Super admin actions are refused to admins.
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/super/refresh", nil)
	req.AddCookie(&http.Cookie{Name: auth.DevCookie, Value: "alex.martin@example.com"})
	if resp, _ := http.DefaultClient.Do(req); resp.StatusCode != http.StatusForbidden {
		t.Errorf("admin forced a refresh: HTTP %d", resp.StatusCode)
	}
}

// Cross-site POSTs are rejected (CSRF), same-origin ones go through.
func TestCrossOriginProtection(t *testing.T) {
	ts, _ := newServer(t)
	post := func(site string) int {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/queue/leave", strings.NewReader("{}"))
		req.AddCookie(&http.Cookie{Name: auth.DevCookie, Value: "noah.wilson@example.com"})
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", site)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode
	}
	if code := post("cross-site"); code != http.StatusForbidden {
		t.Fatalf("cross-site POST: HTTP %d", code)
	}
	if code := post("same-origin"); code != http.StatusOK {
		t.Fatalf("same-origin POST: HTTP %d", code)
	}
}

func TestRateLimit(t *testing.T) {
	ts, _ := newServer(t, func(c *config.Config) { c.RateLimitPerMin, c.RateLimitBurst = 1, 3 })
	codes := map[int]int{}
	for i := 0; i < 6; i++ {
		code, _ := get(t, ts, "jane.doe@example.com", "/api/counter")
		codes[code]++
	}
	if codes[http.StatusTooManyRequests] == 0 {
		t.Fatalf("no 429 after burst: %v", codes)
	}
}

func TestSecurityHeaders(t *testing.T) {
	ts, _ := newServer(t)
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("CSP = %q", csp)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("nosniff missing")
	}
}

// Form sections are numbered like the progress panel.
func TestStepNumbers(t *testing.T) {
	for _, c := range []struct {
		ids  []string
		want string
	}{
		{[]string{"identity"}, "1"},
		{[]string{"directory"}, "5"},
		{[]string{"admin"}, "6"},
		{[]string{"credentials", "email"}, "7–9"},
		{[]string{"unknown"}, ""},
	} {
		if got := stepNo(c.ids...); got != c.want {
			t.Errorf("stepNo(%v) = %q, want %q", c.ids, got, c.want)
		}
	}
}

// The inventory API serves pages and filters on role codes; the page offset
// is not part of the filter used by mass removal.
func TestInventoryAPI(t *testing.T) {
	ts, _ := newServer(t)
	post := func(path, body string) (int, map[string]any) {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: auth.DevCookie, Value: "alex.martin@example.com"})
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var v map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&v)
		return resp.StatusCode, v
	}
	code, v := post("/api/admin/inventory", `{}`)
	total, _ := v["total"].(float64)
	if code != 200 || total < 2 {
		t.Fatalf("first page: HTTP %d %v", code, v)
	}
	if code, v = post("/api/admin/inventory", `{"offset": 1}`); code != 200 || v["offset"] != 1.0 || len(v["rows"].([]any)) != int(total)-1 {
		t.Fatalf("second row on: HTTP %d %v", code, v)
	}
	if code, v = post("/api/admin/inventory", `{"roleCodes": ["not-a-code"]}`); code != 200 || v["total"] != 0.0 {
		t.Fatalf("role-code filter: HTTP %d %v", code, v)
	}
	if code, _ = post("/api/admin/unassign-by-filter", `{"filter": {"offset": 1}, "expected": 3}`); code != 400 {
		t.Fatalf("offset accepted in a mass removal filter: HTTP %d", code)
	}
	if code, v = post("/api/obs/deviations/backport-all", `{}`); code != 200 || v["remaining"] == nil {
		t.Fatalf("back-port all: HTTP %d %v", code, v)
	}
}

// The guides are external links of the top bar: "Help" for everyone, "Admin
// guide" for administrators only, and nothing at all while a link is empty.
func TestTopBarGuideLinks(t *testing.T) {
	ts, e := newServer(t)
	const help, adminGuide = `<a href="https://docs.portal.test/user-guide" target="_blank" rel="noopener">Help</a>`,
		`<a href="https://docs.portal.test/admin-guide" target="_blank" rel="noopener">Admin guide</a>`
	for _, u := range []string{"jane.doe@example.com", "alex.martin@example.com"} {
		_, body := get(t, ts, u, "/")
		if strings.Contains(body, ">Help<") || strings.Contains(body, "Admin guide") || strings.Contains(body, `href=""`) {
			t.Errorf("%s: guide entry rendered with empty links", u)
		}
	}
	e.Policy.Links.UserGuide, e.Policy.Links.AdminGuide = "https://docs.portal.test/user-guide", "https://docs.portal.test/admin-guide"
	for _, c := range []struct {
		user, path string
		admin      bool
	}{
		{"jane.doe@example.com", "/", false},
		{"jane.doe@example.com", "/feedback", false},
		{"jane.doe@example.com", "/admin", false}, // 403 page
		{"alex.martin@example.com", "/", true},
		{"alex.martin@example.com", "/admin", true},
		{"super.admin@example.com", "/observability", true},
	} {
		_, body := get(t, ts, c.user, c.path)
		if !strings.Contains(body, help) {
			t.Errorf("%s %s: Help entry missing", c.user, c.path)
		}
		if got := strings.Contains(body, adminGuide); got != c.admin {
			t.Errorf("%s %s: Admin guide entry = %v, want %v", c.user, c.path, got, c.admin)
		}
		if !c.admin && strings.Contains(body, "admin-guide") {
			t.Errorf("%s %s: administrator guide URL leaked to a user", c.user, c.path)
		}
	}
}

// The shadow mode badge is shown to administrators only, on every page, and
// only when the mode is on. The subscriptions history is part of Observability.
func TestShadowBadge(t *testing.T) {
	ts, e := newServer(t)
	const badge = `<span class="badge badge--warn">Shadow mode</span>`
	if _, body := get(t, ts, "super.admin@example.com", "/observability"); strings.Contains(body, badge) {
		t.Fatal("shadow badge rendered while the mode is off")
	} else if !strings.Contains(body, "Subscriptions history") || !strings.Contains(body, "Replaced by") {
		t.Fatal("subscriptions history missing from Observability")
	}

	srv, err := New(e.Cfg, e.ShadowService(), jobs.NewRunner(e.DB), e.Roles, auth.Dev{DefaultUser: "jane.doe@example.com"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	shadow := httptest.NewServer(srv.Handler())
	t.Cleanup(shadow.Close)
	for _, c := range []struct {
		user, path string
		admin      bool
	}{
		{"jane.doe@example.com", "/", false},
		{"jane.doe@example.com", "/admin", false}, // 403 page
		{"alex.martin@example.com", "/", true},
		{"alex.martin@example.com", "/admin", true},
		{"super.admin@example.com", "/observability", true},
	} {
		if _, body := get(t, shadow, c.user, c.path); strings.Contains(body, badge) != c.admin {
			t.Errorf("%s %s: shadow badge = %v, want %v", c.user, c.path, !c.admin, c.admin)
		}
	}
}

// Approval cards never show an empty error block: the directory reason when
// there is one, a neutral notice otherwise ("Imported" for a request that did
// not come from the form); missing escalation details read "Not provided".
func TestApprovalCards(t *testing.T) {
	ts, e := newServer(t)
	ctx := context.Background()
	pending, err := e.DB.PendingAdminRequests(ctx)
	if err != nil || len(pending) < 2 {
		t.Fatalf("pending = %d, %v", len(pending), err)
	}
	// An escalation sent before the reason became mandatory, whose directory
	// answer was not recorded.
	old := pending[0]
	old.DirReason, old.EscReason, old.Answers = nil, nil, map[string]string{}
	if err := e.DB.UpdateRequest(ctx, &old); err != nil {
		t.Fatal(err)
	}
	// A request created by an importer.
	now := e.Clock.Now()
	imp := &store.Request{UserEmail: "imported.user@example.com", Status: domain.ReqDraft, Origin: "MIGRATION", Duration: "1M"}
	if err := e.DB.CreateRequest(ctx, imp); err != nil {
		t.Fatal(err)
	}
	imp.Status, imp.EscalatedAt = domain.ReqPendingAdmin, &now
	if err := e.DB.UpdateRequest(ctx, imp); err != nil {
		t.Fatal(err)
	}

	code, body := get(t, ts, "alex.martin@example.com", "/admin")
	if code != 200 {
		t.Fatalf("HTTP %d", code)
	}
	card := func(id int64) string {
		_, rest, ok := strings.Cut(body, fmt.Sprintf(`data-request="%d"`, id))
		if !ok {
			t.Fatalf("no card for request %d", id)
		}
		c, _, _ := strings.Cut(rest, "</article>")
		return c
	}
	for name, tc := range map[string]struct {
		id        int64
		want, not []string
	}{
		"with reason": {pending[1].ID,
			[]string{`data-dir-answer="reason"`, template.HTMLEscapeString(*pending[1].DirReason), `<span class="user-text">` + template.HTMLEscapeString(*pending[1].EscReason)},
			[]string{`data-dir-answer="none"`, "Not provided"}},
		"old escalation": {old.ID,
			[]string{`data-dir-answer="none">No directory answer recorded<`, `Reason:</span> <span class="text-faint">Not provided</span>`},
			[]string{"alert--ko", "Imported"}},
		"imported": {imp.ID,
			[]string{`data-dir-answer="none">Imported<`, "Not provided · Not provided · Not provided"},
			[]string{"alert--ko", "No directory answer recorded"}},
	} {
		c := card(tc.id)
		for _, w := range tc.want {
			if !strings.Contains(c, w) {
				t.Errorf("%s: %q missing in\n%s", name, w, c)
			}
		}
		for _, n := range tc.not {
			if strings.Contains(c, n) {
				t.Errorf("%s: unexpected %q", name, n)
			}
		}
	}
	if strings.Contains(card(old.ID), ":</span> </li>") {
		t.Error("empty form answer displayed as a blank")
	}
}

// "Assign / reserve" through the API and the pages: a current holder is
// reserved (no error), the user page shows "Reserved by <admin>" instead of
// the removal date, the inventory has the filter and the badge data, the
// observability page the tile, and a transfer to a holder is refused.
func TestAdminReservationPages(t *testing.T) {
	ts, _ := newServer(t)
	const admin, holder = "alex.martin@example.com", "olivia.brown@example.com"
	post := func(path, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: auth.DevCookie, Value: admin})
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var v map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&v)
		return resp.StatusCode, v
	}
	if _, body := get(t, ts, holder, "/"); !strings.Contains(body, "Removal if unused") || strings.Contains(body, "Reserved by") {
		t.Fatal("standard license: the removal date must be shown")
	}
	if _, body := get(t, ts, admin, "/admin"); !strings.Contains(body, "Assign / reserve a license") ||
		!strings.Contains(body, "already holds a license") || strings.Contains(body, "Assign a license") {
		t.Error("admin page: action not renamed or help text missing")
	}

	code, v := post("/api/admin/assign", `{"email": "`+holder+`", "duration": "3M"}`)
	if a, _ := v["assignment"].(map[string]any); code != 200 || v["outcome"] != "ADMIN_RESERVED" || a["adminReserved"] != true || a["adminReservedBy"] != admin {
		t.Fatalf("assign / reserve on a holder: HTTP %d %v", code, v)
	}
	_, body := get(t, ts, holder, "/")
	if !strings.Contains(body, "Reserved by Alex Martin") || strings.Contains(body, "Removal if unused") || strings.Contains(body, "Use it or lose it") {
		t.Error("user page of a reserved license: want \"Reserved by Alex Martin\" instead of the purge date")
	}
	if code, v = post("/api/admin/inventory", `{"adminReserved": true}`); code != 200 || v["total"] != 1.0 {
		t.Fatalf("reserved-by-admin filter: HTTP %d %v", code, v)
	}
	if row := v["rows"].([]any)[0].(map[string]any); row["userEmail"] != holder || row["adminReserved"] != true {
		t.Fatalf("inventory row = %v", row)
	}
	if _, body = get(t, ts, admin, "/observability"); !strings.Contains(body, `id="kpi-admin-reserved"><div class="kpi__label">Reserved by admin</div><div class="kpi__value">1</div>`) {
		t.Error("observability: tile \"Reserved by admin\" missing or wrong")
	}
	code, v = post("/api/admin/transfer", `{"from": "ethan.clark@example.com", "to": "`+holder+`", "duration": "1M"}`)
	if msg, _ := v["error"].(string); code != http.StatusConflict || !strings.Contains(msg, "Assign / reserve") {
		t.Fatalf("transfer to a holder: HTTP %d %v", code, v)
	}
}

// Re-date from external grants: super administrators only; a plain call is a
// dry run whatever its body, the apply is another route that needs the
// confirmed number of changes.
func TestRedateAPI(t *testing.T) {
	ts, e := newServer(t)
	ctx := context.Background()
	const admin, super, adopted = "alex.martin@example.com", "super.admin@example.com", "ada.adopted@example.com"
	post := func(user, path, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: auth.DevCookie, Value: user})
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var v map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&v)
		return resp.StatusCode, v
	}

	// Without any external grant (the default): harmless, and it says so.
	code, v := post(super, "/api/super/redate", "")
	if code != 200 || v["applied"] != false || v["grants"] != 0.0 || v["changed"] != 0.0 || v["scope"] == "" || len(v["projection"].([]any)) != 15 {
		t.Fatalf("dry run without grants: HTTP %d %v", code, v)
	}

	// One adopted license whose external grant is imported afterwards.
	cur, err := e.DB.CurrentSubscription(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := e.Clock.Now()
	lic := store.Assignment{UserEmail: adopted, SubscriptionID: cur.ID, Source: domain.SourceReconciled, Duration: "1M",
		AssignedAt: now.AddDate(0, 0, -2), ExpiresAt: now.AddDate(0, 1, 0), LastUsageAt: &now, BackportedAt: &now}
	if err := e.DB.InsertAssignment(ctx, &lic); err != nil {
		t.Fatal(err)
	}
	if err := e.DB.UpsertExternalGrant(ctx, store.ExternalGrant{UserEmail: adopted, AssignedAt: now.AddDate(0, -5, 0),
		ExpiresAt: now.AddDate(0, 0, -1), Duration: "3M"}); err != nil {
		t.Fatal(err)
	}
	duration := func() domain.Duration {
		t.Helper()
		a, err := e.DB.ActiveAssignment(ctx, adopted)
		if err != nil {
			t.Fatal(err)
		}
		return a.Duration
	}

	// Refused to users and to administrators who are not super administrators.
	for _, user := range []string{"jane.doe@example.com", admin} {
		for _, call := range [][2]string{{"/api/super/redate", ""}, {"/api/super/redate/apply", `{"expected": 1}`}} {
			if code, _ := post(user, call[0], call[1]); code != http.StatusForbidden {
				t.Errorf("%s %s: HTTP %d, want 403", user, call[0], code)
			}
		}
	}
	// A plain call never applies, even when its body asks for it.
	for _, body := range []string{"", `{}`, `{"apply": true, "expected": 1}`} {
		code, v = post(super, "/api/super/redate", body)
		day0 := v["projection"].([]any)[0].(map[string]any)
		if code != 200 || v["applied"] != false || v["changed"] != 1.0 || day0["new"].(map[string]any)["expired"] != 1.0 ||
			day0["current"].(map[string]any)["expired"] != 0.0 {
			t.Fatalf("dry run %q: HTTP %d %v", body, code, v)
		}
	}
	// The apply needs the confirmed number of changes, and the right one.
	if code, _ = post(super, "/api/super/redate/apply", `{}`); code != http.StatusBadRequest {
		t.Errorf("apply without expected: HTTP %d, want 400", code)
	}
	if code, _ = post(super, "/api/super/redate/apply", `{"expected": 2}`); code != http.StatusConflict {
		t.Errorf("apply with a stale number: HTTP %d, want 409", code)
	}
	if duration() != "1M" {
		t.Fatal("the license was re-dated by a dry run or a refused apply")
	}
	if code, v = post(super, "/api/super/redate/apply", `{"expected": 1}`); code != 200 || v["applied"] != true || v["changed"] != 1.0 || duration() != "3M" {
		t.Fatalf("apply: HTTP %d %v, duration %s", code, v, duration())
	}
	if code, v = post(super, "/api/super/redate", ""); code != 200 || v["changed"] != 0.0 || v["unchanged"] != 1.0 {
		t.Fatalf("dry run after the apply: HTTP %d %v", code, v)
	}

	// The panel is shown to super administrators only.
	const panel = `id="redate-dry-run"`
	if _, body := get(t, ts, super, "/observability"); !strings.Contains(body, panel) {
		t.Error("observability: re-date panel missing for a super administrator")
	}
	if _, body := get(t, ts, admin, "/observability"); strings.Contains(body, panel) {
		t.Error("observability: re-date panel shown to an administrator")
	}
}
