package service_test

// Integration tests of the read-only shadow mode and of the subscriptions
// history.

import (
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/domain"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/gcp"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/service"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/store"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/testenv"
)

const shadowAdmin = "alex.martin@example.com"

// shadowSkips returns "op:user" for every user of every shadow_skip audit entry.
func shadowSkips(t *testing.T, e *testenv.Env) []string {
	t.Helper()
	audit, err := e.DB.ListAudit(ctx, 500)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range audit {
		if a.Action != service.AuditShadowSkip {
			continue
		}
		if a.Actor != "system" || a.Target == "" {
			t.Errorf("shadow_skip entry = %+v", a)
		}
		users, _ := a.Details["users"].([]any)
		for _, u := range users {
			out = append(out, a.Details["op"].(string)+":"+u.(string))
		}
	}
	return out
}

func googleUsers(t *testing.T, e *testenv.Env) []string {
	t.Helper()
	cur, err := e.DB.CurrentSubscription(ctx)
	if err != nil {
		t.Fatal(err)
	}
	users, err := e.Fake.Enumerate(ctx, cur.ID)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, u := range users {
		out = append(out, u.Email)
	}
	slices.Sort(out)
	return out
}

func openDeviations(t *testing.T, e *testenv.Env) map[string]store.Deviation {
	t.Helper()
	devs, err := e.DB.OpenDeviations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]store.Deviation{}
	for _, d := range devs {
		out[string(d.Kind)+" "+d.UserEmail] = d
	}
	return out
}

func wantConflict(t *testing.T, err error, what string) {
	t.Helper()
	var ue *service.UserError
	if !errors.As(err, &ue) || ue.Status != http.StatusConflict || !strings.Contains(ue.Msg, "shadow mode") {
		t.Fatalf("%s: err = %v, want a shadow mode conflict", what, err)
	}
}

// Shadow mode: every job runs, Google is never written, and a skipped write
// leaves the database as it was (no license recorded, none closed, no e-mail),
// so running the jobs again reports the same thing instead of piling up.
func TestShadowMode(t *testing.T) {
	e := testenv.New(t, 4)
	for _, u := range []string{"a.user@example.com", "b.user@example.com"} {
		_, res := e.Request(t, u)
		mustOutcome(t, res, service.OutcomeAssigned)
	}
	sh := e.ShadowService()
	if !sh.Shadow() || e.Svc.Shadow() {
		t.Fatal("Shadow() does not reflect the configuration")
	}
	before := googleUsers(t, e)

	// A request needs a write: it ends as failed, holds no seat, records no license.
	dir, err := sh.CheckDirectory(ctx, e.User("c.user@example.com"), testenv.Form())
	if err != nil || dir.Outcome != "OK" {
		t.Fatalf("directory step: %+v %v", dir, err)
	}
	res, err := sh.Submit(ctx, e.User("c.user@example.com"), dir.RequestID)
	if err != nil {
		t.Fatal(err)
	}
	mustOutcome(t, res, service.OutcomeFailed)
	if !strings.Contains(res.Message, "shadow mode") || !strings.Contains(res.Message, "Nothing was granted") {
		t.Fatalf("message = %q", res.Message)
	}
	if _, err := e.DB.ActiveAssignment(ctx, "c.user@example.com"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a license was recorded for a skipped assignment: %v", err)
	}
	if n, _ := e.DB.ReservedSeats(ctx, 0); n != 0 {
		t.Fatalf("reserved seats = %d", n)
	}
	if n, _ := e.DB.BufferDepth(ctx); n != 0 {
		t.Fatalf("buffer depth = %d (a skipped write must not be retried)", n)
	}

	// Purge: both licenses are due, none is removed anywhere, nobody is told.
	e.Clock.Advance(40 * 24 * time.Hour)
	mails := len(e.Mails.To("a.user@example.com"))
	for i := 0; i < 2; i++ {
		summary, err := sh.Purge(ctx)
		if err != nil || !strings.Contains(summary, "expired=0 unused=0 failed=0 shadow_skipped=2") {
			t.Fatalf("purge #%d = %q %v", i+1, summary, err)
		}
	}
	for _, u := range []string{"a.user@example.com", "b.user@example.com"} {
		if _, err := e.DB.ActiveAssignment(ctx, u); err != nil {
			t.Fatalf("%s: database record closed by a skipped removal: %v", u, err)
		}
	}
	if got := len(e.Mails.To("a.user@example.com")); got != mails {
		t.Fatalf("%d e-mail(s) sent for a removal that did not happen", got-mails)
	}

	// Admin removal: reported per user, nothing removed.
	un, err := sh.Unassign(ctx, shadowAdmin, []string{"a.user@example.com"})
	if err != nil || len(un.Removed) != 0 || !strings.Contains(un.Failed["a.user@example.com"], "shadow mode") {
		t.Fatalf("unassign = %+v %v", un, err)
	}
	if got := googleUsers(t, e); !slices.Equal(got, before) {
		t.Fatalf("google users = %v, want %v", got, before)
	}

	// The other tool works meanwhile: one license assigned, one removed, and
	// someone added by hand to the IAM bundle group.
	if err := e.Fake.Seed("kim.legacy@example.com", time.Now().Add(-48*time.Hour), nil); err != nil {
		t.Fatal(err)
	}
	if err := e.Fake.Remove("b.user@example.com"); err != nil {
		t.Fatal(err)
	}
	e.Creds.AddMember("stray.member@example.com")
	summary, err := sh.RefreshSubscriptions(ctx)
	if err != nil || !strings.Contains(summary, "google_only=1 db_only=1") || !strings.Contains(summary, "iam_revoked=0 iam_granted=0 iam_shadow_skipped=1") {
		t.Fatalf("refresh = %q %v", summary, err)
	}
	if members, _ := e.Creds.Members(ctx); !slices.Contains(members, "stray.member@example.com") {
		t.Fatalf("group changed in shadow mode: %v", members)
	}
	devs := openDeviations(t, e)
	legacy, okL := devs["GOOGLE_ONLY kim.legacy@example.com"]
	gone, okG := devs["DB_ONLY b.user@example.com"]
	if !okL || !okG || len(devs) != 2 {
		t.Fatalf("deviations = %+v", devs)
	}

	// Resolutions that write to Google are refused; the ones that align the
	// portal on Google work.
	wantConflict(t, sh.ResolveDeviation(ctx, shadowAdmin, legacy.ID, service.DevActionRemove), "remove from Google")
	wantConflict(t, sh.ResolveDeviation(ctx, shadowAdmin, gone.ID, service.DevActionReassign), "reassign")
	if got := googleUsers(t, e); !slices.Equal(got, []string{"a.user@example.com", "kim.legacy@example.com"}) {
		t.Fatalf("google users = %v", got)
	}
	if len(openDeviations(t, e)) != 2 {
		t.Fatal("a refused resolution closed the deviation")
	}
	if err := sh.ResolveDeviation(ctx, shadowAdmin, legacy.ID, service.DevActionBackport); err != nil {
		t.Fatalf("back-port: %v", err)
	}
	if a, err := e.DB.ActiveAssignment(ctx, "kim.legacy@example.com"); err != nil || a.Source != domain.SourceReconciled {
		t.Fatalf("back-ported record = %+v %v", a, err)
	}
	if members, _ := e.Creds.Members(ctx); slices.Contains(members, "kim.legacy@example.com") {
		t.Fatal("back-port granted the IAM bundle in shadow mode")
	}
	if err := sh.ResolveDeviation(ctx, shadowAdmin, gone.ID, service.DevActionClose); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Stable: further refreshes open nothing new and still write nothing.
	for i := 0; i < 2; i++ {
		if _, err := sh.RefreshSubscriptions(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if devs := openDeviations(t, e); len(devs) != 0 {
		t.Fatalf("deviations after alignment = %+v", devs)
	}
	if got := googleUsers(t, e); !slices.Equal(got, []string{"a.user@example.com", "kim.legacy@example.com"}) {
		t.Fatalf("google users = %v", got)
	}

	// The waiting list is kept, not served.
	if summary, err := sh.ProcessQueue(ctx); err != nil || !strings.Contains(summary, "read-only shadow mode") {
		t.Fatalf("queue = %q %v", summary, err)
	}

	// Every skipped write left an audit entry.
	skips := shadowSkips(t, e)
	for _, want := range []string{
		gcp.ShadowGrant + ":c.user@example.com",        // request
		gcp.ShadowUnassign + ":a.user@example.com",     // purge, admin removal
		gcp.ShadowUnassign + ":kim.legacy@example.com", // deviation "remove"
		gcp.ShadowAssign + ":b.user@example.com",       // deviation "reassign"
		gcp.ShadowGrant + ":kim.legacy@example.com",    // back-port
		gcp.ShadowRevoke + ":stray.member@example.com", // group reconciliation
		gcp.ShadowRevoke + ":b.user@example.com",       // deviation "close"
	} {
		if !slices.Contains(skips, want) {
			t.Errorf("no shadow_skip audit entry for %s (got %v)", want, skips)
		}
	}
}

// Shadow mode during an order switch: the other tool moves the licenses. The
// database records follow the switch with their dates, nobody is assigned,
// requeued or notified, and the users not moved yet are DB_ONLY deviations
// that heal by themselves.
func TestShadowOrderSwitch(t *testing.T) {
	e := testenv.New(t, 3)
	users := []string{"a.user@example.com", "b.user@example.com", "c.user@example.com"}
	assigned := map[string]time.Time{}
	for _, u := range users {
		_, res := e.Request(t, u)
		mustOutcome(t, res, service.OutcomeAssigned)
		a, err := e.DB.ActiveAssignment(ctx, u)
		if err != nil {
			t.Fatal(err)
		}
		assigned[u] = a.AssignedAt
	}
	mails := len(e.Mails.To("c.user@example.com"))
	sh := e.ShadowService()

	next, err := e.Fake.Rollover(2) // smaller pool: the portal itself would requeue one user
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Fake.Seed("a.user@example.com", time.Now(), nil); err != nil { // already moved by the other tool
		t.Fatal(err)
	}
	summary, err := sh.RefreshSubscriptions(ctx)
	if err != nil || !strings.Contains(summary, "migrated=3 requeued=0") || !strings.Contains(summary, "db_only=2") {
		t.Fatalf("refresh = %q %v", summary, err)
	}
	cur, _ := e.DB.CurrentSubscription(ctx)
	if cur.ID != next {
		t.Fatalf("current = %s, want %s", cur.ID, next)
	}
	for _, u := range users {
		a, err := e.DB.ActiveAssignment(ctx, u)
		if err != nil || a.SubscriptionID != next || !a.AssignedAt.Equal(assigned[u]) {
			t.Fatalf("%s after the switch: %+v %v", u, a, err)
		}
	}
	if got := googleUsers(t, e); !slices.Equal(got, []string{"a.user@example.com"}) {
		t.Fatalf("new pool = %v (the portal assigned in shadow mode)", got)
	}
	if n, _ := e.DB.QueueDepth(ctx); n != 0 {
		t.Fatalf("queue depth = %d", n)
	}
	if got := len(e.Mails.To("c.user@example.com")); got != mails {
		t.Fatalf("%d e-mail(s) sent during a shadow order switch", got-mails)
	}

	// The other tool catches up for b: its deviation heals, c's stays.
	if err := e.Fake.Seed("b.user@example.com", time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := sh.RefreshSubscriptions(ctx); err != nil {
		t.Fatal(err)
	}
	devs := openDeviations(t, e)
	if _, ok := devs["DB_ONLY c.user@example.com"]; !ok || len(devs) != 1 {
		t.Fatalf("deviations = %+v", devs)
	}
	if skips := shadowSkips(t, e); !slices.Contains(skips, gcp.ShadowAssign+":b.user@example.com") || !slices.Contains(skips, gcp.ShadowAssign+":c.user@example.com") {
		t.Fatalf("shadow_skip entries = %v", skips)
	}
}

// Subscriptions history: an order that ends, then is cancelled, stays in the
// database with its dates, its last known seat count and its successor.
func TestSubscriptionsHistory(t *testing.T) {
	e := testenv.New(t, 3)
	old, _ := e.DB.CurrentSubscription(ctx)
	if old.SeatsLastKnown != 3 || old.SeatsKnownAt == nil || old.Cancelled {
		t.Fatalf("first order = %+v", old)
	}
	next, err := e.Fake.Rollover(5)
	if err != nil {
		t.Fatal(err)
	}
	history := func() map[string]store.Subscription {
		t.Helper()
		if _, err := e.Svc.RefreshSubscriptions(ctx); err != nil {
			t.Fatal(err)
		}
		list, err := e.DB.ListSubscriptions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]store.Subscription{}
		for _, s := range list {
			out[s.ID] = s
		}
		return out
	}

	h := history()
	ended := h[old.ID]
	if len(h) != 2 || ended.State != "INACTIVE" || ended.SeatsTotal != 0 || ended.SeatsLastKnown != 3 ||
		ended.ReplacedBy == nil || *ended.ReplacedBy != next || ended.StartTime == nil || ended.InactiveSince == nil {
		t.Fatalf("ended order = %+v", ended)
	}
	if cur := h[next]; !cur.IsCurrent || cur.State != "ACTIVE" || cur.SeatsLastKnown != 5 {
		t.Fatalf("current order = %+v", cur)
	}

	if err := e.Fake.Cancel(old.ID); err != nil {
		t.Fatal(err)
	}
	h = history()
	if c := h[old.ID]; !c.Cancelled || c.SeatsLastKnown != 3 || !c.SeatsKnownAt.Equal(*ended.SeatsKnownAt) ||
		c.ReplacedBy == nil || !c.StartTime.Equal(*ended.StartTime) {
		t.Fatalf("cancelled order = %+v", c)
	}

	// The current pool reading 0 does not erase the history either.
	if err := e.Fake.SetSeats(0); err != nil {
		t.Fatal(err)
	}
	if c := history()[next]; c.SeatsTotal != 0 || c.SeatsLastKnown != 5 {
		t.Fatalf("emptied order = %+v", c)
	}

	// Detection settings narrowed afterwards: the stored orders stay in the
	// history, as inactive — an order that is not detected is never used.
	e.Cfg.OrderMatch = regexp.MustCompile(`no such product`)
	h = history()
	if len(h) != 2 || h[next].State != "INACTIVE" || h[old.ID].SeatsLastKnown != 3 || h[next].SeatsLastKnown != 5 {
		t.Fatalf("history after narrowing the detection = %+v", h)
	}
}

// A request buffered before the shadow mode was switched on is resumed after
// it is switched off: meanwhile the retry job and "retry now" leave the
// request, its buffer entry (attempts included) and its seat untouched.
func TestShadowKeepsBufferedRequests(t *testing.T) {
	const who = "nina.slow@example.com" // the first assign call hangs
	e := testenv.New(t, 1)
	_, res := e.Request(t, who)
	mustOutcome(t, res, service.OutcomeBuffered)
	entry, err := e.DB.PendingBuffer(ctx, who)
	if err != nil {
		t.Fatal(err)
	}
	mails := len(e.Mails.To(who))
	sh := e.ShadowService()

	for i := 0; i < 2; i++ {
		summary, err := sh.RetryBuffer(ctx)
		if err != nil || !strings.Contains(summary, "read-only shadow mode") {
			t.Fatalf("retry #%d = %q %v", i+1, summary, err)
		}
	}
	_, err = sh.RetryBufferEntry(ctx, shadowAdmin, entry.ID)
	wantConflict(t, err, "retry now")

	req, err := e.DB.GetRequest(ctx, entry.RequestID)
	if err != nil || req.Status != domain.ReqBuffered || req.ReservedAt == nil || req.CompletedAt != nil || req.FailureReason != nil {
		t.Fatalf("request after the shadow retries = %+v %v", req, err)
	}
	kept, err := e.DB.PendingBuffer(ctx, who)
	if err != nil || kept.ID != entry.ID || kept.Attempts != entry.Attempts || kept.Stage != entry.Stage {
		t.Fatalf("buffer entry = %+v %v, want %+v untouched", kept, err, entry)
	}
	if n, _ := e.DB.ReservedSeats(ctx, 0); n != 1 {
		t.Fatalf("reserved seats = %d, want 1", n)
	}
	if got := len(e.Mails.To(who)); got != mails {
		t.Fatalf("%d e-mail(s) sent by a retry that did nothing", got-mails)
	}
	if got := googleUsers(t, e); len(got) != 0 {
		t.Fatalf("google users = %v", got)
	}

	// Shadow mode off: the next retry completes the request.
	if _, err := e.Svc.RetryBuffer(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := e.DB.ActiveAssignment(ctx, who); err != nil {
		t.Fatalf("buffered request not resumed after the shadow mode: %v", err)
	}
}
