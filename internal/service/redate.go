package service

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/domain"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/store"
)

// Re-date: give the active adopted licenses the dates of their external
// grant (super administrators).
//
// The back-port dates an adopted license from the external grant of the user
// when there is one (see backportDates). When the grants are imported — or
// corrected — after the back-port, the licenses already adopted keep the
// dates they were given then, usually Google's assignment time, which only
// shows the last order switch. The re-date brings them back in line.
//
// Scope ("eligible"): the active licenses created by a back-port
// (backported_at set) that are not reserved by an administrator. A license
// obtained through the portal has its own, known dates; a reservation carries
// an expiry chosen by an administrator, which is never shortened. An eligible
// license is
//
//   - changed: the user has a grant and the assignment date, the expiry date
//     or the duration of the license differs from it;
//   - unchanged: the user has a grant and the license already carries its
//     dates and duration (back-ported after the import, or already re-dated);
//   - without grant: the user has no row in external_grants.
//
// The dry run (RedateDryRun) only reads. The apply (RedateApply) writes the
// assignment date, the expiry date and the duration to the database and
// nothing else: no call to Google, no e-mail, so it also works in read-only
// shadow mode. It computes from the data of its own transaction, never from
// an earlier dry run, and is idempotent.

// RedateProjectionDays is the horizon of the purge projection of a re-date.
const RedateProjectionDays = 14

// purgeEvery is the schedule of the purge job the projection simulates.
const purgeEvery = time.Hour

// redateSample is the number of changed licenses listed in a report.
const redateSample = 50

// redateAuditChunk is the number of licenses detailed per audit entry: a
// re-date of thousands of licenses is a handful of entries of bounded size.
const redateAuditChunk = 500

// AuditRedate is the audit action of an applied re-date.
const AuditRedate = "license.redate"

// RedateStale is returned when the data changed between the dry run an
// administrator confirmed and the apply.
const RedateStale = "The licenses or the external grants changed since the dry run: nothing was changed. Run the dry run again."

// RedateScope states, in every report, which licenses a re-date considers
// and what the three counts mean.
const RedateScope = "Eligible: active licenses adopted by a back-port and not reserved by an administrator. " +
	"Changed: the user has an external grant and the assignment date, the expiry date or the duration of the license differs from it. " +
	"Unchanged: the license already carries the dates and the duration of its grant. " +
	"Without grant: the user has no external grant; the license keeps its dates."

// PurgeCount is a number of removals by the purge, by end reason.
type PurgeCount struct {
	Expired int `json:"expired"`
	Unused  int `json:"unused"`
}

// RedateDay is one row of the purge projection: the licenses the purge would
// remove on that day with the dates as they are and with the new dates.
type RedateDay struct {
	Day     int        `json:"day"`  // 0: next purge run; d >= 1: see purgeProjection
	From    time.Time  `json:"from"` // start of the window (excluded, except day 0)
	To      time.Time  `json:"to"`   // end of the window (included)
	Current PurgeCount `json:"current"`
	New     PurgeCount `json:"new"`
}

// RedateChange is one license whose dates differ from its external grant.
type RedateChange struct {
	UserEmail     string          `json:"userEmail"`
	AssignedAt    time.Time       `json:"assignedAt"`
	ExpiresAt     time.Time       `json:"expiresAt"`
	Duration      domain.Duration `json:"duration"`
	NewAssignedAt time.Time       `json:"newAssignedAt"`
	NewExpiresAt  time.Time       `json:"newExpiresAt"`
	NewDuration   domain.Duration `json:"newDuration"`
	// RemovedAtOnce: the next purge run would remove the license with the new
	// dates ("EXPIRED" / "UNUSED") while it keeps it with the current ones.
	RemovedAtOnce domain.EndReason `json:"removedAtOnce,omitempty"`

	id int64
}

// RedateReport is the result of a re-date dry run, or of an apply (then it
// describes what was just written).
type RedateReport struct {
	Applied bool      `json:"applied"`
	At      time.Time `json:"at"`
	Scope   string    `json:"scope"` // RedateScope
	// Grants is the number of rows of external_grants; 0 means the deployment
	// provides none: there is nothing to re-date.
	Grants int `json:"grants"`
	// Eligible = Changed + Unchanged + WithoutGrant (see the scope above).
	Eligible     int `json:"eligible"`
	Changed      int `json:"changed"`
	Unchanged    int `json:"unchanged"`
	WithoutGrant int `json:"withoutGrant"`
	// Reserved: active adopted licenses reserved by an administrator, left as
	// they are whatever their grant.
	Reserved int `json:"reserved"`
	// RemovedAtOnce counts the changed licenses the next purge run would
	// remove because of the new dates (it keeps them with the current ones):
	// typically a grant whose expiry is already passed.
	RemovedAtOnce PurgeCount `json:"removedAtOnce"`
	// Projection covers every active license (Active of them), adopted or
	// not: day 0, then RedateProjectionDays days.
	Active     int         `json:"active"`
	UnusedDays int         `json:"unusedDays"`
	Projection []RedateDay `json:"projection"`
	// Changes lists the first changed licenses (removed at once first, then
	// by e-mail), at most redateSample; Changed is the real number.
	Changes []RedateChange `json:"changes"`
}

// redatePlan is a report with every change (the report lists a sample).
type redatePlan struct {
	report  *RedateReport
	changes []RedateChange
}

// RedateDryRun reports what a re-date would change, and the purge projection
// with the current and with the new dates. It only reads.
func (s *Service) RedateDryRun(ctx context.Context) (*RedateReport, error) {
	plan, err := s.redatePlan(ctx, s.DB.Q)
	if err != nil {
		return nil, err
	}
	return plan.report, nil
}

// RedateApply re-dates the changed licenses, in one transaction with its
// audit entries. expected is the number of changed licenses of the dry run
// the administrator confirmed: when the current data gives another number,
// nothing is written (RedateStale). The changes themselves are always
// computed from the current data, under a lock of the adopted licenses.
func (s *Service) RedateApply(ctx context.Context, admin string, expected int) (*RedateReport, error) {
	var plan *redatePlan
	err := s.DB.Tx(ctx, func(q store.Q) error {
		if err := q.LockAdoptedAssignments(ctx); err != nil {
			return err
		}
		var err error
		if plan, err = s.redatePlan(ctx, q); err != nil {
			return err
		}
		if len(plan.changes) != expected {
			return conflict("%s", RedateStale)
		}
		updates := make([]store.Redate, len(plan.changes))
		for i, c := range plan.changes {
			updates[i] = store.Redate{ID: c.id, AssignedAt: c.NewAssignedAt, ExpiresAt: c.NewExpiresAt, Duration: c.NewDuration}
		}
		n, err := q.RedateAssignments(ctx, updates)
		if err != nil {
			return err
		}
		if int(n) != len(updates) {
			return conflict("%s", RedateStale) // cannot happen under the lock; never commit a partial re-date
		}
		return auditRedate(ctx, q, admin, plan)
	})
	if err != nil {
		return nil, err
	}
	plan.report.Applied = true
	return plan.report, nil
}

// auditRedate records an applied re-date: the counts, and the old and new
// dates of every changed license, redateAuditChunk licenses per entry (one
// entry with the counts when nothing changed).
func auditRedate(ctx context.Context, q store.Q, admin string, plan *redatePlan) error {
	r := plan.report
	parts := max((len(plan.changes)+redateAuditChunk-1)/redateAuditChunk, 1)
	stamp := func(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
	for part := range parts {
		chunk := plan.changes[min(part*redateAuditChunk, len(plan.changes)):min((part+1)*redateAuditChunk, len(plan.changes))]
		licenses := make([]map[string]any, len(chunk))
		for i, c := range chunk {
			licenses[i] = map[string]any{"user": c.UserEmail,
				"old": []string{stamp(c.AssignedAt), stamp(c.ExpiresAt), string(c.Duration)},
				"new": []string{stamp(c.NewAssignedAt), stamp(c.NewExpiresAt), string(c.NewDuration)}}
		}
		if err := q.Audit(ctx, admin, AuditRedate, "adopted licenses", map[string]any{
			"changed": r.Changed, "unchanged": r.Unchanged, "without_grant": r.WithoutGrant, "reserved": r.Reserved,
			"dates_source": DatesSourceExternal, "part": part + 1, "parts": parts,
			"fields": []string{"assigned_at", "expires_at", "duration"}, "licenses": licenses}); err != nil {
			return err
		}
	}
	return nil
}

// redatePlan reads the active licenses and the external grants with q and
// classifies the eligible licenses.
func (s *Service) redatePlan(ctx context.Context, q store.Q) (*redatePlan, error) {
	active, err := q.AllActiveAssignments(ctx)
	if err != nil {
		return nil, err
	}
	grants, err := q.ExternalGrants(ctx)
	if err != nil {
		return nil, err
	}
	now := s.Now()
	unused := time.Duration(s.Policy.UnusedDays) * 24 * time.Hour
	return planRedate(active, grants, now, unused, s.Policy.UnusedDays), nil
}

// planRedate is the pure part of the re-date: classification, changes and
// purge projection at `now`.
func planRedate(active []store.Assignment, grants []store.ExternalGrant, now time.Time, unused time.Duration, unusedDays int) *redatePlan {
	byEmail := make(map[string]store.ExternalGrant, len(grants))
	for _, g := range grants {
		byEmail[g.UserEmail] = g
	}
	r := &RedateReport{At: now, Scope: RedateScope, Grants: len(grants), Active: len(active), UnusedDays: unusedDays, Changes: []RedateChange{}}
	redated := make([]store.Assignment, len(active)) // the licenses with the new dates
	copy(redated, active)
	var changes []RedateChange
	for i, a := range active {
		if a.BackportedAt == nil {
			continue
		}
		if a.AdminReserved {
			r.Reserved++
			continue
		}
		r.Eligible++
		g, ok := byEmail[strings.ToLower(a.UserEmail)]
		switch {
		case !ok:
			r.WithoutGrant++
			continue
		case a.AssignedAt.Equal(g.AssignedAt) && a.ExpiresAt.Equal(g.ExpiresAt) && a.Duration == g.Duration:
			r.Unchanged++
			continue
		}
		r.Changed++
		redated[i].AssignedAt, redated[i].ExpiresAt, redated[i].Duration = g.AssignedAt, g.ExpiresAt, g.Duration
		c := RedateChange{id: a.ID, UserEmail: a.UserEmail, AssignedAt: a.AssignedAt, ExpiresAt: a.ExpiresAt, Duration: a.Duration,
			NewAssignedAt: g.AssignedAt, NewExpiresAt: g.ExpiresAt, NewDuration: g.Duration}
		if _, gone := purgeReason(a, nil, now, unused); !gone {
			if reason, gone := purgeReason(redated[i], nil, now, unused); gone {
				c.RemovedAtOnce = reason
				if reason == domain.EndExpired {
					r.RemovedAtOnce.Expired++
				} else {
					r.RemovedAtOnce.Unused++
				}
			}
		}
		changes = append(changes, c)
	}
	sort.SliceStable(changes, func(i, j int) bool {
		if a, b := changes[i].RemovedAtOnce != "", changes[j].RemovedAtOnce != ""; a != b {
			return a
		}
		return changes[i].UserEmail < changes[j].UserEmail
	})
	r.Changes = append(r.Changes, changes[:min(len(changes), redateSample)]...)

	current, next := purgeProjection(active, now, unused), purgeProjection(redated, now, unused)
	for d := range current {
		day := RedateDay{Day: d, From: now, To: now, Current: current[d], New: next[d]}
		if d > 0 {
			day.From, day.To = now.Add(time.Duration(d-1)*24*time.Hour), now.Add(time.Duration(d)*24*time.Hour)
		}
		r.Projection = append(r.Projection, day)
	}
	return &redatePlan{report: r, changes: changes}
}

// purgeProjection simulates the purge on the given active licenses from
// `now`, in the worst case: nobody uses their license meanwhile, and the
// last usage is the one stored in the database (Google's is not asked). It
// returns RedateProjectionDays+1 counts.
//
// The purge runs every hour (purgeEvery): the simulation runs it at `now`,
// then every hour for RedateProjectionDays days, each run applying
// purgeReason — the rule of the real job, reservations included — to the
// licenses still there. A license is counted once, at the first run that
// removes it, with the reason of that run:
//
//   - day 0: the run at `now` — what the next purge removes;
//   - day d (1..RedateProjectionDays): the 24 runs after now+(d-1) x 24 h, up
//     to and including the run at now + d x 24 h. A license due exactly at
//     now + d x 24 h is in day d; due any later, in day d+1 (or outside the
//     projection after the last day).
func purgeProjection(active []store.Assignment, now time.Time, unused time.Duration) []PurgeCount {
	const runsPerDay = int(24 * time.Hour / purgeEvery)
	days := make([]PurgeCount, RedateProjectionDays+1)
	for _, a := range active {
		for run := 0; run <= RedateProjectionDays*runsPerDay; run++ {
			reason, remove := purgeReason(a, nil, now.Add(time.Duration(run)*purgeEvery), unused)
			if !remove {
				continue
			}
			day := (run + runsPerDay - 1) / runsPerDay
			if reason == domain.EndExpired {
				days[day].Expired++
			} else {
				days[day].Unused++
			}
			break
		}
	}
	return days
}
