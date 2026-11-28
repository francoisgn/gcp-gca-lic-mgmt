package config

import (
	"bytes"
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// Settings mirrors config/settings.yaml (production) and
// config/settings.dev.yaml (local development): the NON-secret connection
// details of the integrations, versioned in git.
//
// Secrets never appear in these files. Each `*_secret_env` key names the
// environment variable holding the secret; on Cloud Run that variable is
// filled from Secret Manager (see deploy/terraform/secrets.tf).
//
// Precedence: environment variable > settings file > built-in default.
type Settings struct {
	Directory DirectorySettings `yaml:"directory"`
	Tracker   TrackerSettings   `yaml:"tracker"`
	Mail      MailSettings      `yaml:"mail"`
}

// DirectorySettings describes how to reach the enterprise directory.
type DirectorySettings struct {
	Mode    string        `yaml:"mode"`     // http | simulated
	BaseURL string        `yaml:"base_url"` // e.g. https://directory.example.com/api
	Timeout time.Duration `yaml:"timeout"`  // per lookup when a user waits
	Lookup  struct {
		// Path of the lookup. "{email}" is replaced by the escaped e-mail
		// (/v1/accounts/{email}); otherwise the e-mail goes in EmailParam.
		Path       string `yaml:"path"`
		EmailParam string `yaml:"email_param"`
		// ExistsField: field that must not be empty in the answer, otherwise
		// the account is "not found" (directories answering 200 + empty result).
		ExistsField string `yaml:"exists_field"`
		// StatusOKValues: raw status values (case-insensitive) meaning an
		// active account; empty = the directory answers OK / KO itself.
		StatusOKValues []string `yaml:"status_ok_values"`
	} `yaml:"lookup"`
	Auth struct {
		Type      string `yaml:"type"`       // bearer | header | none | oauth2
		Header    string `yaml:"header"`     // header name when type = header (e.g. X-API-Key)
		SecretEnv string `yaml:"secret_env"` // env var holding the key (from Secret Manager)
		// OAuth2 client-credentials grant, used when type = oauth2. Without
		// token_url the static key of secret_env is sent as bearer token.
		OAuth2 struct {
			TokenURL        string            `yaml:"token_url"`
			ClientID        string            `yaml:"client_id"`
			ClientSecretEnv string            `yaml:"client_secret_env"` // env var holding the client secret (from Secret Manager)
			Scopes          []string          `yaml:"scopes"`
			Params          map[string]string `yaml:"params"`        // extra form parameters of the token request
			AuthStyle       string            `yaml:"auth_style"`    // header (HTTP Basic) | body
			ExpiryMargin    time.Duration     `yaml:"expiry_margin"` // renew this long before the expiry
			Timeout         time.Duration     `yaml:"timeout"`       // of one token request
		} `yaml:"oauth2"`
	} `yaml:"auth"`
	// Fields maps the JSON answer of the directory to the portal model.
	// Dotted paths reach nested objects ("profile.roleCode").
	Fields    DirectoryFields `yaml:"fields"`
	Simulator struct {
		FailureRate float64       `yaml:"failure_rate"`
		MaxLatency  time.Duration `yaml:"max_latency"`
	} `yaml:"simulator"`
	// RoleCode: optional second call resolving the role code from a key of
	// the person answer. Empty path = the role code is read in the person
	// answer (fields.role_code).
	RoleCode DirectoryRoleCode `yaml:"role_code"`
	// Cache: answers kept in memory (found accounts only). ttl 0 = no cache.
	Cache struct {
		TTL        time.Duration `yaml:"ttl"`
		MaxEntries int           `yaml:"max_entries"`
	} `yaml:"cache"`
}

// DirectoryRoleCode describes the optional role code lookup.
type DirectoryRoleCode struct {
	BaseURL  string `yaml:"base_url"`  // default: directory.base_url
	Path     string `yaml:"path"`      // "{key}" is replaced by the escaped key, otherwise the key goes in KeyParam
	KeyParam string `yaml:"key_param"` // query parameter when the path has no {key}
	KeyField string `yaml:"key_field"` // field of the person answer holding the key
	Field    string `yaml:"field"`     // field of the second answer holding the role code
}

// DirectoryOAuth2 is the resolved OAuth2 client-credentials configuration.
type DirectoryOAuth2 struct {
	TokenURL     string
	ClientID     string
	ClientSecret string
	Scopes       []string
	Params       map[string]string
	AuthStyle    string // header | body
	ExpiryMargin time.Duration
	Timeout      time.Duration
}

// DirectoryFields are the JSON field names of a directory answer.
type DirectoryFields struct {
	Status       string `yaml:"status"`
	Site         string `yaml:"site"`
	BusinessUnit string `yaml:"business_unit"`
	RoleCode     string `yaml:"role_code"`
}

// TrackerSettings describes where user feedback is forwarded.
type TrackerSettings struct {
	Mode   string `yaml:"mode"` // gitlab | jira | log
	GitLab struct {
		BaseURL        string   `yaml:"base_url"`
		Project        string   `yaml:"project"` // numeric id or group/project
		Labels         []string `yaml:"labels"`
		TokenSecretEnv string   `yaml:"token_secret_env"`
	} `yaml:"gitlab"`
	Jira struct {
		BaseURL        string   `yaml:"base_url"`
		User           string   `yaml:"user"`
		Project        string   `yaml:"project"`
		IssueType      string   `yaml:"issue_type"`
		Labels         []string `yaml:"labels"`
		TokenSecretEnv string   `yaml:"token_secret_env"`
	} `yaml:"jira"`
}

// MailSettings describes the e-mail transport.
type MailSettings struct {
	Mode string `yaml:"mode"` // smtp | log
	From string `yaml:"from"`
	SMTP struct {
		Host              string `yaml:"host"`
		Port              int    `yaml:"port"`
		User              string `yaml:"user"`
		PasswordSecretEnv string `yaml:"password_secret_env"`
	} `yaml:"smtp"`
}

// LoadSettings parses a settings file (strict: unknown keys are errors). A
// missing file yields empty settings (built-in defaults apply).
func LoadSettings(path string) (*Settings, error) {
	s := &Settings{}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read settings file: %w", err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(s); err != nil {
		return nil, fmt.Errorf("parse settings file %s: %w", path, err)
	}
	return s, nil
}

// or returns the first non-empty string.
func or(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// orDuration returns v when set, def otherwise.
func orDuration(v, def time.Duration) time.Duration {
	if v > 0 {
		return v
	}
	return def
}
