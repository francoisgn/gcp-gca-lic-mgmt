package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/domain"
)

// ActiveAssignment returns the active assignment of a user, or ErrNotFound.
func (q Q) ActiveAssignment(ctx context.Context, email string) (*Assignment, error) {
	return one[Assignment](ctx, q.db, `SELECT * FROM license_assignments WHERE user_email=$1 AND ended_at IS NULL`, email)
}

// ActiveAssignments returns every active assignment of a subscription.
func (q Q) ActiveAssignments(ctx context.Context, subscriptionID string) ([]Assignment, error) {
	return many[Assignment](ctx, q.db, `SELECT * FROM license_assignments
		WHERE subscription_id=$1 AND ended_at IS NULL ORDER BY assigned_at, id`, subscriptionID)
}

// AllActiveAssignments returns every active assignment whatever the subscription.
func (q Q) AllActiveAssignments(ctx context.Context) ([]Assignment, error) {
	return many[Assignment](ctx, q.db, `SELECT * FROM license_assignments WHERE ended_at IS NULL ORDER BY assigned_at, id`)
}

// AssignmentHistory returns the ended assignments of a user, most recent first.
func (q Q) AssignmentHistory(ctx context.Context, email string, limit int) ([]Assignment, error) {
	return many[Assignment](ctx, q.db, `SELECT * FROM license_assignments
		WHERE user_email=$1 AND ended_at IS NOT NULL ORDER BY ended_at DESC LIMIT $2`, email, limit)
}

// InsertAssignment creates an assignment and fills its id.
func (q Q) InsertAssignment(ctx context.Context, a *Assignment) error {
	return q.db.QueryRow(ctx, `INSERT INTO license_assignments
		(user_email, subscription_id, request_id, source, assigned_by, duration, assigned_at, expires_at,
		 last_usage_at, site, business_unit, role_code, backported_at, admin_reserved, admin_reserved_by, admin_reserved_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id`,
		a.UserEmail, a.SubscriptionID, a.RequestID, a.Source, a.AssignedBy, a.Duration, a.AssignedAt, a.ExpiresAt,
		a.LastUsageAt, a.Site, a.BusinessUnit, a.RoleCode, a.BackportedAt,
		a.AdminReserved, a.AdminReservedBy, a.AdminReservedAt).Scan(&a.ID)
}

// AdminReserve flags the active license of a user as reserved by an
// administrator and extends its expiry to `until` when that is later (an
// expiry is never shortened); `duration` then becomes the duration of the
// license, the one its new expiry comes from. The flags of the directory
// re-check are cleared: a reservation is not flagged. Returns the license
// before and after, or ErrNotFound when the user has no active license.
func (q Q) AdminReserve(ctx context.Context, email, admin string, duration domain.Duration, until, at time.Time) (before, after *Assignment, err error) {
	if before, err = one[Assignment](ctx, q.db, `SELECT * FROM license_assignments
		WHERE user_email=$1 AND ended_at IS NULL FOR UPDATE`, email); err != nil {
		return nil, nil, err
	}
	after, err = one[Assignment](ctx, q.db, `UPDATE license_assignments SET
		admin_reserved = true, admin_reserved_by = $2, admin_reserved_at = $3,
		expires_at = GREATEST(expires_at, $4),
		duration = CASE WHEN $4 > expires_at THEN $5 ELSE duration END,
		drift_fields = '{}', drift_detected_at = NULL, ineligible_reason = NULL,
		dir_check_result = CASE WHEN dir_check_result IN ('CHANGED','INELIGIBLE') THEN 'OK' ELSE dir_check_result END
		WHERE id = $1 RETURNING *`, before.ID, admin, at, until, duration)
	return before, after, err
}

// EndAssignment closes an assignment with a reason.
func (q Q) EndAssignment(ctx context.Context, id int64, reason domain.EndReason, actor string, at time.Time) error {
	_, err := q.db.Exec(ctx, `UPDATE license_assignments SET ended_at=$2, end_reason=$3, ended_by=NULLIF($4,'')
		WHERE id=$1 AND ended_at IS NULL`, id, at, reason, actor)
	return err
}

// EndActiveAssignmentsByEmail closes the active assignments of the given users.
func (q Q) EndActiveAssignmentsByEmail(ctx context.Context, emails []string, reason domain.EndReason, actor string, at time.Time) (int64, error) {
	tag, err := q.db.Exec(ctx, `UPDATE license_assignments SET ended_at=$2, end_reason=$3, ended_by=NULLIF($4,'')
		WHERE user_email = ANY($1) AND ended_at IS NULL`, emails, at, reason, actor)
	return tag.RowsAffected(), err
}

// SetLastUsage records the last usage reported by Google.
func (q Q) SetLastUsage(ctx context.Context, id int64, at *time.Time) error {
	_, err := q.db.Exec(ctx, `UPDATE license_assignments SET last_usage_at=$2 WHERE id=$1`, id, at)
	return err
}

// MoveAssignment re-attaches an assignment to a new subscription (rollover).
func (q Q) MoveAssignment(ctx context.Context, id int64, subscriptionID string, at time.Time) error {
	_, err := q.db.Exec(ctx, `UPDATE license_assignments SET subscription_id=$2, migrated_at=$3 WHERE id=$1`, id, subscriptionID, at)
	return err
}

// ExpiredAssignments returns active assignments whose expiry date is passed.
func (q Q) ExpiredAssignments(ctx context.Context, now time.Time) ([]Assignment, error) {
	return many[Assignment](ctx, q.db, `SELECT * FROM license_assignments WHERE ended_at IS NULL AND expires_at <= $1`, now)
}

// CountActiveAssignments returns the number of active assignments.
func (q Q) CountActiveAssignments(ctx context.Context) (int, error) {
	return scalar[int](ctx, q.db, `SELECT count(*) FROM license_assignments WHERE ended_at IS NULL`)
}

// --- Inventory -----------------------------------------------------------------

// InventoryFilter selects active assignments for the inventory and the
// criteria-based mass removal. Empty fields are ignored.
type InventoryFilter struct {
	Search         string   `json:"search"` // substring of the e-mail
	Sites          []string `json:"sites"`
	BusinessUnits  []string `json:"businessUnits"`
	RoleCodes      []string `json:"roleCodes"`
	Sources        []string `json:"sources"`
	UnusedDaysMin  int      `json:"unusedDaysMin"`  // no activity for at least N days (see unusedSQL); never a reservation
	ExpiresInDays  int      `json:"expiresInDays"`  // expires within N days (>0)
	AssignedBefore string   `json:"assignedBefore"` // YYYY-MM-DD
	AccountType    string   `json:"accountType"`    // "" | internal | external
	// DirectoryCheck: CHANGED (directory data changed), INELIGIBLE (no longer
	// eligible), ERROR (last check failed), UNCHECKED (never checked).
	DirectoryCheck []string `json:"directoryCheck"`
	AdminReserved  bool     `json:"adminReserved"` // only the licenses reserved by an administrator
}

// lastActivitySQL is the start of the "unused" counter of a license, as far
// as the database knows it: the most recent of the assignment date, the
// subscription rollover date and the last usage stored (GREATEST ignores
// NULLs). It is the database side of the purge rule (service.lastActivity),
// which also reads the last usage Google reports at that moment: a license
// the purge keeps because of a database date is never "unused" here. The
// stored usage follows Google's with the delay of the subscription refresh.
// The verb is the column prefix ("" or "a.").
const lastActivitySQL = `GREATEST(%[1]sassigned_at, %[1]smigrated_at, %[1]slast_usage_at)`

// unusedSQL selects the licenses unused since the instant that follows it
// (see UnusedSince). Licenses reserved by an administrator are never unused:
// the purge does not remove them for lack of usage (service.purgeReason), so
// the filter, the counters and the mass removal by criteria leave them out.
const unusedSQL = `NOT %[1]sadmin_reserved AND ` + lastActivitySQL + ` <= `

// UnusedSince returns the instant at or before which the last activity of a
// license makes it unused for `days` days at `now` — the comparison of the
// purge rule (now - last activity >= days x 24 h).
func UnusedSince(now time.Time, days int) time.Time {
	return now.Add(-time.Duration(days) * 24 * time.Hour)
}

// where builds the SQL predicate and arguments of a filter. externalSuffix
// is the local-part suffix identifying external accounts (".external").
func (f InventoryFilter) where(now time.Time, externalSuffix string) (string, []any) {
	conds := []string{"ended_at IS NULL"}
	var args []any
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, strings.ReplaceAll(cond, "?", fmt.Sprintf("$%d", len(args))))
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		add("user_email ILIKE ?", "%"+s+"%")
	}
	if len(f.Sites) > 0 {
		add("site = ANY(?)", f.Sites)
	}
	if len(f.BusinessUnits) > 0 {
		add("business_unit = ANY(?)", f.BusinessUnits)
	}
	if len(f.RoleCodes) > 0 {
		codes := make([]string, len(f.RoleCodes))
		for i, c := range f.RoleCodes {
			codes[i] = strings.ToLower(strings.TrimSpace(c))
		}
		add("lower(role_code) = ANY(?)", codes)
	}
	if len(f.Sources) > 0 {
		add("source = ANY(?)", f.Sources)
	}
	if f.UnusedDaysMin > 0 {
		add(fmt.Sprintf(unusedSQL, "")+"?", UnusedSince(now, f.UnusedDaysMin))
	}
	if f.AdminReserved {
		conds = append(conds, "admin_reserved")
	}
	if f.ExpiresInDays > 0 {
		add("expires_at <= ?", now.AddDate(0, 0, f.ExpiresInDays))
	}
	if t, err := time.Parse("2006-01-02", f.AssignedBefore); err == nil {
		add("assigned_at < ?", t)
	}
	switch suffix := strings.ToLower(externalSuffix); {
	case suffix != "" && f.AccountType == "external":
		add("right(split_part(user_email, '@', 1), length(?::text)) = ?", suffix) // same $n twice
	case suffix != "" && f.AccountType == "internal":
		add("right(split_part(user_email, '@', 1), length(?::text)) <> ?", suffix)
	}
	var checks []string
	for _, c := range f.DirectoryCheck {
		switch c {
		case "CHANGED":
			checks = append(checks, "cardinality(drift_fields) > 0")
		case "INELIGIBLE":
			checks = append(checks, "ineligible_reason IS NOT NULL")
		case "ERROR":
			checks = append(checks, "dir_check_result = 'ERROR'")
		case "UNCHECKED":
			checks = append(checks, "dir_checked_at IS NULL")
		}
	}
	if len(checks) > 0 {
		conds = append(conds, "("+strings.Join(checks, " OR ")+")")
	}
	return strings.Join(conds, " AND "), args
}

// Inventory returns one page of the active assignments matching a filter
// (most recent first) and the number of matching assignments.
func (q Q) Inventory(ctx context.Context, f InventoryFilter, externalSuffix string, now time.Time, limit, offset int) ([]Assignment, int, error) {
	where, args := f.where(now, externalSuffix)
	total, err := scalar[int](ctx, q.db, `SELECT count(*) FROM license_assignments WHERE `+where, args...)
	if err != nil {
		return nil, 0, err
	}
	rows, err := many[Assignment](ctx, q.db, fmt.Sprintf(`SELECT * FROM license_assignments WHERE %s
		ORDER BY assigned_at DESC, id DESC LIMIT %d OFFSET %d`, where, limit, max(offset, 0)), args...)
	return rows, total, err
}

// ConsumptionRow is the license consumption of one business unit or role code.
type ConsumptionRow struct {
	Key         *string `db:"key" json:"key"` // nil: unknown (no directory data)
	Licenses    int     `db:"licenses" json:"licenses"`
	Unused      int     `db:"unused" json:"unused"`
	External    int     `db:"external" json:"external"`
	Allowlisted bool    `db:"allowlisted" json:"allowlisted"` // role code in the allowlist
}

// Consumption groups the active assignments by business unit (by = "bu") or
// role code (by = "role_code"). Unused and external use the inventory filter rules,
// so a row and the inventory filtered on its key give the same numbers;
// unusedSince comes from UnusedSince.
func (q Q) Consumption(ctx context.Context, by, externalSuffix string, unusedSince time.Time) ([]ConsumptionRow, error) {
	key, join, allowlisted := "a.business_unit", "", "false"
	if by == "role_code" {
		key = "lower(a.role_code)"
		join = "LEFT JOIN allowed_role_codes g ON g.code = lower(a.role_code)"
		allowlisted = "bool_or(g.code IS NOT NULL)"
	}
	return many[ConsumptionRow](ctx, q.db, `SELECT `+key+` AS key, count(*)::int AS licenses,
		(count(*) FILTER (WHERE `+fmt.Sprintf(unusedSQL, "a.")+`$1))::int AS unused,
		(count(*) FILTER (WHERE $2 <> '' AND right(split_part(a.user_email, '@', 1), length($2::text)) = $2))::int AS external,
		`+allowlisted+` AS allowlisted
		FROM license_assignments a `+join+`
		WHERE a.ended_at IS NULL GROUP BY 1 ORDER BY 2 DESC, 1`, unusedSince, strings.ToLower(externalSuffix))
}

// InventoryEmails returns every e-mail matching a filter (mass removal).
func (q Q) InventoryEmails(ctx context.Context, f InventoryFilter, externalSuffix string, now time.Time) ([]string, error) {
	where, args := f.where(now, externalSuffix)
	rows, err := q.db.Query(ctx, `SELECT user_email FROM license_assignments WHERE `+where+` ORDER BY user_email`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Facets are the distinct values used to build the filter chips.
type Facets struct {
	Sites         []string `json:"sites"`
	BusinessUnits []string `json:"businessUnits"`
	Sources       []string `json:"sources"`
}

// InventoryFacets returns the distinct values of the filterable columns.
func (q Q) InventoryFacets(ctx context.Context) (Facets, error) {
	var f Facets
	err := q.db.QueryRow(ctx, `SELECT
		COALESCE(array_agg(DISTINCT site) FILTER (WHERE site IS NOT NULL), '{}'),
		COALESCE(array_agg(DISTINCT business_unit) FILTER (WHERE business_unit IS NOT NULL), '{}'),
		COALESCE(array_agg(DISTINCT source), '{}')
		FROM license_assignments WHERE ended_at IS NULL`).Scan(&f.Sites, &f.BusinessUnits, &f.Sources)
	return f, err
}

// --- Re-date from external grants -------------------------------------------

// LockAdoptedAssignments locks the active adopted (back-ported) licenses for
// the rest of the transaction, so their dates cannot change between the
// moment a re-date is computed and the moment it is written.
func (q Q) LockAdoptedAssignments(ctx context.Context) error {
	_, err := q.db.Exec(ctx, `SELECT id FROM license_assignments
		WHERE ended_at IS NULL AND backported_at IS NOT NULL ORDER BY id FOR UPDATE`)
	return err
}

// Redate is the new dates and duration of one active license.
type Redate struct {
	ID         int64
	AssignedAt time.Time
	ExpiresAt  time.Time
	Duration   domain.Duration
}

// RedateAssignments writes the dates and the duration of the given active
// licenses in one statement and returns the number of licenses updated.
// Nothing else is touched: the last usage, the rollover date and the
// reservation flags are kept.
func (q Q) RedateAssignments(ctx context.Context, changes []Redate) (int64, error) {
	if len(changes) == 0 {
		return 0, nil
	}
	ids := make([]int64, len(changes))
	assigned := make([]time.Time, len(changes))
	expires := make([]time.Time, len(changes))
	durations := make([]string, len(changes))
	for i, c := range changes {
		ids[i], assigned[i], expires[i], durations[i] = c.ID, c.AssignedAt, c.ExpiresAt, string(c.Duration)
	}
	tag, err := q.db.Exec(ctx, `UPDATE license_assignments a
		SET assigned_at = v.assigned_at, expires_at = v.expires_at, duration = v.duration
		FROM unnest($1::bigint[], $2::timestamptz[], $3::timestamptz[], $4::text[]) AS v(id, assigned_at, expires_at, duration)
		WHERE a.id = v.id AND a.ended_at IS NULL`, ids, assigned, expires, durations)
	return tag.RowsAffected(), err
}
