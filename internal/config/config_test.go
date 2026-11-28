package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The settings files of the repository must parse strictly.
func TestRepositorySettingsFiles(t *testing.T) {
	for _, f := range []string{"../../config/settings.yaml", "../../config/settings.dev.yaml"} {
		s, err := LoadSettings(f)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if s.Directory.Fields.RoleCode == "" || s.Tracker.Mode == "" || s.Mail.From == "" {
			t.Fatalf("%s: incomplete settings %+v", f, s)
		}
	}
}

// Environment variables override the settings file; secrets come from the
// variable named in the file.
func TestPrecedence(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv("SETTINGS_FILE", "../../config/settings.yaml") // prod-like file
	t.Setenv("ROLES_FILE", "../../config/roles.yaml")
	t.Setenv("DIRECTORY_API_KEY", "from-secret-manager")
	t.Setenv("GITLAB_TOKEN", "test-token")
	t.Setenv("SMTP_PASSWORD", "x")
	t.Setenv("TRACKER_MODE", "log") // env override of the file value (gitlab)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.DirectoryMode != "http" || c.DirectoryURL != "https://directory.example.com/api" || c.DirectoryAPIKey != "from-secret-manager" {
		t.Fatalf("directory = %s %s key=%q", c.DirectoryMode, c.DirectoryURL, c.DirectoryAPIKey)
	}
	if c.TrackerMode != "log" || c.GitLabProject != "platform/gca-license-portal" || c.GitLabToken != "test-token" {
		t.Fatalf("tracker = %s %s", c.TrackerMode, c.GitLabProject)
	}
	if c.DirectoryFields.RoleCode != "roleCode" || c.DirectoryTimeout.String() != "5s" {
		t.Fatalf("fields = %+v timeout=%v", c.DirectoryFields, c.DirectoryTimeout)
	}
}

func TestMissingDirectoryKeyRejected(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv("SETTINGS_FILE", "../../config/settings.yaml")
	t.Setenv("DIRECTORY_API_KEY", "")
	t.Setenv("TRACKER_MODE", "log")
	t.Setenv("MAIL_MODE", "log")
	if _, err := Load(); err == nil {
		t.Fatal("http directory without key accepted")
	}
}

// The read-only shadow mode is off unless asked for.
func TestReadOnlyShadowDefault(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv("SETTINGS_FILE", "../../config/settings.dev.yaml")
	t.Setenv("GCP_READ_ONLY_SHADOW", "") // not inherited from the caller's environment
	if c, err := Load(); err != nil || c.ReadOnlyShadow {
		t.Fatalf("default: shadow=%v err=%v", c != nil && c.ReadOnlyShadow, err)
	}
	t.Setenv("GCP_READ_ONLY_SHADOW", "true")
	if c, err := Load(); err != nil || !c.ReadOnlyShadow {
		t.Fatalf("GCP_READ_ONLY_SHADOW=true: shadow=%v err=%v", c != nil && c.ReadOnlyShadow, err)
	}
}

// The OAuth2 directory adapter is optional: its settings are read from the
// settings file, the client secret from the environment variable it names.
func TestDirectoryOAuth2Settings(t *testing.T) {
	write := func(body string) {
		t.Helper()
		f := filepath.Join(t.TempDir(), "settings.yaml")
		if err := os.WriteFile(f, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("SETTINGS_FILE", f)
	}
	t.Setenv("APP_ENV", "dev")
	t.Setenv("ROLES_FILE", "../../config/roles.yaml")
	t.Setenv("DIRECTORY_API_KEY", "")
	t.Setenv("DIRECTORY_OAUTH_CLIENT_SECRET", "")

	const full = `
directory:
  mode: http
  base_url: https://directory.example.com/api
  lookup:
    path: /people
    email_param: mail
    exists_field: items.0.id
    status_ok_values: [active]
  auth:
    type: oauth2
    oauth2:
      token_url: https://login.example.com/oauth/token
      client_id: portal
      client_secret_env: MY_CLIENT_SECRET
      scopes: [people.read]
      params: {audience: directory}
      auth_style: body
      expiry_margin: 30s
  role_code:
    path: /positions/{key}
    key_field: items.0.position.id
    field: role.code
  cache:
    ttl: 10m
    max_entries: 500
`
	// The client secret is missing.
	write(full)
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "client_secret_env") {
		t.Fatalf("missing client secret accepted: %v", err)
	}
	t.Setenv("MY_CLIENT_SECRET", "from-secret-manager")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	o := c.DirectoryOAuth2
	if c.DirectoryAuthType != "oauth2" || o.TokenURL != "https://login.example.com/oauth/token" || o.ClientID != "portal" ||
		o.ClientSecret != "from-secret-manager" || o.AuthStyle != "body" || o.ExpiryMargin != 30*time.Second ||
		o.Timeout != 10*time.Second || len(o.Scopes) != 1 || o.Params["audience"] != "directory" {
		t.Fatalf("oauth2 = %+v", o)
	}
	if c.DirectoryRoleCode.Path != "/positions/{key}" || c.DirectoryRoleCode.Field != "role.code" ||
		c.DirectoryExistsField != "items.0.id" || len(c.DirectoryStatusOKValues) != 1 ||
		c.DirectoryCacheTTL != 10*time.Minute || c.DirectoryCacheMaxEntries != 500 {
		t.Fatalf("role code / cache = %+v %v %d", c.DirectoryRoleCode, c.DirectoryCacheTTL, c.DirectoryCacheMaxEntries)
	}

	// A token URL without TLS is refused in production.
	t.Setenv("DIRECTORY_OAUTH_TOKEN_URL", "http://login.example.com/oauth/token")
	if _, err := Load(); err != nil {
		t.Fatalf("http token URL refused in dev: %v", err)
	}
	t.Setenv("APP_ENV", "prod")
	t.Setenv("AUTH_MODE", "iap")
	t.Setenv("IAP_AUDIENCE", "/projects/1/global/backendServices/2")
	t.Setenv("GOOGLE_MODE", "fake")
	t.Setenv("TRACKER_MODE", "log")
	t.Setenv("MAIL_MODE", "log")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "token_url") {
		t.Fatalf("http token URL accepted in prod: %v", err)
	}
	t.Setenv("DIRECTORY_OAUTH_TOKEN_URL", "")
	t.Setenv("APP_ENV", "dev")

	// Without token endpoint, oauth2 falls back to the static key: required.
	write("directory: {mode: http, base_url: https://directory.example.com/api, auth: {type: oauth2}}")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("oauth2 without token_url nor static key accepted: %v", err)
	}
	t.Setenv("DIRECTORY_API_KEY", "static")
	if c, err := Load(); err != nil || c.DirectoryOAuth2.TokenURL != "" || c.DirectoryAPIKey != "static" {
		t.Fatalf("static token fallback: %v", err)
	}

	// An incomplete role code lookup is refused.
	write("directory: {mode: http, base_url: https://directory.example.com/api, role_code: {path: /positions}}")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "role_code") {
		t.Fatalf("incomplete role code lookup accepted: %v", err)
	}
}

// Nothing of the adapter is active by default.
func TestDirectoryExtensionsOffByDefault(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv("SETTINGS_FILE", "../../config/settings.yaml")
	t.Setenv("ROLES_FILE", "../../config/roles.yaml")
	t.Setenv("DIRECTORY_API_KEY", "k")
	t.Setenv("GITLAB_TOKEN", "t")
	t.Setenv("SMTP_PASSWORD", "x")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.DirectoryAuthType != "bearer" || c.DirectoryOAuth2.TokenURL != "" || c.DirectoryRoleCode.Path != "" ||
		c.DirectoryCacheTTL != 0 || c.DirectoryExistsField != "" || len(c.DirectoryStatusOKValues) != 0 {
		t.Fatalf("directory extensions active by default: %+v", c)
	}
}
