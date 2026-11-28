package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/domain"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/store"
)

// Purge is the "purge" job (hourly):
//   - licenses whose requested duration elapsed are removed (EXPIRED);
//   - licenses without usage for policy.unused_days (7) are removed (UNUSED),
//     except the ones reserved by an administrator.
//
// The database is the source of truth of the dates: the assignment and expiry
// dates are only read from it (see purgeReason). Google only provides the last
// usage (recentUsageTime, refreshed by Google within 24h). Released seats are
// given to the waiting list.
func (s *Service) Purge(ctx context.Context) (string, error) {
	cur, err := s.DB.CurrentSubscription(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return "no subscription yet", nil
	}
	if err != nil {
		return "", err
	}
	var expired, unused []store.Assignment
	var failed, skipped int
	err = func() error {
		users, err := s.Licensing.Enumerate(ctx, cur.ID)
		if err != nil {
			return err
		}
		usage := map[string]*time.Time{}
		for _, u := range users {
			usage[u.Email] = u.RecentUsage
		}
		active, err := s.DB.AllActiveAssignments(ctx)
		if err != nil {
			return err
		}
		now := s.Now()
		threshold := time.Duration(s.Policy.UnusedDays) * 24 * time.Hour
		for _, a := range active {
			switch reason, remove := purgeReason(a, usage[a.UserEmail], now, threshold); {
			case !remove:
			case reason == domain.EndExpired:
				expired = append(expired, a)
			default:
				unused = append(unused, a)
			}
		}
		for _, batch := range []struct {
			list   *[]store.Assignment
			reason domain.EndReason
		}{{&expired, domain.EndExpired}, {&unused, domain.EndUnused}} {
			if len(*batch.list) == 0 {
				continue
			}
			emails := make([]string, len(*batch.list))
			for i, a := range *batch.list {
				emails[i] = a.UserEmail
			}
			removed, ko, err := s.unassign(ctx, emails, batch.reason, "system")
			if err != nil {
				return err
			}
			for _, why := range ko {
				if why == shadowNotRemoved {
					skipped++
				} else {
					failed++
				}
			}
			*batch.list = removed
		}
		return nil
	}()
	if err != nil {
		return "", err
	}
	s.notifyRemoved(ctx, expired, domain.EndExpired)
	s.notifyRemoved(ctx, unused, domain.EndUnused)
	if len(expired)+len(unused) > 0 {
		s.kickQueue()
	}
	summary := fmt.Sprintf("expired=%d unused=%d failed=%d", len(expired), len(unused), failed)
	if s.Shadow() {
		// What the purge would have removed: the number to compare with the
		// tool that still owns the removals.
		summary += fmt.Sprintf(" shadow_skipped=%d", skipped)
	}
	return summary, nil
}

// purgeReason applies the purge rule to one active license: whether it must
// be removed at `now`, and why. googleUsage is the last usage reported by
// Google for the user (nil: none); it is the only input not read from the
// database.
//
//   - EXPIRED: the database expiry date is reached;
//   - UNUSED: no activity for `unused` (see lastActivity). A license reserved
//     by an administrator (admin_reserved) is never unused: it ends only at
//     its expiry or by an administrator removal.
func purgeReason(a store.Assignment, googleUsage *time.Time, now time.Time, unused time.Duration) (domain.EndReason, bool) {
	if !a.ExpiresAt.After(now) {
		return domain.EndExpired, true
	}
	if !a.AdminReserved && now.Sub(lastActivity(a, googleUsage)) >= unused {
		return domain.EndUnused, true
	}
	return "", false
}

// lastActivity is the start of the "unused" counter of a license: the most
// recent of the database assignment date, the subscription rollover date
// (migrated_at), the last usage stored in the database and the last usage
// reported by Google.
//
// The rollover date counts as activity on purpose. When an order is replaced,
// Google re-assigns every license in the new order and the last usage it
// reports starts empty again; without this rule, users whose stored usage is
// a few days old would be removed in bulk right after the switch. Accepted
// consequence: an order switch restarts the unused counter of every license.
func lastActivity(a store.Assignment, googleUsage *time.Time) time.Time {
	last := a.AssignedAt
	for _, t := range []*time.Time{a.MigratedAt, a.LastUsageAt, googleUsage} {
		if t != nil && t.After(last) {
			last = *t
		}
	}
	return last
}

// Housekeeping is the daily cleanup job: technical KPIs retention (10 days),
// job history (30 days) and notification journal (90 days).
func (s *Service) Housekeeping(ctx context.Context) (string, error) {
	now := s.Now()
	calls, err := s.DB.PurgeAPICalls(ctx, now.Add(-s.Cfg.MetricsRetention))
	if err != nil {
		return "", err
	}
	runs, err := s.DB.PurgeJobRuns(ctx, now.AddDate(0, 0, -30))
	if err != nil {
		return "", err
	}
	notifs, err := s.DB.PurgeNotifications(ctx, now.AddDate(0, 0, -90))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("api_calls_deleted=%d job_runs_deleted=%d notifications_deleted=%d", calls, runs, notifs), nil
}
