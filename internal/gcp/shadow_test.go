package gcp

import (
	"context"
	"errors"
	"testing"
	"time"

	"cloud.google.com/go/commerce/consumer/procurement/apiv1/procurementpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// In shadow mode no write reaches the wrapped implementation, each one is
// reported to the hook, and the reads still go through.
func TestShadowWrappers(t *testing.T) {
	ctx := context.Background()
	fake, _ := NewFakeLicensing("", 3, 0, 0)
	orders, _ := fake.ListOrders(ctx)
	order := orders[0].Name
	if err := fake.Assign(ctx, order, []string{"a@example.com"}); err != nil {
		t.Fatal(err)
	}
	creds := &FakeCredentials{}
	creds.AddMember("a@example.com")

	var skipped []string
	hook := func(_ context.Context, op, target string, users []string) {
		skipped = append(skipped, op+" "+target+" "+users[0])
	}
	lic := ShadowLicensing(fake, hook)
	grp := ShadowCredentials(creds, hook)

	for name, err := range map[string]error{
		"assign":   lic.Assign(ctx, order, []string{"b@example.com"}),
		"unassign": lic.Unassign(ctx, order, []string{"a@example.com"}),
		"grant":    grp.Grant(ctx, "b@example.com"),
		"revoke":   grp.Revoke(ctx, "a@example.com"),
	} {
		if !errors.Is(err, ErrShadowSkipped) {
			t.Errorf("%s: err = %v, want ErrShadowSkipped", name, err)
		}
	}
	if len(skipped) != 4 {
		t.Fatalf("hook calls = %v", skipped)
	}
	// Reads go through, and show that nothing changed.
	if got, err := lic.ListOrders(ctx); err != nil || len(got) != 1 {
		t.Fatalf("ListOrders = %v %v", got, err)
	}
	if pool, err := lic.GetPool(ctx, order); err != nil || pool.Assigned() != 1 {
		t.Fatalf("pool = %+v %v", pool, err)
	}
	if users, err := lic.Enumerate(ctx, order); err != nil || len(users) != 1 || users[0].Email != "a@example.com" {
		t.Fatalf("users = %+v %v", users, err)
	}
	if members, err := grp.Members(ctx); err != nil || len(members) != 1 || members[0] != "a@example.com" {
		t.Fatalf("members = %v %v", members, err)
	}
}

// The product of an order is read from the offers of its line items, the
// cancelled ones included: a fully cancelled order keeps its offer and dates.
func TestToOrder(t *testing.T) {
	start, end := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	item := func(offer string, dated bool) *procurementpb.LineItem {
		info := &procurementpb.LineItemInfo{Offer: offer}
		if dated {
			info.Subscription = &procurementpb.Subscription{StartTime: timestamppb.New(start), EndTime: timestamppb.New(end), AutoRenewalEnabled: true}
		}
		return &procurementpb.LineItem{LineItemInfo: info}
	}

	active := toOrder(&procurementpb.Order{Name: "billingAccounts/X/orders/1", DisplayName: "Some order",
		LineItems:          []*procurementpb.LineItem{item("services/a.example/standardOffers/support", false), item("services/b.example/standardOffers/seats", true)},
		CancelledLineItems: []*procurementpb.LineItem{item("services/b.example/standardOffers/seats", true), item("services/c.example/standardOffers/old", true)}})
	if active.Cancelled || active.Offer != "services/b.example/standardOffers/seats" || len(active.Offers) != 3 ||
		active.Start == nil || !active.Start.Equal(start) || active.End == nil || !active.End.Equal(end) || !active.AutoRenew {
		t.Fatalf("active order = %+v", active)
	}

	cancelled := toOrder(&procurementpb.Order{Name: "billingAccounts/X/orders/2",
		CancelledLineItems: []*procurementpb.LineItem{item("services/b.example/standardOffers/seats", true)}})
	if !cancelled.Cancelled || cancelled.Offer != "services/b.example/standardOffers/seats" || len(cancelled.Offers) != 1 ||
		cancelled.Start == nil || !cancelled.Start.Equal(start) || cancelled.ActiveAt(start.AddDate(0, 1, 0)) {
		t.Fatalf("cancelled order = %+v", cancelled)
	}

	// Mixed: the active line item carries no subscription window. The expired
	// window of a cancelled line item must not date the order (it would make
	// an order that still has an active line item look ended).
	mixed := toOrder(&procurementpb.Order{Name: "billingAccounts/X/orders/4",
		LineItems:          []*procurementpb.LineItem{item("services/b.example/standardOffers/seats", false)},
		CancelledLineItems: []*procurementpb.LineItem{item("services/c.example/standardOffers/old", true)}})
	if mixed.Cancelled || mixed.Start != nil || mixed.End != nil || mixed.AutoRenew || len(mixed.Offers) != 2 ||
		mixed.Offer != "services/b.example/standardOffers/seats" || !mixed.ActiveAt(end.AddDate(1, 0, 0)) {
		t.Fatalf("mixed order = %+v", mixed)
	}

	if empty := toOrder(&procurementpb.Order{Name: "billingAccounts/X/orders/3"}); !empty.Cancelled || empty.Offer != "" || empty.Start != nil {
		t.Fatalf("empty order = %+v", empty)
	}
}
