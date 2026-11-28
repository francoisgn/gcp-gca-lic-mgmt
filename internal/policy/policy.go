// Package policy loads the business rules that are expected to change without
// code changes: allowed durations, eligibility rules applied to the
// enterprise directory answer, the questions of the "usage details" step and
// the links displayed in the UI and e-mails. File: config/policy.yaml.
package policy

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/domain"
)

// DurationOption is one selectable license duration.
type DurationOption struct {
	Code  domain.Duration `yaml:"code" json:"code"`
	Label string          `yaml:"label" json:"label"`
}

// Question is one field of the "usage details" step. Questions are rendered
// one after the other: answering a question unlocks the next one.
type Question struct {
	ID        string   `yaml:"id" json:"id"`
	Label     string   `yaml:"label" json:"label"`
	Help      string   `yaml:"help" json:"help,omitempty"`
	Type      string   `yaml:"type" json:"type"` // select | text | textarea
	Options   []string `yaml:"options" json:"options,omitempty"`
	Required  bool     `yaml:"required" json:"required"`
	MinLength int      `yaml:"min_length" json:"minLength,omitempty"`
	MaxLength int      `yaml:"max_length" json:"maxLength,omitempty"`
}

// Eligibility drives the automatic approval after the directory lookup.
type Eligibility struct {
	// AccountStatuses accepted as "account OK" (default: ["OK"]).
	AccountStatuses []string `yaml:"account_statuses"`
	// RoleCodePattern is the expected format of the role code. The list of role
	// codes authorized for automatic approval is NOT here: it is a database
	// table managed by administrators (Admin → Role codes).
	RoleCodePattern string `yaml:"role_code_pattern"`
	// AllowedBusinessUnits restricts auto-approval to some business units.
	// Empty means "any business unit".
	AllowedBusinessUnits []string `yaml:"allowed_business_units"`

	roleRe *regexp.Regexp
}

// Accounts tells internal accounts from external ones.
type Accounts struct {
	// ExternalSuffix identifies external accounts by the end of the local part
	// of the e-mail (with ".external": name.external@example.com); empty = no
	// account is external. External accounts are never approved automatically
	// (an administrator can still approve them).
	ExternalSuffix string `yaml:"external_suffix"`
}

// Recheck drives the nightly directory re-check of active licenses.
type Recheck struct {
	Enabled     *bool `yaml:"enabled"` // nil = enabled
	MaxPerRun   int   `yaml:"max_per_run"`
	Concurrency int   `yaml:"concurrency"`
}

// On reports whether the re-check is enabled (default: yes).
func (r Recheck) On() bool { return r.Enabled == nil || *r.Enabled }

// Links are external URLs displayed in the UI and in e-mails. Every link is
// optional: an empty link is simply not rendered. A non-empty link must be an
// absolute https URL outside the documentation placeholder domains (see
// validate).
type Links struct {
	Training        string `yaml:"training"`          // Gemini Code Assist training
	AIUsageTraining string `yaml:"ai_usage_training"` // company responsible-AI training
	VSCodeGuide     string `yaml:"vscode_guide"`
	UsagePolicy     string `yaml:"usage_policy"`
	Support         string `yaml:"support"`
	// UserGuide is linked from the footer of every user e-mail and from the
	// "Help" entry of the top bar.
	UserGuide string `yaml:"user_guide"`
	// AdminGuide is shown to administrators only: top bar and escalation e-mail.
	AdminGuide string `yaml:"admin_guide"`
}

// placeholderDomains are reserved for documentation (RFC 2606): a link
// pointing to one of them (or to a subdomain) is a value that was never
// replaced by the real one.
var placeholderDomains = []string{"example.com", "example.org", "example.net"}

// validate trims the links and rejects the non-empty ones that are not an
// absolute https URL or that point to a placeholder domain.
func (l *Links) validate() error {
	for _, f := range []struct {
		key   string
		value *string
	}{
		{"training", &l.Training}, {"ai_usage_training", &l.AIUsageTraining}, {"vscode_guide", &l.VSCodeGuide},
		{"usage_policy", &l.UsagePolicy}, {"support", &l.Support},
		{"user_guide", &l.UserGuide}, {"admin_guide", &l.AdminGuide},
	} {
		*f.value = strings.TrimSpace(*f.value)
		if *f.value == "" {
			continue
		}
		u, err := url.Parse(*f.value)
		if err != nil {
			return fmt.Errorf("links.%s: invalid URL: %w", f.key, err)
		}
		host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
		if u.Scheme != "https" || host == "" {
			return fmt.Errorf("links.%s: %q is not an absolute https URL", f.key, *f.value)
		}
		// net/url checks that the port is made of digits, not its range.
		if port := u.Port(); port != "" {
			if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
				return fmt.Errorf("links.%s: %q has an invalid port (1 to 65535)", f.key, *f.value)
			}
		}
		for _, d := range placeholderDomains {
			if host == d || strings.HasSuffix(host, "."+d) {
				return fmt.Errorf("links.%s: %q points to the placeholder domain %s; set the real URL or leave the link empty", f.key, *f.value, d)
			}
		}
	}
	return nil
}

// Policy is the parsed policy file.
type Policy struct {
	Durations         []DurationOption `yaml:"durations"`
	DefaultDuration   domain.Duration  `yaml:"default_duration"`
	UnusedDays        int              `yaml:"unused_days"`
	BufferMaxAttempts int              `yaml:"buffer_max_attempts"`
	Accounts          Accounts         `yaml:"accounts"`
	Eligibility       Eligibility      `yaml:"eligibility"`
	DirectoryRecheck  Recheck          `yaml:"directory_recheck"`
	// Notifications enables / disables each e-mail event (all enabled by default).
	Notifications map[string]bool `yaml:"notifications"`
	Questions     []Question      `yaml:"questions"`
	Links         Links           `yaml:"links"`
}

// Notify reports whether an e-mail event is enabled.
func (p *Policy) Notify(event string) bool {
	enabled, set := p.Notifications[event]
	return !set || enabled
}

// IsExternal reports whether an e-mail belongs to an external account.
func (p *Policy) IsExternal(email string) bool {
	suffix := strings.ToLower(p.Accounts.ExternalSuffix)
	local, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(email)), "@")
	return suffix != "" && strings.HasSuffix(local, suffix)
}

// Load reads and validates the policy file.
func Load(path string) (*Policy, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read policy file: %w", err)
	}
	return Parse(raw)
}

// Parse builds a Policy from YAML content and applies defaults.
func Parse(raw []byte) (*Policy, error) {
	var p Policy
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true) // a typo in a key is an error, not a silent default
	if err := dec.Decode(&p); err != nil && err != io.EOF {
		return nil, fmt.Errorf("parse policy file: %w", err)
	}
	if p.DirectoryRecheck.MaxPerRun <= 0 {
		p.DirectoryRecheck.MaxPerRun = 2000
	}
	if p.DirectoryRecheck.Concurrency <= 0 {
		p.DirectoryRecheck.Concurrency = 4
	}
	if len(p.Durations) == 0 {
		for _, c := range []string{"7d", "1M", "3M", "6M", "1Y"} {
			p.Durations = append(p.Durations, DurationOption{Code: domain.Duration(c)})
		}
	}
	for i, d := range p.Durations {
		if _, err := domain.ParseDuration(string(d.Code)); err != nil {
			return nil, err
		}
		if d.Label == "" {
			p.Durations[i].Label = d.Code.Label()
		}
	}
	if p.DefaultDuration == "" {
		p.DefaultDuration = p.Durations[0].Code
	}
	if p.UnusedDays <= 0 {
		p.UnusedDays = 7
	}
	if p.BufferMaxAttempts <= 0 {
		p.BufferMaxAttempts = 30
	}
	if len(p.Eligibility.AccountStatuses) == 0 {
		p.Eligibility.AccountStatuses = []string{"OK"}
	}
	if p.Eligibility.RoleCodePattern == "" {
		p.Eligibility.RoleCodePattern = `^[0-9a-fA-F]{8}$`
	}
	var err error
	if p.Eligibility.roleRe, err = regexp.Compile(p.Eligibility.RoleCodePattern); err != nil {
		return nil, fmt.Errorf("eligibility.role_code_pattern: %w", err)
	}
	if err := p.Links.validate(); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, q := range p.Questions {
		if q.ID == "" || seen[q.ID] {
			return nil, fmt.Errorf("question ids must be unique and non-empty (got %q)", q.ID)
		}
		seen[q.ID] = true
		switch q.Type {
		case "select", "text", "textarea":
		default:
			return nil, fmt.Errorf("question %q: unsupported type %q", q.ID, q.Type)
		}
	}
	return &p, nil
}

// AllowsDuration reports whether a duration code is offered.
func (p *Policy) AllowsDuration(d domain.Duration) bool {
	for _, o := range p.Durations {
		if o.Code == d {
			return true
		}
	}
	return false
}

// ValidateAnswers checks the "usage details" answers against the questions.
// It returns the cleaned answers (unknown keys dropped, values trimmed).
func (p *Policy) ValidateAnswers(in map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for _, q := range p.Questions {
		v := strings.TrimSpace(in[q.ID])
		if v == "" {
			if q.Required {
				return nil, fmt.Errorf("%q is required", q.Label)
			}
			continue
		}
		if q.Type == "select" && !slices.Contains(q.Options, v) {
			return nil, fmt.Errorf("%q: invalid option", q.Label)
		}
		if q.MinLength > 0 && len([]rune(v)) < q.MinLength {
			return nil, fmt.Errorf("%q must be at least %d characters", q.Label, q.MinLength)
		}
		if q.MaxLength > 0 && len([]rune(v)) > q.MaxLength {
			return nil, fmt.Errorf("%q must be at most %d characters", q.Label, q.MaxLength)
		}
		out[q.ID] = v
	}
	return out, nil
}

// Evaluate applies the eligibility rules to a directory answer. It returns
// ok=false and an English reason when the request cannot be auto-approved.
func (e *Eligibility) Evaluate(accountStatus, businessUnit, roleCode string) (ok bool, reason string) {
	if !slices.Contains(e.AccountStatuses, accountStatus) {
		return false, fmt.Sprintf("Your directory account status is %q.", accountStatus)
	}
	if strings.TrimSpace(roleCode) == "" {
		return false, "No role code is set on your directory profile."
	}
	if e.roleRe != nil && !e.roleRe.MatchString(roleCode) {
		return false, "The role code on your directory profile has an unexpected format."
	}
	if len(e.AllowedBusinessUnits) > 0 && !slices.Contains(e.AllowedBusinessUnits, businessUnit) {
		return false, "Your business unit is not eligible for automatic approval."
	}
	return true, ""
}

// ValidRoleCode reports whether a code has the expected format.
func (e *Eligibility) ValidRoleCode(code string) bool {
	return e.roleRe != nil && e.roleRe.MatchString(code)
}
