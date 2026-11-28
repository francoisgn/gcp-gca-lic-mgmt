package service_test

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/domain"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/service"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/store"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/testenv"
)

// wantAdminReserved checks the admin reservation of the active license of a
// user: reserved by `admin`, or not reserved when admin is "".
func wantAdminReserved(t *testing.T, e *testenv.Env, email, admin string) *store.Assignment {
	t.Helper()
	a, err := e.DB.ActiveAssignment(ctx, email)
	if err != nil {
		t.Fatalf("%s: no active license: %v", email, err)
	}
	by := ""
	if a.AdminReservedBy != nil {
		by = *a.AdminReservedBy
	}
	if a.AdminReserved != (admin != "") || by != admin || (a.AdminReservedAt != nil) != (admin != "") {
		t.Fatalf("%s: admin_reserved=%v by %q at %v, want by %q", email, a.AdminReserved, by, a.AdminReservedAt, admin)
	}
	return a
}

func endReason(t *testing.T, e *testenv.Env, email string) domain.EndReason {
	t.Helper()
	if _, err := e.DB.ActiveAssignment(ctx, email); err == nil {
		t.Fatalf("%s still holds a license", email)
	}
	h, err := e.DB.AssignmentHistory(ctx, email, 1)
	if err != nil || len(h) != 1 || h[0].EndReason == nil {
		t.Fatalf("%s: history %+v %v", email, h, err)
	}
	return *h[0].EndReason
}

// A license assigned with "Assign / reserve" is reserved by admin: the idle
// purge skips it, the unused filter, counter and mass removal leave it out,
// and its expiry still ends it.
func TestAdminReservationSkipsIdlePurge(t *testing.T) {
	e := testenv.New(t, 5)
	const reserved, lazy = "kept.idle@example.com", "lazy.idle@example.com" // "idle": never used
	res, err := e.Svc.AdminAssign(ctx, adminA, reserved, "1M")
	if err != nil {
		t.Fatal(err)
	}
	mustOutcome(t, res, service.OutcomeAssigned)
	if a := wantAdminReserved(t, e, reserved, adminA); a.Source != domain.SourceAdmin || a.AssignedBy == nil || *a.AssignedBy != adminA {
		t.Fatalf("record = %+v", a)
	}
	_, res = e.Request(t, lazy)
	mustOutcome(t, res, service.OutcomeAssigned)
	wantAdminReserved(t, e, lazy, "")

	// The confirmation e-mail announces the reservation, not the unused rule.
	mails := e.Mails.To(reserved)
	if len(mails) != 1 || !strings.Contains(mails[0].Text, "reserved for you by Alex Martin") ||
		strings.Contains(mails[0].Text, "automatically removed") || !strings.Contains(mails[0].HTML, "reserved for you by Alex Martin") {
		t.Fatalf("confirmation e-mail = %+v", mails)
	}
	if m := e.Mails.To(lazy); len(m) != 1 || !strings.Contains(m[0].Text, "automatically removed") || strings.Contains(m[0].Text, "reserved") {
		t.Fatalf("confirmation e-mail of a standard license = %+v", m)
	}

	e.Clock.Advance(8 * 24 * time.Hour) // both unused for more than unused_days
	unusedFilter := store.InventoryFilter{UnusedDaysMin: e.Policy.UnusedDays}
	inv, err := e.Svc.Inventory(ctx, unusedFilter, 0)
	if err != nil || inv.Total != 1 || inv.Rows[0].UserEmail != lazy {
		t.Fatalf("unused filter = %+v %v", inv.Rows, err)
	}
	if inv, err = e.Svc.Inventory(ctx, store.InventoryFilter{AdminReserved: true}, 0); err != nil || inv.Total != 1 ||
		inv.Rows[0].UserEmail != reserved || !inv.Rows[0].AdminReserved || inv.Rows[0].UnusedDays != 8 {
		t.Fatalf("reserved-by-admin filter = %+v %v", inv.Rows, err)
	}
	cons, err := e.Svc.Consumption(ctx, "bu")
	if err != nil {
		t.Fatal(err)
	}
	licenses, unused := 0, 0
	for _, r := range cons.Rows {
		licenses, unused = licenses+r.Licenses, unused+r.Unused
	}
	if licenses != 2 || unused != 1 {
		t.Fatalf("consumption: licenses=%d unused=%d, want 2 / 1", licenses, unused)
	}
	if sum, err := e.Svc.Summary(ctx); err != nil || sum.Mix.AdminReserved != 1 || sum.Mix.Active != 2 {
		t.Fatalf("observability tile: %+v %v", sum.Mix, err)
	}
	// Mass removal on the unused criterion: the reservation is not swept.
	out, err := e.Svc.UnassignByFilter(ctx, adminB, unusedFilter, 1)
	if err != nil || !slices.Equal(out.Removed, []string{lazy}) {
		t.Fatalf("mass removal = %+v %v", out, err)
	}
	// The purge keeps it too, hour after hour.
	for range 2 {
		summary, err := e.Svc.Purge(ctx)
		if err != nil || !strings.Contains(summary, "expired=0 unused=0 failed=0") {
			t.Fatalf("purge = %q %v", summary, err)
		}
	}
	wantAdminReserved(t, e, reserved, adminA)

	// Its expiry (1 month) still ends it.
	e.Clock.Advance(25 * 24 * time.Hour)
	if summary, err := e.Svc.Purge(ctx); err != nil || !strings.Contains(summary, "expired=1 unused=0") {
		t.Fatalf("purge at expiry = %q %v", summary, err)
	}
	if r := endReason(t, e, reserved); r != domain.EndExpired {
		t.Fatalf("end reason = %s", r)
	}
}

// "Assign / reserve" on a user who already holds a license: no error, no
// Google call, the license is flagged and its expiry extended — never
// shortened —, audit license.reserve and e-mail license_reserved (which can
// be switched off). It works in read-only shadow mode.
func TestAdminReserveCurrentHolder(t *testing.T) {
	e := testenv.New(t, 3)
	const holder = "holder.idle@example.com"
	_, res := e.Request(t, holder) // automatic, 1 month
	mustOutcome(t, res, service.OutcomeAssigned)
	before := wantAdminReserved(t, e, holder, "")
	googleCalls := func() (n int) {
		t.Helper()
		if err := e.DB.Pool.QueryRow(ctx, `SELECT count(*) FROM api_calls WHERE target LIKE 'GOOGLE%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	calls := googleCalls()

	res, err := e.Svc.AdminAssign(ctx, adminA, holder, "3M")
	if err != nil {
		t.Fatal(err)
	}
	mustOutcome(t, res, service.OutcomeAdminReserved)
	if n := googleCalls(); n != calls {
		t.Fatalf("%d Google call(s) made to reserve the license of a current holder", n-calls)
	}
	a := wantAdminReserved(t, e, holder, adminA)
	want := domain.Duration("3M").AddTo(e.Clock.Now())
	if a.ID != before.ID || !a.AssignedAt.Equal(before.AssignedAt) || a.Source != domain.SourceAuto || a.AssignedBy != nil || a.Duration != "3M" {
		t.Fatalf("the license itself changed, or its duration does not follow the extension: %+v", a)
	}
	if d := a.ExpiresAt.Sub(want); d < -time.Minute || d > time.Minute || !a.ExpiresAt.After(before.ExpiresAt) {
		t.Fatalf("expires_at = %v, want about %v (now + 3 months)", a.ExpiresAt, want)
	}
	if res.Assignment == nil || !res.Assignment.ExpiresAt.Equal(a.ExpiresAt) || !res.EmailSent {
		t.Fatalf("result = %+v", res)
	}
	if n := e.Mails.Count(holder, "reserved for you"); n != 1 {
		t.Fatalf("license_reserved e-mails = %d", n)
	}
	last := e.Mails.To(holder)
	if m := last[len(last)-1]; !strings.Contains(m.Text, "Alex Martin reserved your Gemini Code Assist license") || !strings.Contains(m.Text, "(extended)") {
		t.Fatalf("e-mail = %s", m.Text)
	}
	audit, _ := e.DB.ListAudit(ctx, 5)
	if audit[0].Action != "license.reserve" || audit[0].Actor != adminA || audit[0].Target != holder ||
		audit[0].Details["extended"] != true || audit[0].Details["already_admin_reserved"] != false {
		t.Fatalf("audit = %+v", audit[0])
	}

	// A shorter duration never shortens the expiry; another administrator takes
	// the reservation over. The event is switched off in the policy: journaled
	// as disabled, not sent.
	e.Policy.Notifications = map[string]bool{service.EvLicenseReserved: false}
	if res, err = e.Svc.AdminAssign(ctx, adminB, holder, "7d"); err != nil {
		t.Fatal(err)
	}
	mustOutcome(t, res, service.OutcomeAdminReserved)
	if again := wantAdminReserved(t, e, holder, adminB); !again.ExpiresAt.Equal(a.ExpiresAt) || again.Duration != "3M" {
		t.Fatalf("expiry shortened: %v (%s), was %v", again.ExpiresAt, again.Duration, a.ExpiresAt)
	}
	if n := e.Mails.Count(holder, "reserved for you"); n != 1 || res.EmailSent {
		t.Fatalf("e-mail sent although the event is disabled (%d)", n)
	}
	journal := notifications(t, e, holder)
	if journal[0].Event != service.EvLicenseReserved || journal[0].Status != "DISABLED" {
		t.Fatalf("journal = %+v", journal[0])
	}
	e.Policy.Notifications = nil

	// The idle purge now skips it.
	e.Clock.Advance(8 * 24 * time.Hour)
	if summary, err := e.Svc.Purge(ctx); err != nil || !strings.Contains(summary, "expired=0 unused=0") {
		t.Fatalf("purge = %q %v", summary, err)
	}

	// Shadow mode: the reservation of a current holder needs no write to Google.
	_, res = e.Request(t, "other.user@example.com")
	mustOutcome(t, res, service.OutcomeAssigned)
	sh := e.ShadowService()
	if res, err = sh.AdminAssign(ctx, adminA, "other.user@example.com", "1M"); err != nil {
		t.Fatal(err)
	}
	mustOutcome(t, res, service.OutcomeAdminReserved)
	wantAdminReserved(t, e, "other.user@example.com", adminA)
	if skips := shadowSkips(t, e); len(skips) != 0 {
		t.Fatalf("shadow skips = %v", skips)
	}
	// A new user still needs a write: refused as any assignment in shadow mode.
	if res, err = sh.AdminAssign(ctx, adminA, "new.user@example.com", "1M"); err != nil {
		t.Fatal(err)
	}
	mustOutcome(t, res, service.OutcomeFailed)

	// A license Google holds but the portal does not know is not a holder.
	if err := e.Fake.Seed("console.only@example.com", time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err = e.Svc.AdminAssign(ctx, adminA, "console.only@example.com", "1M"); err == nil || !strings.Contains(err.Error(), "back-port") {
		t.Fatalf("Google-only license: %v", err)
	}
}

// An administrator removal ends a reservation — single, mass removal by an
// explicit criterion, source of a transfer —; the target of a transfer
// becomes a reservation and a current holder cannot be the target.
func TestAdminReservationRemovalAndTransfer(t *testing.T) {
	e := testenv.New(t, 5)
	for _, u := range []string{"r1.user@example.com", "r2.user@example.com", "r3.user@example.com"} {
		res, err := e.Svc.AdminAssign(ctx, adminA, u, "1M")
		if err != nil {
			t.Fatal(err)
		}
		mustOutcome(t, res, service.OutcomeAssigned)
	}
	_, res := e.Request(t, "holder.user@example.com")
	mustOutcome(t, res, service.OutcomeAssigned)

	// Transfer to a current holder: refused, with a pointer to Assign / reserve.
	_, err := e.Svc.Transfer(ctx, adminB, "r1.user@example.com", "holder.user@example.com", "1M")
	var ue *service.UserError
	if !errors.As(err, &ue) || ue.Status != http.StatusConflict || !strings.Contains(ue.Msg, "already holds a license") || !strings.Contains(ue.Msg, `"Assign / reserve"`) {
		t.Fatalf("transfer to a holder: %v", err)
	}
	wantAdminReserved(t, e, "r1.user@example.com", adminA)
	wantAdminReserved(t, e, "holder.user@example.com", "")

	// Transfer: the reserved source loses its license, the target is reserved
	// by the administrator who transfers.
	if res, err = e.Svc.Transfer(ctx, adminB, "r1.user@example.com", "target.user@example.com", "1M"); err != nil {
		t.Fatal(err)
	}
	mustOutcome(t, res, service.OutcomeAssigned)
	if r := endReason(t, e, "r1.user@example.com"); r != domain.EndAdminRemoval {
		t.Fatalf("source end reason = %s", r)
	}
	wantAdminReserved(t, e, "target.user@example.com", adminB)

	// Single removal.
	if out, err := e.Svc.Unassign(ctx, adminB, []string{"r2.user@example.com"}); err != nil || len(out.Removed) != 1 {
		t.Fatalf("unassign = %+v %v", out, err)
	}
	if r := endReason(t, e, "r2.user@example.com"); r != domain.EndAdminRemoval {
		t.Fatalf("end reason = %s", r)
	}
	// Mass removal by an explicit criterion (here the e-mail).
	if out, err := e.Svc.UnassignByFilter(ctx, adminB, store.InventoryFilter{Search: "r3.user"}, 1); err != nil || len(out.Removed) != 1 {
		t.Fatalf("mass removal = %+v %v", out, err)
	}
	if r := endReason(t, e, "r3.user@example.com"); r != domain.EndAdminRemoval {
		t.Fatalf("end reason = %s", r)
	}
}

// Rollover to a smaller pool: reservations keep their seat first, oldest
// first, whatever their usage. When the reservations alone exceed the pool,
// the newest are requeued ahead of everybody, listed in the audit, and are
// reservations of the same administrator again once served.
func TestAdminReservationRollover(t *testing.T) {
	e := testenv.New(t, 5)
	reserve := func(email, admin string) {
		t.Helper()
		res, err := e.Svc.AdminAssign(ctx, admin, email, "1M")
		if err != nil {
			t.Fatal(err)
		}
		mustOutcome(t, res, service.OutcomeAssigned)
		e.Clock.Advance(time.Minute) // distinct reservation dates
	}
	reserve("old.reserved@example.com", adminA)
	for _, u := range []string{"used.user@example.com", "late.holder@example.com", "never.user@example.com"} {
		_, res := e.Request(t, u)
		mustOutcome(t, res, service.OutcomeAssigned)
	}
	reserve("new.reserved@example.com", adminB)
	setUsage(t, e, "used.user@example.com", time.Minute)
	setUsage(t, e, "late.holder@example.com", time.Hour)
	// A current holder reserved afterwards: the most recent reservation.
	if res, err := e.Svc.AdminAssign(ctx, adminA, "late.holder@example.com", "1M"); err != nil || res.Outcome != service.OutcomeAdminReserved {
		t.Fatalf("reserve a holder: %+v %v", res, err)
	}
	migrateAudit := func() map[string]any {
		t.Helper()
		audit, err := e.DB.ListAudit(ctx, 50)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range audit {
			if a.Action == "subscription.migrate" {
				return a.Details
			}
		}
		t.Fatal("no subscription.migrate audit entry")
		return nil
	}
	rollover := func(seats int) *store.Subscription {
		t.Helper()
		time.Sleep(1100 * time.Millisecond) // the fake dates orders to the second
		if _, err := e.Fake.Rollover(seats); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Svc.RefreshSubscriptions(ctx); err != nil {
			t.Fatal(err)
		}
		cur, err := e.DB.CurrentSubscription(ctx)
		if err != nil || cur.SeatsTotal != seats {
			t.Fatalf("current = %+v %v", cur, err)
		}
		return cur
	}

	// 5 -> 4 seats: the three reservations (never used for two of them) and
	// the most recent user are kept; the never-used standard license is requeued.
	cur := rollover(4)
	for _, kept := range []string{"old.reserved@example.com", "new.reserved@example.com", "late.holder@example.com", "used.user@example.com"} {
		if a, err := e.DB.ActiveAssignment(ctx, kept); err != nil || a.SubscriptionID != cur.ID {
			t.Fatalf("%s not kept: %+v %v", kept, a, err)
		}
	}
	if r := endReason(t, e, "never.user@example.com"); r != domain.EndSubscriptionEnded {
		t.Fatalf("end reason = %s", r)
	}
	if d := migrateAudit(); d["requeued_admin_reserved"] != nil || d["requeued"] != float64(1) {
		t.Fatalf("audit = %+v", d)
	}

	// 4 -> 2 seats: the reservations alone exceed the pool. The two oldest
	// reservations stay; the newest one is requeued first, then the others.
	cur = rollover(2)
	for _, kept := range []string{"old.reserved@example.com", "new.reserved@example.com"} {
		if a, err := e.DB.ActiveAssignment(ctx, kept); err != nil || a.SubscriptionID != cur.ID {
			t.Fatalf("%s not kept: %+v %v", kept, a, err)
		}
	}
	queue, err := e.DB.ListQueue(ctx)
	if err != nil || len(queue) != 3 {
		t.Fatalf("queue = %+v %v", queue, err)
	}
	if queue[0].UserEmail != "late.holder@example.com" || queue[0].Priority != domain.PriorityAdminReservation ||
		queue[1].Priority != domain.PriorityMigration || queue[2].Priority != domain.PriorityMigration {
		t.Fatalf("queue order = %+v (the requeued reservation must come first)", queue)
	}
	d := migrateAudit()
	if lost, _ := d["requeued_admin_reserved"].([]any); len(lost) != 1 || lost[0] != "late.holder@example.com" || d["requeued"] != float64(2) {
		t.Fatalf("audit = %+v", d)
	}
	if n := e.Mails.Count("late.holder@example.com", "not renewed"); n != 1 {
		t.Fatalf("requeue e-mails = %d", n)
	}

	// A seat is freed: the requeued reservation is served first and is again
	// a reservation of the administrator who reserved it.
	if _, err := e.Svc.Unassign(ctx, "super.admin@example.com", []string{"old.reserved@example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Svc.ProcessQueue(ctx); err != nil {
		t.Fatal(err)
	}
	if a := wantAdminReserved(t, e, "late.holder@example.com", adminA); a.Source != domain.SourceAdmin || a.AssignedBy == nil || *a.AssignedBy != adminA {
		t.Fatalf("served again: %+v", a)
	}
	if _, err := e.DB.ActiveAssignment(ctx, "used.user@example.com"); err == nil {
		t.Fatal("a standard license was served before the requeued reservation")
	}
}

// The monthly directory re-check neither removes nor flags a reservation, and
// reserving a flagged license clears its flags.
func TestAdminReservationDirectoryRecheck(t *testing.T) {
	e := testenv.New(t, 5)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.DB.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// An external account is never eligible: flagged when it is a standard
	// admin-approved license, not when it is a reservation.
	const reserved, flagged = "rita.reserved.external@example.com", "anna.flagged@example.com"
	res, err := e.Svc.AdminAssign(ctx, adminA, reserved, "3M")
	if err != nil {
		t.Fatal(err)
	}
	mustOutcome(t, res, service.OutcomeAssigned)
	_, res = e.Request(t, flagged)
	mustOutcome(t, res, service.OutcomeAssigned)
	exec(`UPDATE license_assignments SET assigned_at = now() - interval '2 months', role_code = 'ffffffff'`)

	summary, err := e.Svc.RecheckDirectory(ctx)
	if err != nil || !strings.Contains(summary, "checked=2 ok=1 changed=1 ineligible=0") {
		t.Fatalf("re-check = %q %v", summary, err)
	}
	a := wantAdminReserved(t, e, reserved, adminA)
	if a.DirCheckResult == nil || *a.DirCheckResult != service.CheckOK || a.DirCheckedAt == nil || len(a.DriftFields) != 0 || a.IneligibleReason != nil {
		t.Fatalf("reservation flagged by the re-check: %+v", a)
	}
	if a.DirCurrentRoleCode == nil { // the directory values are still read
		t.Fatalf("directory values not recorded: %+v", a)
	}
	for _, check := range []string{"CHANGED", "INELIGIBLE", "UNCHECKED"} {
		inv, err := e.Svc.Inventory(ctx, store.InventoryFilter{DirectoryCheck: []string{check}, AdminReserved: true}, 0)
		if err != nil || inv.Total != 0 {
			t.Fatalf("reservation matches the %s filter (%d) %v", check, inv.Total, err)
		}
	}
	if out, err := e.Svc.RecheckUser(ctx, adminB, reserved); err != nil || out != service.CheckOK {
		t.Fatalf("on-demand re-check of a reservation = %s %v", out, err)
	}

	// The flagged standard license becomes a reservation: flags cleared.
	if f, _ := e.DB.ActiveAssignment(ctx, flagged); f.DirCheckResult == nil || *f.DirCheckResult != service.CheckChanged {
		t.Fatalf("standard license not flagged: %+v", f.DirCheckResult)
	}
	if res, err = e.Svc.AdminAssign(ctx, adminB, flagged, "1M"); err != nil || res.Outcome != service.OutcomeAdminReserved {
		t.Fatalf("reserve = %+v %v", res, err)
	}
	if f := wantAdminReserved(t, e, flagged, adminB); *f.DirCheckResult != service.CheckOK || len(f.DriftFields) != 0 || f.DriftDetectedAt != nil {
		t.Fatalf("flags kept on a reservation: %+v", f)
	}
	if sum, _ := e.Svc.Summary(ctx); sum.Mix.Changed != 0 || sum.Mix.Ineligible != 0 || sum.Mix.AdminReserved != 2 {
		t.Fatalf("mix = %+v", sum.Mix)
	}
}
