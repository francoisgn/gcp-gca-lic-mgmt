package service_test

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/domain"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/service"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/store"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/testenv"
)

const superAdmin = "super.admin@example.com"

// activeByEmail returns the active licenses by user.
func activeByEmail(t *testing.T, e *testenv.Env) map[string]store.Assignment {
	t.Helper()
	list, err := e.DB.AllActiveAssignments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]store.Assignment{}
	for _, a := range list {
		out[a.UserEmail] = a
	}
	return out
}

// redateAudit returns the license.redate audit entries, oldest first.
func redateAudit(t *testing.T, e *testenv.Env) []store.AuditEntry {
	t.Helper()
	all, err := e.DB.ListAudit(ctx, 500)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.AuditEntry
	for _, entry := range all {
		if entry.Action == service.AuditRedate {
			out = append(out, entry)
		}
	}
	// By id: the entries of one apply share the timestamp of their transaction.
	slices.SortFunc(out, func(a, b store.AuditEntry) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// adopt seeds the users in Google (assigned at `assigned`, last used at
// `used`, nil: never) and back-ports them.
func adopt(t *testing.T, e *testenv.Env, assigned time.Time, used *time.Time, users ...string) {
	t.Helper()
	for _, u := range users {
		if err := e.Fake.Seed(u, assigned, used); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.Svc.RefreshSubscriptions(ctx); err != nil {
		t.Fatal(err)
	}
	if res, err := e.Svc.BackportAll(ctx, adminA); err != nil || res.Backported != len(users) {
		t.Fatalf("back-port: %+v %v", res, err)
	}
}

func grant(t *testing.T, e *testenv.Env, email string, assigned, expires time.Time) {
	t.Helper()
	if err := e.DB.UpsertExternalGrant(ctx, store.ExternalGrant{UserEmail: email, AssignedAt: assigned, ExpiresAt: expires, Duration: "6M"}); err != nil {
		t.Fatal(err)
	}
}

// wantProjection checks the days of a projection that remove a license; every
// other day must be empty.
func wantProjection(t *testing.T, what string, r *service.RedateReport, current, next map[int]service.PurgeCount) {
	t.Helper()
	if len(r.Projection) != service.RedateProjectionDays+1 {
		t.Fatalf("%s: %d projection rows, want %d", what, len(r.Projection), service.RedateProjectionDays+1)
	}
	for d, row := range r.Projection {
		if row.Day != d || row.Current != current[d] || row.New != next[d] {
			t.Errorf("%s: day %d = current %+v new %+v, want %+v / %+v", what, d, row.Current, row.New, current[d], next[d])
		}
	}
}

// The re-date end to end: scope and counts, worst-case projection with idle
// users, reservations left alone, dry run read-only, apply written and
// audited, idempotent, no e-mail — and the purge then removes exactly what
// the projection announced.
func TestRedate(t *testing.T) {
	e := testenv.New(t, 10)
	now := e.Clock.Now()
	const day = 24 * time.Hour
	switched, used := now.Add(-2*day), now.Add(-day) // the order was replaced 2 days ago
	// "idle": the fake reports no usage after the seeded one — the worst case.
	const lapsed, soon, never, noGrant, upToDate, reserved, portal = "lou.idle@example.com", "kim.idle@example.com",
		"zed.idle@example.com", "max.idle@example.com", "nia.idle@example.com", "rex.idle@example.com", "pat.idle@example.com"

	// The grant of nia is known at the back-port: her license is adopted with it.
	grant(t, e, upToDate, now.Add(-50*day), now.Add(60*day))
	adopt(t, e, switched, &used, lapsed, soon, noGrant, upToDate, reserved)
	adopt(t, e, switched, nil, never)
	if res, err := e.Svc.AdminAssign(ctx, adminA, reserved, "1M"); err != nil { // adopted, then reserved by an administrator
		t.Fatal(err)
	} else {
		mustOutcome(t, res, service.OutcomeAdminReserved)
	}
	_, res := e.Request(t, portal) // obtained through the portal: not adopted
	mustOutcome(t, res, service.OutcomeAssigned)

	// Grants imported after the back-port.
	grant(t, e, lapsed, now.Add(-100*day), now.Add(-day))             // already expired
	grant(t, e, soon, now.Add(-100*day), now.Add(3*day-time.Hour))    // expires during day 3
	grant(t, e, never, now.Add(-100*day), now.Add(80*day))            // never used: unused as soon as re-dated
	grant(t, e, reserved, now.Add(-100*day), now.Add(-day))           // reserved: ignored
	grant(t, e, portal, now.Add(-100*day), now.Add(-day))             // not adopted: ignored
	grant(t, e, "gone.user@example.com", now.Add(-day), now.Add(day)) // no license: ignored
	grants := map[string]store.ExternalGrant{}
	all, err := e.DB.ExternalGrants(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range all {
		grants[g.UserEmail] = g
	}

	before := activeByEmail(t, e)
	mails := len(e.Mails.Msgs)
	// With the dates as they are: everybody becomes unused 7 days after the
	// last activity (assignment for zed and pat, last usage for the others).
	current := map[int]service.PurgeCount{5: {Unused: 1}, 6: {Unused: 4}, 7: {Unused: 1}}
	// With the new dates: lou expires and zed is unused at the next run, kim
	// expires on day 3; max and nia (unchanged) and pat (portal) as before.
	next := map[int]service.PurgeCount{0: {Expired: 1, Unused: 1}, 3: {Expired: 1}, 6: {Unused: 2}, 7: {Unused: 1}}

	// --- Dry run ----------------------------------------------------------
	r, err := e.Svc.RedateDryRun(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r.Applied || r.Scope != service.RedateScope || r.Grants != 7 || r.Active != 7 || r.Eligible != 5 || r.Changed != 3 ||
		r.Unchanged != 1 || r.WithoutGrant != 1 || r.Reserved != 1 || r.UnusedDays != 7 {
		t.Fatalf("dry run counts = %+v", r)
	}
	if r.RemovedAtOnce != (service.PurgeCount{Expired: 1, Unused: 1}) {
		t.Errorf("removed at once = %+v", r.RemovedAtOnce)
	}
	wantProjection(t, "dry run", r, current, next)
	if d := r.Projection[3]; !d.From.Equal(r.At.Add(2*day)) || !d.To.Equal(r.At.Add(3*day)) || !r.Projection[0].To.Equal(r.At) {
		t.Errorf("day 3 window = %v .. %v (at %v)", d.From, d.To, r.At)
	}
	var listed []string
	for _, c := range r.Changes {
		listed = append(listed, c.UserEmail+":"+string(c.RemovedAtOnce))
		g, a := grants[c.UserEmail], before[c.UserEmail]
		if !c.NewAssignedAt.Equal(g.AssignedAt) || !c.NewExpiresAt.Equal(g.ExpiresAt) || c.NewDuration != "6M" ||
			!c.AssignedAt.Equal(a.AssignedAt) || !c.ExpiresAt.Equal(a.ExpiresAt) || c.Duration != "1M" {
			t.Errorf("change = %+v", c)
		}
	}
	if want := []string{lapsed + ":EXPIRED", never + ":UNUSED", soon + ":"}; !reflect.DeepEqual(listed, want) {
		t.Errorf("changes = %v, want %v", listed, want)
	}
	// A dry run reads only.
	if !reflect.DeepEqual(activeByEmail(t, e), before) || len(redateAudit(t, e)) != 0 {
		t.Fatal("the dry run changed the licenses or wrote to the audit log")
	}

	// --- Apply ------------------------------------------------------------
	// A number of changes other than the one confirmed: refused, nothing written.
	if _, err := e.Svc.RedateApply(ctx, superAdmin, 2); !isConflict(err) {
		t.Fatalf("apply with a stale dry run: %v", err)
	}
	if !reflect.DeepEqual(activeByEmail(t, e), before) || len(redateAudit(t, e)) != 0 {
		t.Fatal("a refused apply changed something")
	}
	applied, err := e.Svc.RedateApply(ctx, superAdmin, 3)
	if err != nil || !applied.Applied || applied.Changed != 3 || applied.Unchanged != 1 || applied.WithoutGrant != 1 {
		t.Fatalf("apply = %+v %v", applied, err)
	}
	after := activeByEmail(t, e)
	for email, was := range before {
		want := was
		if email == lapsed || email == soon || email == never {
			g := grants[email]
			want.AssignedAt, want.ExpiresAt, want.Duration = g.AssignedAt, g.ExpiresAt, g.Duration
		}
		// Only the dates and the duration change: last usage, back-port date,
		// reservation and everything else are kept.
		if !reflect.DeepEqual(after[email], want) {
			t.Errorf("%s after the apply:\n got %+v\nwant %+v", email, after[email], want)
		}
	}
	if len(e.Mails.Msgs) != mails {
		t.Errorf("the re-date sent %d e-mail(s)", len(e.Mails.Msgs)-mails)
	}

	// Audit: one entry, with the old and new dates of every changed license.
	audit := redateAudit(t, e)
	if len(audit) != 1 || audit[0].Actor != superAdmin || audit[0].Details["changed"] != 3.0 || audit[0].Details["unchanged"] != 1.0 ||
		audit[0].Details["without_grant"] != 1.0 || audit[0].Details["reserved"] != 1.0 || audit[0].Details["dates_source"] != service.DatesSourceExternal ||
		audit[0].Details["part"] != 1.0 || audit[0].Details["parts"] != 1.0 {
		t.Fatalf("audit = %+v", audit)
	}
	stamp := func(v time.Time) string { return v.UTC().Format(time.RFC3339Nano) }
	licenses, _ := audit[0].Details["licenses"].([]any)
	if len(licenses) != 3 {
		t.Fatalf("audit licenses = %v", licenses)
	}
	for _, l := range licenses {
		m := l.(map[string]any)
		email := m["user"].(string)
		was, g := before[email], grants[email]
		if got, want := fmt.Sprint(m["old"]), fmt.Sprint([]string{stamp(was.AssignedAt), stamp(was.ExpiresAt), "1M"}); got != want {
			t.Errorf("audit %s old = %s, want %s", email, got, want)
		}
		if got, want := fmt.Sprint(m["new"]), fmt.Sprint([]string{stamp(g.AssignedAt), stamp(g.ExpiresAt), "6M"}); got != want {
			t.Errorf("audit %s new = %s, want %s", email, got, want)
		}
	}

	// --- Idempotence ------------------------------------------------------
	again, err := e.Svc.RedateDryRun(ctx)
	if err != nil || again.Changed != 0 || again.Unchanged != 4 || again.WithoutGrant != 1 || again.Reserved != 1 ||
		len(again.Changes) != 0 || again.RemovedAtOnce != (service.PurgeCount{}) {
		t.Fatalf("second dry run = %+v %v", again, err)
	}
	wantProjection(t, "second dry run", again, next, next) // the new dates are now the current ones
	if second, err := e.Svc.RedateApply(ctx, superAdmin, 0); err != nil || second.Changed != 0 {
		t.Fatalf("second apply = %+v %v", second, err)
	}
	if _, err := e.Svc.RedateApply(ctx, superAdmin, 3); !isConflict(err) { // the first apply sent again
		t.Fatalf("replayed apply: %v", err)
	}
	if !reflect.DeepEqual(activeByEmail(t, e), after) {
		t.Fatal("a second apply changed the licenses")
	}
	if audit = redateAudit(t, e); len(audit) != 2 || audit[1].Details["changed"] != 0.0 || len(audit[1].Details["licenses"].([]any)) != 0 {
		t.Fatalf("audit after the second apply = %+v", audit)
	}

	// --- The purge removes what the projection announced --------------------
	purge := func(when string, wantActive int, ended map[string]domain.EndReason) {
		t.Helper()
		if _, err := e.Svc.Purge(ctx); err != nil {
			t.Fatal(err)
		}
		if n := activeCount(t, e); n != wantActive {
			t.Fatalf("%s: %d active license(s), want %d", when, n, wantActive)
		}
		for email, reason := range ended {
			if got := endReason(t, e, email); got != reason {
				t.Errorf("%s: %s ended as %s, want %s", when, email, got, reason)
			}
		}
	}
	purge("next run", 5, map[string]domain.EndReason{lapsed: domain.EndExpired, never: domain.EndUnused})
	e.Clock.Advance(2 * day)
	purge("day 2", 5, nil)
	e.Clock.Advance(day)
	purge("day 3", 4, map[string]domain.EndReason{soon: domain.EndExpired})
	e.Clock.Advance(3 * day)
	purge("day 6", 2, map[string]domain.EndReason{noGrant: domain.EndUnused, upToDate: domain.EndUnused})
	e.Clock.Advance(8 * day) // the reservation is never unused
	purge("day 14", 1, map[string]domain.EndReason{portal: domain.EndUnused})
	wantAdminReserved(t, e, reserved, adminA)
}

func isConflict(err error) bool {
	var ue *service.UserError
	return errors.As(err, &ue) && ue.Status == http.StatusConflict && ue.Msg == service.RedateStale
}

// Without external grants (the default) the re-date changes nothing and says so.
func TestRedateWithoutGrants(t *testing.T) {
	e := testenv.New(t, 5)
	used := e.Clock.Now().Add(-time.Hour)
	adopt(t, e, e.Clock.Now().Add(-48*time.Hour), &used, "ann.idle@example.com", "bob.idle@example.com")
	before := activeByEmail(t, e)
	r, err := e.Svc.RedateDryRun(ctx)
	if err != nil || r.Grants != 0 || r.Eligible != 2 || r.WithoutGrant != 2 || r.Changed != 0 || r.Unchanged != 0 || len(r.Changes) != 0 {
		t.Fatalf("dry run = %+v %v", r, err)
	}
	for _, d := range r.Projection {
		if d.Current != d.New {
			t.Errorf("day %d: current %+v, new %+v", d.Day, d.Current, d.New)
		}
	}
	if r, err = e.Svc.RedateApply(ctx, superAdmin, 0); err != nil || r.Changed != 0 || !reflect.DeepEqual(activeByEmail(t, e), before) {
		t.Fatalf("apply = %+v %v", r, err)
	}
}

// Shadow mode: the re-date only writes to the database, so it works, and
// nothing is sent to (or refused by) the Google boundary.
func TestRedateShadowMode(t *testing.T) {
	e := testenv.New(t, 5)
	now := e.Clock.Now()
	const user = "ann.idle@example.com"
	used := now.Add(-time.Hour)
	adopt(t, e, now.Add(-48*time.Hour), &used, user)
	grant(t, e, user, now.Add(-90*24*time.Hour), now.Add(30*24*time.Hour))
	google := googleUsers(t, e)

	shadow := e.ShadowService()
	if r, err := shadow.RedateDryRun(ctx); err != nil || r.Changed != 1 {
		t.Fatalf("dry run = %+v %v", r, err)
	}
	if r, err := shadow.RedateApply(ctx, superAdmin, 1); err != nil || !r.Applied || r.Changed != 1 {
		t.Fatalf("apply = %+v %v", r, err)
	}
	g, _ := e.DB.ExternalGrant(ctx, user)
	if a, err := e.DB.ActiveAssignment(ctx, user); err != nil || !a.AssignedAt.Equal(g.AssignedAt) || !a.ExpiresAt.Equal(g.ExpiresAt) || a.Duration != "6M" {
		t.Fatalf("license = %+v %v", a, err)
	}
	if skips := shadowSkips(t, e); len(skips) != 0 {
		t.Errorf("writes to Google attempted: %v", skips)
	}
	if got := googleUsers(t, e); !reflect.DeepEqual(got, google) {
		t.Errorf("Google changed: %v, was %v", got, google)
	}
	if len(redateAudit(t, e)) != 1 || len(e.Mails.Msgs) != 0 {
		t.Errorf("audit entries = %d, e-mails = %d", len(redateAudit(t, e)), len(e.Mails.Msgs))
	}
	if r, err := shadow.RedateApply(ctx, superAdmin, 0); err != nil || r.Changed != 0 {
		t.Fatalf("second apply = %+v %v", r, err)
	}
}

// Thousands of licenses: one transaction, every change in the audit log,
// spread over entries of bounded size; the report lists a sample.
func TestRedateAuditBounded(t *testing.T) {
	e := testenv.New(t, 5)
	now := e.Clock.Now()
	cur, err := e.DB.CurrentSubscription(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const n = 1100
	err = e.DB.Tx(ctx, func(q store.Q) error {
		for i := range n {
			email := fmt.Sprintf("user%04d.adopted@example.com", i)
			a := store.Assignment{UserEmail: email, SubscriptionID: cur.ID, Source: domain.SourceReconciled, Duration: "1M",
				AssignedAt: now.Add(-48 * time.Hour), ExpiresAt: now.Add(28 * 24 * time.Hour), LastUsageAt: &now, BackportedAt: &now}
			if err := q.InsertAssignment(ctx, &a); err != nil {
				return err
			}
			if err := q.UpsertExternalGrant(ctx, store.ExternalGrant{UserEmail: email, AssignedAt: now.Add(-90 * 24 * time.Hour),
				ExpiresAt: now.Add(90 * 24 * time.Hour), Duration: "6M"}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Svc.RedateApply(ctx, superAdmin, n)
	if err != nil || r.Changed != n || len(r.Changes) != 50 {
		t.Fatalf("apply: changed %d, listed %d, %v", r.Changed, len(r.Changes), err)
	}
	audit := redateAudit(t, e)
	if len(audit) != 3 {
		t.Fatalf("%d audit entries, want 3", len(audit))
	}
	users := map[string]bool{}
	for i, entry := range audit {
		raw, _ := json.Marshal(entry.Details)
		licenses := entry.Details["licenses"].([]any)
		if len(raw) > 200_000 || len(licenses) > 500 || entry.Details["part"] != float64(i+1) || entry.Details["parts"] != 3.0 || entry.Details["changed"] != float64(n) {
			t.Errorf("entry %d: %d bytes, %d licenses, part %v/%v", i+1, len(raw), len(licenses), entry.Details["part"], entry.Details["parts"])
		}
		for _, l := range licenses {
			users[l.(map[string]any)["user"].(string)] = true
		}
	}
	if len(users) != n {
		t.Errorf("%d licenses in the audit log, want %d", len(users), n)
	}
	if again, err := e.Svc.RedateDryRun(ctx); err != nil || again.Changed != 0 || again.Unchanged != n {
		t.Fatalf("after the apply: %+v %v", again, err)
	}
	if strings.Contains(service.RedateScope, "\n") {
		t.Error("scope must be one line")
	}
}
