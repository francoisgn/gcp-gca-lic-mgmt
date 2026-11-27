package service

import (
	"testing"
	"time"

	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/domain"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/store"
)

// The purge projection: which day a license is counted in, at the boundaries
// of the days and of the purge rule, and never twice.
func TestPurgeProjectionDays(t *testing.T) {
	now := time.Date(2030, 3, 10, 9, 0, 0, 0, time.UTC)
	const day, unused = 24 * time.Hour, 7 * 24 * time.Hour
	far := now.Add(365 * day)
	recent := now.Add(-time.Minute) // assigned a minute ago: unused in 7 days
	at := func(d time.Duration) *time.Time { v := now.Add(d); return &v }
	for _, c := range []struct {
		name    string
		a       store.Assignment
		wantDay int // -1: not removed within the projection
		reason  domain.EndReason
	}{
		{"expiry reached exactly now: next run", store.Assignment{AssignedAt: recent, ExpiresAt: now}, 0, domain.EndExpired},
		{"expiry passed for long: next run, once", store.Assignment{AssignedAt: recent, ExpiresAt: now.Add(-90 * day)}, 0, domain.EndExpired},
		{"expires just after now: first day", store.Assignment{AssignedAt: recent, ExpiresAt: now.Add(time.Nanosecond)}, 1, domain.EndExpired},
		{"expires exactly at the end of day 1", store.Assignment{AssignedAt: recent, ExpiresAt: now.Add(day)}, 1, domain.EndExpired},
		{"expires just after the end of day 1", store.Assignment{AssignedAt: recent, ExpiresAt: now.Add(day + time.Nanosecond)}, 2, domain.EndExpired},
		{"expires exactly at the end of the last day", store.Assignment{AssignedAt: recent, LastUsageAt: at(8 * day), ExpiresAt: now.Add(14 * day)}, 14, domain.EndExpired},
		{"expires just after the last day: outside", store.Assignment{AssignedAt: recent, LastUsageAt: at(8 * day), ExpiresAt: now.Add(14*day + time.Nanosecond)}, -1, ""},
		{"unused for exactly 7 days now: next run", store.Assignment{AssignedAt: now.Add(-unused), ExpiresAt: far}, 0, domain.EndUnused},
		{"unused for 7 days just after now: first day", store.Assignment{AssignedAt: now.Add(-unused + time.Nanosecond), ExpiresAt: far}, 1, domain.EndUnused},
		{"unused counter from the stored usage", store.Assignment{AssignedAt: now.Add(-90 * day), LastUsageAt: at(-4 * day), ExpiresAt: far}, 3, domain.EndUnused},
		{"unused counter from the order switch", store.Assignment{AssignedAt: now.Add(-90 * day), LastUsageAt: at(-30 * day), MigratedAt: at(-5*day + time.Hour), ExpiresAt: far}, 3, domain.EndUnused},
		// Both ends fall in day 2: the hourly run that comes first decides.
		{"unused 4 hours before the expiry", store.Assignment{AssignedAt: now.Add(-unused + 26*time.Hour), ExpiresAt: now.Add(30 * time.Hour)}, 2, domain.EndUnused},
		{"expiry 4 hours before unused", store.Assignment{AssignedAt: now.Add(-unused + 30*time.Hour), ExpiresAt: now.Add(26 * time.Hour)}, 2, domain.EndExpired},
		{"both reached at the same run: expired, as the purge", store.Assignment{AssignedAt: now.Add(-unused + 26*time.Hour), ExpiresAt: now.Add(26 * time.Hour)}, 2, domain.EndExpired},
		{"reservation: never unused", store.Assignment{AssignedAt: now.Add(-90 * day), AdminReserved: true, ExpiresAt: far}, -1, ""},
		{"reservation: its expiry applies", store.Assignment{AssignedAt: now.Add(-90 * day), AdminReserved: true, ExpiresAt: now.Add(9*day + time.Minute)}, 10, domain.EndExpired},
	} {
		days := purgeProjection([]store.Assignment{c.a}, now, unused)
		if len(days) != RedateProjectionDays+1 {
			t.Fatalf("%d days, want %d", len(days), RedateProjectionDays+1)
		}
		total := 0
		for d, n := range days {
			total += n.Expired + n.Unused
			want := PurgeCount{}
			if d == c.wantDay && c.reason == domain.EndExpired {
				want.Expired = 1
			} else if d == c.wantDay {
				want.Unused = 1
			}
			if n != want {
				t.Errorf("%s: day %d = %+v, want %+v", c.name, d, n, want)
			}
		}
		if wantTotal := map[bool]int{true: 1, false: 0}[c.wantDay >= 0]; total != wantTotal {
			t.Errorf("%s: counted %d time(s), want %d", c.name, total, wantTotal)
		}
		// The day of the projection is the day of the real rule: not removed
		// at the last run of the day before, removed at the last run of the day.
		if c.wantDay > 0 {
			if _, gone := purgeReason(c.a, nil, now.Add(time.Duration(c.wantDay-1)*day), unused); gone {
				t.Errorf("%s: already removed at the end of day %d", c.name, c.wantDay-1)
			}
			if _, gone := purgeReason(c.a, nil, now.Add(time.Duration(c.wantDay)*day), unused); !gone {
				t.Errorf("%s: not removed at the end of day %d", c.name, c.wantDay)
			}
		}
	}
}

// Classification of a re-date, without database: scope, counts, changes and
// the "removed at once" warning.
func TestPlanRedate(t *testing.T) {
	now := time.Date(2030, 3, 10, 9, 0, 0, 0, time.UTC)
	const day, unused = 24 * time.Hour, 7 * 24 * time.Hour
	adopted, usage := now.Add(-2*day), now.Add(-day)
	lic := func(id int64, email string) store.Assignment {
		return store.Assignment{ID: id, UserEmail: email, AssignedAt: adopted, ExpiresAt: now.Add(30 * day), Duration: "1M",
			BackportedAt: &adopted, LastUsageAt: &usage}
	}
	grant := func(email string, assigned, expires time.Duration) store.ExternalGrant {
		return store.ExternalGrant{UserEmail: email, AssignedAt: now.Add(assigned), ExpiresAt: now.Add(expires), Duration: "6M"}
	}
	portal := lic(1, "portal@example.com")
	portal.BackportedAt = nil
	reserved := lic(2, "reserved@example.com")
	reserved.AdminReserved = true
	same := lic(3, "same@example.com")
	same.AssignedAt, same.ExpiresAt, same.Duration = now.Add(-100*day), now.Add(80*day), "6M"
	durationOnly := lic(4, "duration@example.com") // same dates as the grant, another duration
	stale := lic(8, "stale@example.com")           // already removable: the re-date is not the cause
	stale.LastUsageAt, stale.AssignedAt = nil, now.Add(-20*day)
	noUsage := lic(9, "nousage@example.com") // never used: an older assignment date makes it unused
	noUsage.LastUsageAt = nil
	active := []store.Assignment{portal, reserved, same, durationOnly, lic(5, "zoe@example.com"), lic(6, "nogrant@example.com"),
		lic(7, "Lapsed@example.com"), stale, noUsage}
	grants := []store.ExternalGrant{
		grant("portal@example.com", -100*day, -day), grant("reserved@example.com", -100*day, -day),
		grant("same@example.com", -100*day, 80*day), grant("duration@example.com", -2*day, 30*day),
		grant("zoe@example.com", -100*day, 3*day), grant("lapsed@example.com", -100*day, -day),
		grant("stale@example.com", -100*day, -day), grant("nousage@example.com", -100*day, 80*day),
		grant("gone@example.com", -100*day, 80*day), // no active license
	}
	plan := planRedate(active, grants, now, unused, 7)
	r := plan.report
	if r.Grants != 9 || r.Active != 9 || r.Eligible != 7 || r.Changed != 5 || r.Unchanged != 1 || r.WithoutGrant != 1 || r.Reserved != 1 {
		t.Fatalf("counts = %+v", r)
	}
	if r.RemovedAtOnce != (PurgeCount{Expired: 1, Unused: 1}) {
		t.Errorf("removed at once = %+v", r.RemovedAtOnce)
	}
	// Removed at once first, then by e-mail.
	var order []string
	for _, c := range plan.changes {
		order = append(order, c.UserEmail+":"+string(c.RemovedAtOnce))
	}
	want := []string{"Lapsed@example.com:EXPIRED", "nousage@example.com:UNUSED", "duration@example.com:", "stale@example.com:", "zoe@example.com:"}
	if len(order) != len(want) {
		t.Fatalf("changes = %v", order)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Errorf("change %d = %s, want %s", i, order[i], want[i])
		}
	}
	// Day 0 shows what the next purge removes with the new dates.
	if d := r.Projection[0]; d.Current != (PurgeCount{Unused: 1}) || d.New != (PurgeCount{Expired: 2, Unused: 1}) || !d.To.Equal(now) {
		t.Errorf("day 0 = %+v", d)
	}
	if d := r.Projection[3]; d.New != (PurgeCount{Expired: 1}) || !d.From.Equal(now.Add(2*day)) || !d.To.Equal(now.Add(3*day)) {
		t.Errorf("day 3 = %+v", d)
	}
	// Without any grant, nothing changes and both projections are the same.
	empty := planRedate(active, nil, now, unused, 7).report
	if empty.Grants != 0 || empty.Changed != 0 || empty.Unchanged != 0 || empty.WithoutGrant != 7 || len(empty.Changes) != 0 {
		t.Fatalf("no grant: %+v", empty)
	}
	for _, d := range empty.Projection {
		if d.Current != d.New {
			t.Errorf("no grant: day %d differs: %+v", d.Day, d)
		}
	}
}
