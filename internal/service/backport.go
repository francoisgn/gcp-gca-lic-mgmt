package service

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/directory"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/domain"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/gcp"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/store"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/telemetry"
)

// Back-port: adopt a license that exists in Google but not in the database
// (GOOGLE_ONLY deviation) — typically a license assigned by the previous tool
// or directly in the console. Google is the source of truth, so the license is
// kept; the portal only takes over its management:
//
//   - the enterprise directory is checked first. A technical failure stops
//     the back-port (the deviation stays open, try again later); an unknown or
//     non-eligible user is back-ported and flagged "not eligible" in the
//     inventory: administrators decide;
//   - the dates come from the best known source (see backportDates): the
//     external grant of the user when the deployment provides one, otherwise
//     Google's assignment time with expiry = default duration from the
//     back-port. Google's last usage is kept: the 7-day usage rule applies at
//     once, without exception;
//   - the user joins the IAM bundle group (best effort, the 3-hourly
//     reconciliation catches up); no e-mail is sent.

// BackportBatch is the number of deviations one "Back-port all" handles.
const BackportBatch = 200

// BackportUnavailable is returned when the directory does not answer.
const BackportUnavailable = "The enterprise directory is unavailable: nothing was back-ported. Try again in a few minutes."

// errGone: the user is not licensed in Google anymore (the next refresh
// closes the deviation as self-healed).
var errGone = errors.New("not licensed in Google anymore")

// backportOne creates the database record of a Google license after a
// directory check, and resolves the deviation. flagged = back-ported but not
// eligible today (or unknown in the directory).
func (s *Service) backportOne(ctx context.Context, admin string, d store.Deviation, gu gcp.LicensedUser) (flagged bool, err error) {
	lctx, cancel := context.WithTimeout(telemetry.WithKind(ctx, telemetry.KindAdmin), 2*s.Cfg.DirectoryTimeout)
	acc, lerr := s.Directory.Lookup(lctx, d.UserEmail)
	cancel()
	var check store.DirectoryCheck
	switch {
	case directory.IsNotFound(lerr):
		check = store.DirectoryCheck{Result: CheckIneligible, IneligibleReason: "Account not found in the enterprise directory."}
	case lerr != nil:
		slog.Warn("back-port stopped: enterprise directory unavailable", "email", d.UserEmail, "err", lerr)
		return false, &UserError{Status: http.StatusServiceUnavailable, Msg: BackportUnavailable}
	default:
		check = store.DirectoryCheck{Result: CheckOK, Status: acc.Status, Site: acc.Site, BusinessUnit: acc.BusinessUnit, RoleCode: acc.RoleCode}
		ok, reason, err := s.eligible(ctx, d.UserEmail, acc)
		if err != nil {
			return false, err
		}
		if !ok {
			check.Result, check.IneligibleReason = CheckIneligible, reason
		}
	}

	now := s.Now()
	grant, err := s.DB.ExternalGrant(ctx, d.UserEmail)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return false, err
	}
	dates := backportDates(grant, gu, s.Policy.DefaultDuration, now)
	a := &store.Assignment{UserEmail: d.UserEmail, SubscriptionID: d.SubscriptionID, Source: domain.SourceReconciled,
		AssignedBy: &admin, Duration: dates.Duration, AssignedAt: dates.AssignedAt,
		ExpiresAt: dates.ExpiresAt, LastUsageAt: gu.RecentUsage, BackportedAt: &now,
		Site: nonEmpty(check.Site), BusinessUnit: nonEmpty(check.BusinessUnit), RoleCode: nonEmpty(check.RoleCode)}
	err = s.DB.Tx(ctx, func(q store.Q) error {
		if err := q.InsertAssignment(ctx, a); err != nil {
			if store.IsUniqueViolation(err) {
				return conflict("%s already has an active record.", d.UserEmail)
			}
			return err
		}
		if err := q.SetDirectoryCheck(ctx, a.ID, check, now); err != nil {
			return err
		}
		return q.ResolveDeviation(ctx, d.ID, domain.ResolveBackport, admin, now)
	})
	if err != nil {
		return false, err
	}
	cctx, ccancel := context.WithTimeout(telemetry.WithKind(ctx, telemetry.KindAdmin), s.Cfg.JobCallTimeout)
	if gerr := s.Credentials.Grant(cctx, d.UserEmail); gerr != nil && !shadowSkipped(gerr) {
		slog.Warn("back-port: IAM bundle grant failed (reconciliation will retry)", "email", d.UserEmail, "err", gerr)
	}
	ccancel()
	_ = s.DB.Audit(ctx, admin, "deviation.backport", d.UserEmail, map[string]any{
		"deviation": d.ID, "directory": check.Result, "reason": check.IneligibleReason,
		"dates_source": dates.Source, "assigned_at": dates.AssignedAt.UTC().Format(time.RFC3339),
		"expires_at": dates.ExpiresAt.UTC().Format(time.RFC3339)})
	return check.Result == CheckIneligible, nil
}

// Source of the dates of a back-ported license (audit detail "dates_source").
const (
	DatesSourceExternal = "external" // external grant of the user
	DatesSourceGoogle   = "google"   // assignment time reported by Google
	DatesSourceDefault  = "default"  // nothing known: the back-port time
)

// licenseDates are the dates the database records for an adopted license.
type licenseDates struct {
	AssignedAt time.Time
	ExpiresAt  time.Time
	Duration   domain.Duration
	Source     string // DatesSource*
}

// backportDates chooses the dates of a back-ported license from the best
// known source, in order:
//
//  1. the external grant of the user (nil when the deployment provides none):
//     assignment, expiry and duration are taken as they are, even when the
//     expiry is already passed — the next purge then removes the license;
//  2. Google's assignment time, with the default duration counted from the
//     back-port. Google resets this time whenever the order is replaced, so
//     it may be more recent than the real grant;
//  3. the back-port time, when Google reports no usable assignment time.
//
// From then on the database dates are the reference of the purge: they are
// never read from Google again.
func backportDates(grant *store.ExternalGrant, gu gcp.LicensedUser, def domain.Duration, now time.Time) licenseDates {
	if grant != nil {
		return licenseDates{AssignedAt: grant.AssignedAt, ExpiresAt: grant.ExpiresAt, Duration: grant.Duration, Source: DatesSourceExternal}
	}
	dates := licenseDates{AssignedAt: gu.AssignTime, ExpiresAt: def.AddTo(now), Duration: def, Source: DatesSourceGoogle}
	if gu.AssignTime.IsZero() || gu.AssignTime.After(now) {
		dates.AssignedAt, dates.Source = now, DatesSourceDefault
	}
	return dates
}

// licensedUser finds a user in the Google list of a subscription.
func (s *Service) licensedUser(ctx context.Context, subscriptionID, email string) (gcp.LicensedUser, error) {
	actx, cancel := s.jobCtx(ctx, telemetry.KindAdmin)
	defer cancel()
	users, err := s.Licensing.Enumerate(actx, subscriptionID)
	if err != nil {
		return gcp.LicensedUser{}, err
	}
	for _, u := range users {
		if u.Email == email {
			return u, nil
		}
	}
	return gcp.LicensedUser{}, errGone
}

// BackportResult sums up a "Back-port all".
type BackportResult struct {
	Backported int `json:"backported"` // eligible today
	Flagged    int `json:"flagged"`    // back-ported, flagged not eligible / unknown in the directory
	Pending    int `json:"pending"`    // directory unavailable: still open, try again
	Skipped    int `json:"skipped"`    // not licensed in Google anymore / already in the portal
	Remaining  int `json:"remaining"`  // Google-only deviations still open
}

// BackportAll back-ports up to BackportBatch open GOOGLE_ONLY deviations
// (oldest first): one Google listing per subscription, directory calls in
// parallel (policy directory_recheck.concurrency). Once the directory fails,
// the rest of the batch is left pending without calling it again.
func (s *Service) BackportAll(ctx context.Context, admin string) (*BackportResult, error) {
	open, err := s.DB.OpenDeviations(ctx)
	if err != nil {
		return nil, err
	}
	var todo []store.Deviation
	for _, d := range open {
		if d.Kind == domain.DeviationGoogleOnly && len(todo) < BackportBatch {
			todo = append(todo, d)
		}
	}
	google := map[string]map[string]gcp.LicensedUser{} // subscription -> email -> user
	for _, d := range todo {
		if _, ok := google[d.SubscriptionID]; ok {
			continue
		}
		actx, cancel := s.jobCtx(ctx, telemetry.KindAdmin)
		users, err := s.Licensing.Enumerate(actx, d.SubscriptionID)
		cancel()
		if err != nil {
			return nil, err
		}
		byEmail := make(map[string]gcp.LicensedUser, len(users))
		for _, u := range users {
			byEmail[u.Email] = u
		}
		google[d.SubscriptionID] = byEmail
	}

	res := &BackportResult{}
	var directoryDown atomic.Bool
	var mu sync.Mutex
	count := func(n *int) { mu.Lock(); *n++; mu.Unlock() }
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(max(s.Policy.DirectoryRecheck.Concurrency, 1)) // gentle with the directory
	for _, d := range todo {
		g.Go(func() error {
			gu, ok := google[d.SubscriptionID][d.UserEmail]
			if !ok {
				count(&res.Skipped)
				return nil
			}
			if directoryDown.Load() {
				count(&res.Pending)
				return nil
			}
			flagged, err := s.backportOne(gctx, admin, d, gu)
			var ue *UserError
			switch {
			case errors.As(err, &ue) && ue.Status == http.StatusServiceUnavailable:
				directoryDown.Store(true)
				count(&res.Pending)
			case errors.As(err, &ue) && ue.Status == http.StatusConflict:
				count(&res.Skipped)
			case err != nil:
				return err // database error: stop
			case flagged:
				count(&res.Flagged)
			default:
				count(&res.Backported)
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	googleOnly := 0
	for _, d := range open {
		if d.Kind == domain.DeviationGoogleOnly {
			googleOnly++
		}
	}
	res.Remaining = googleOnly - res.Backported - res.Flagged
	s.pool.Invalidate()
	_ = s.DB.Audit(ctx, admin, "deviation.backport_all", "", map[string]any{
		"backported": res.Backported, "flagged": res.Flagged, "pending": res.Pending, "skipped": res.Skipped})
	return res, nil
}

// nonEmpty returns nil for an empty string.
func nonEmpty(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}
