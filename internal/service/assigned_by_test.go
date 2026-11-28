package service_test

import (
	"testing"

	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/domain"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/service"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/store"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/testenv"
)

const (
	adminA = "alex.martin@example.com"
	adminB = "sam.lee@example.com"
)

// wantAssignedBy checks the provider recorded on the active license of a user
// ("" = automatic assignment, nobody).
func wantAssignedBy(t *testing.T, e *testenv.Env, email, admin string, src domain.AssignmentSource) {
	t.Helper()
	a, err := e.DB.ActiveAssignment(ctx, email)
	if err != nil {
		t.Fatalf("%s: no active license: %v", email, err)
	}
	got := ""
	if a.AssignedBy != nil {
		got = *a.AssignedBy
	}
	if got != admin || a.Source != src {
		t.Fatalf("%s: assigned_by = %q (source %s), want %q (source %s)", email, got, a.Source, admin, src)
	}
}

// The administrator who provides a license is recorded on every path: manual
// assignment, transfer target, approval — served at once, or later by the
// queue job once a seat is free. Automatic assignments name nobody.
func TestAssignedByOnEveryPath(t *testing.T) {
	e := testenv.New(t, 2)

	_, res := e.Request(t, "auto.user@example.com")
	mustOutcome(t, res, service.OutcomeAssigned)
	wantAssignedBy(t, e, "auto.user@example.com", "", domain.SourceAuto)

	res, err := e.Svc.AdminAssign(ctx, adminA, "manual.user@example.com", "1M")
	if err != nil {
		t.Fatal(err)
	}
	mustOutcome(t, res, service.OutcomeAssigned)
	wantAssignedBy(t, e, "manual.user@example.com", adminA, domain.SourceAdmin)

	// Pool exhausted: an approval, a manual assignment and an automatic
	// request wait in the queue; the job that serves them has no actor.
	dir, _ := e.Request(t, "anna.ko@example.com")
	if _, err := e.Svc.Escalate(ctx, e.User("anna.ko@example.com"), dir.RequestID,
		service.EscalationInput{Division: "D", Entity: "E", Project: "P", Reason: escReason}); err != nil {
		t.Fatal(err)
	}
	if res, err = e.Svc.Approve(ctx, adminB, dir.RequestID); err != nil {
		t.Fatal(err)
	}
	mustOutcome(t, res, service.OutcomeQueued)
	if res, err = e.Svc.AdminAssign(ctx, adminA, "queued.manual@example.com", "1M"); err != nil {
		t.Fatal(err)
	}
	mustOutcome(t, res, service.OutcomeQueued)
	_, res = e.Request(t, "queued.auto@example.com")
	mustOutcome(t, res, service.OutcomeQueued)

	// Transfer: the target is provided by the administrator who transfers.
	if res, err = e.Svc.Transfer(ctx, adminB, "manual.user@example.com", "target.user@example.com", "1M"); err != nil {
		t.Fatal(err)
	}
	mustOutcome(t, res, service.OutcomeAssigned)
	wantAssignedBy(t, e, "target.user@example.com", adminB, domain.SourceAdmin)

	// One seat at a time, in the order of the queue.
	for _, step := range []struct {
		free, served, admin string
		src                 domain.AssignmentSource
	}{
		{"auto.user@example.com", "anna.ko@example.com", adminB, domain.SourceAdmin},
		{"target.user@example.com", "queued.manual@example.com", adminA, domain.SourceAdmin},
		{"anna.ko@example.com", "queued.auto@example.com", "", domain.SourceAuto},
	} {
		if _, err := e.Svc.Unassign(ctx, "super.admin@example.com", []string{step.free}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Svc.ProcessQueue(ctx); err != nil {
			t.Fatal(err)
		}
		wantAssignedBy(t, e, step.served, step.admin, step.src)
	}

	// The inventory exposes it ("by <admin>").
	inv, err := e.Svc.Inventory(ctx, store.InventoryFilter{Search: "queued.manual"}, 0)
	if err != nil || len(inv.Rows) != 1 || inv.Rows[0].AssignedBy == nil || *inv.Rows[0].AssignedBy != adminA {
		t.Fatalf("inventory = %+v, %v", inv.Rows, err)
	}
}

// A manual assignment that times out is finished by the buffer job: the
// license still names the administrator. The same retry of an automatic
// request names nobody, even when an administrator triggers it.
func TestAssignedByAfterBuffer(t *testing.T) {
	e := testenv.New(t, 3)
	res, err := e.Svc.AdminAssign(ctx, adminA, "nina.slow@example.com", "1M")
	if err != nil {
		t.Fatal(err)
	}
	mustOutcome(t, res, service.OutcomeBuffered)
	_, res = e.Request(t, "omar.slow@example.com")
	mustOutcome(t, res, service.OutcomeBuffered)

	buf, err := e.DB.PendingBuffer(ctx, "omar.slow@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Svc.RetryBufferEntry(ctx, adminB, buf.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Svc.RetryBuffer(ctx); err != nil {
		t.Fatal(err)
	}
	wantAssignedBy(t, e, "nina.slow@example.com", adminA, domain.SourceAdmin)
	wantAssignedBy(t, e, "omar.slow@example.com", "", domain.SourceAuto)
}
