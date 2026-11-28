package gcp

import (
	"context"
	"errors"
)

// Read-only shadow mode (GCP_READ_ONLY_SHADOW=true): the portal runs next to
// another tool that stays the only writer of the license pool and of the IAM
// bundle group. Every read still goes to Google; every write is refused here,
// at the boundary, so no caller — present or future — can change Google.
//
// A skipped write returns ErrShadowSkipped instead of nil on purpose: callers
// must know that nothing happened in Google, otherwise the database would
// record licenses that do not exist (or close licenses that still do), and
// the reconciliation would report the difference forever.

// ErrShadowSkipped is returned by a write that was not sent to Google because
// the portal runs in read-only shadow mode. It is neither transient nor a
// technical failure: retrying is useless until the mode is switched off.
var ErrShadowSkipped = errors.New("read-only shadow mode: write to Google skipped")

// Shadow operations, as passed to the ShadowHook.
const (
	ShadowAssign   = "license.assign"
	ShadowUnassign = "license.unassign"
	ShadowGrant    = "group.grant"
	ShadowRevoke   = "group.revoke"
)

// ShadowHook is called once per skipped write, before ErrShadowSkipped is
// returned: op is one of the Shadow* constants, target the order (licenses)
// or empty (IAM bundle group), users the e-mails the write was about. It is
// where the log line and the audit entry are written (see cmd/gcalm).
type ShadowHook func(ctx context.Context, op, target string, users []string)

// The wrappers delegate each read explicitly instead of embedding the
// interface: a method added to Licensing or Credentials later does not
// compile here until someone decides whether it is a read or a write.

type shadowLicensing struct {
	next    Licensing
	skipped ShadowHook
}

// ShadowLicensing wraps a Licensing implementation: reads go to Google,
// Assign and Unassign are skipped and reported to the hook.
func ShadowLicensing(next Licensing, skipped ShadowHook) Licensing {
	return &shadowLicensing{next: next, skipped: skipped}
}

func (s *shadowLicensing) ListOrders(ctx context.Context) ([]Order, error) {
	return s.next.ListOrders(ctx)
}

func (s *shadowLicensing) GetPool(ctx context.Context, order string) (Pool, error) {
	return s.next.GetPool(ctx, order)
}

func (s *shadowLicensing) Enumerate(ctx context.Context, order string) ([]LicensedUser, error) {
	return s.next.Enumerate(ctx, order)
}

func (s *shadowLicensing) Assign(ctx context.Context, order string, emails []string) error {
	s.skipped(ctx, ShadowAssign, order, emails)
	return ErrShadowSkipped
}

func (s *shadowLicensing) Unassign(ctx context.Context, order string, emails []string) error {
	s.skipped(ctx, ShadowUnassign, order, emails)
	return ErrShadowSkipped
}

type shadowCredentials struct {
	next    Credentials
	skipped ShadowHook
}

// ShadowCredentials wraps a Credentials implementation: Members still reads
// the group, Grant and Revoke are skipped and reported to the hook.
func ShadowCredentials(next Credentials, skipped ShadowHook) Credentials {
	return &shadowCredentials{next: next, skipped: skipped}
}

func (s *shadowCredentials) Members(ctx context.Context) ([]string, error) {
	return s.next.Members(ctx)
}

func (s *shadowCredentials) Grant(ctx context.Context, email string) error {
	s.skipped(ctx, ShadowGrant, "", []string{email})
	return ErrShadowSkipped
}

func (s *shadowCredentials) Revoke(ctx context.Context, email string) error {
	s.skipped(ctx, ShadowRevoke, "", []string{email})
	return ErrShadowSkipped
}
