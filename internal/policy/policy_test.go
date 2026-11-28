package policy

import (
	"os"
	"strings"
	"testing"
)

func TestRepositoryPolicyFileIsValid(t *testing.T) {
	raw, err := os.ReadFile("../../config/policy.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Durations) != 5 || p.UnusedDays != 7 || !p.AllowsDuration("1Y") || p.AllowsDuration("2Y") {
		t.Fatalf("unexpected policy: %+v", p)
	}
}

func TestDefaultsAndValidation(t *testing.T) {
	p, err := Parse([]byte(`questions: [{id: q, label: Q, type: textarea, required: true, min_length: 5, max_length: 10}]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Durations) != 5 || p.UnusedDays != 7 || p.BufferMaxAttempts != 30 {
		t.Fatalf("defaults not applied: %+v", p)
	}
	if _, err := p.ValidateAnswers(map[string]string{}); err == nil {
		t.Error("missing required answer accepted")
	}
	if _, err := p.ValidateAnswers(map[string]string{"q": "abc"}); err == nil {
		t.Error("too short accepted")
	}
	if _, err := p.ValidateAnswers(map[string]string{"q": "abcdefghijk"}); err == nil {
		t.Error("too long accepted")
	}
	out, err := p.ValidateAnswers(map[string]string{"q": "  hello  ", "unknown": "x"})
	if err != nil || out["q"] != "hello" || len(out) != 1 {
		t.Fatalf("cleaned answers = %v, %v", out, err)
	}
	if _, err := Parse([]byte(`questions: [{id: a, label: A, type: radio}]`)); err == nil {
		t.Error("unsupported question type accepted")
	}
	if _, err := Parse([]byte(`questions: [{id: a, label: A, type: text}, {id: a, label: B, type: text}]`)); err == nil {
		t.Error("duplicate question id accepted")
	}
}

func TestEligibility(t *testing.T) {
	p, err := Parse([]byte(`eligibility: {allowed_business_units: ["412"]}`))
	if err != nil {
		t.Fatal(err)
	}
	e := p.Eligibility
	// The role-code allowlist is a database table (checked by the service).
	cases := []struct {
		status, bu, role string
		ok               bool
	}{
		{"OK", "412", "a3f09c1e", true},
		{"KO", "412", "a3f09c1e", false},
		{"OK", "412", "", false},
		{"OK", "412", "zz", false},
		{"OK", "999", "a3f09c1e", false},
	}
	for _, c := range cases {
		if ok, reason := e.Evaluate(c.status, c.bu, c.role); ok != c.ok || (!ok && reason == "") {
			t.Errorf("%+v: ok=%v reason=%q", c, ok, reason)
		}
	}
	open, _ := Parse([]byte(`{}`))
	if ok, _ := open.Eligibility.Evaluate("OK", "123", "deadbeef"); !ok {
		t.Error("open policy should accept any valid role code")
	}
}

func TestExternalAccountsAndNotifications(t *testing.T) {
	p, err := Parse([]byte("accounts: {external_suffix: \".external\"}\nnotifications: {buffered: false}"))
	if err != nil {
		t.Fatal(err)
	}
	for email, want := range map[string]bool{
		"jane.doe.external@example.com": true, "Jane.Doe.EXTERNAL@example.com": true,
		"jane.doe@example.com": false, "jane.extern@example.com": false, "external@example.com": false,
	} {
		if p.IsExternal(email) != want {
			t.Errorf("IsExternal(%s) != %v", email, want)
		}
	}
	if p.Notify("buffered") || !p.Notify("license_assigned") {
		t.Fatal("Notify")
	}
	if _, err := Parse([]byte("unknown_key: 1")); err == nil {
		t.Fatal("unknown key accepted")
	}
}

// Links are optional; a non-empty one must be an absolute https URL outside
// the placeholder domains, so that a forgotten sample value stops the start.
func TestLinksValidation(t *testing.T) {
	p, err := Parse([]byte(`links: {user_guide: " https://docs.portal.test/guide ", admin_guide: "", support: "https://EXAMPLE.community/x"}`))
	if err != nil {
		t.Fatal(err)
	}
	if p.Links.UserGuide != "https://docs.portal.test/guide" || p.Links.AdminGuide != "" || p.Links.Training != "" {
		t.Fatalf("links = %+v", p.Links)
	}
	// The port is optional; when given it must be a valid one.
	for _, ok := range []string{"https://docs.portal.test:8443/guide", "https://docs.portal.test:65535", "https://docs.portal.test:1/", "https://[2001:db8::1]:8443/guide"} {
		if _, err := Parse([]byte("links: {support: \"" + ok + "\"}")); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, c := range []struct{ key, value, want string }{
		{"training", "http://learning.portal.test/gca", "absolute https URL"},
		{"user_guide", "/guides/user", "absolute https URL"},
		{"user_guide", "docs.portal.test/guide", "absolute https URL"},
		{"admin_guide", "https:///guide", "absolute https URL"},
		{"support", "mailto:support@portal.test", "absolute https URL"},
		{"usage_policy", "https://example.com/policy", "placeholder domain"},
		{"ai_usage_training", "https://learning.example.org/ai", "placeholder domain"},
		{"vscode_guide", "https://Docs.Intranet.Example.NET:8443/x", "placeholder domain"},
		{"admin_guide", "https://example.com./guide", "placeholder domain"},
		{"support", "https://support.portal.test:70000/x", "port"},
		{"support", "https://support.portal.test:0/x", "port"},
		{"support", "https://support.portal.test:99999999999999999999/x", "port"},
	} {
		_, err := Parse([]byte("links: {" + c.key + ": \"" + c.value + "\"}"))
		if err == nil || !strings.Contains(err.Error(), "links."+c.key) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s = %q: error = %v, want %q", c.key, c.value, err, c.want)
		}
	}
}
