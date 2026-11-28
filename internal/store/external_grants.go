package store

import (
	"context"
	"time"

	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/domain"
)

// ExternalGrant mirrors a row of the external_grants table: the dates and the
// duration of a user's license as granted by a system other than the portal.
// The table is optional reference data filled by a deployment-specific
// importer; empty (the default), it changes nothing.
type ExternalGrant struct {
	UserEmail  string          `db:"user_email" json:"userEmail"`
	AssignedAt time.Time       `db:"assigned_at" json:"assignedAt"`
	ExpiresAt  time.Time       `db:"expires_at" json:"expiresAt"`
	Duration   domain.Duration `db:"duration" json:"duration"`
	ImportedAt time.Time       `db:"imported_at" json:"importedAt"`
}

// ExternalGrant returns the external grant of a user, or ErrNotFound.
func (q Q) ExternalGrant(ctx context.Context, email string) (*ExternalGrant, error) {
	return one[ExternalGrant](ctx, q.db, `SELECT * FROM external_grants WHERE user_email = lower($1)`, email)
}

// ExternalGrants returns every external grant, by e-mail.
func (q Q) ExternalGrants(ctx context.Context) ([]ExternalGrant, error) {
	return many[ExternalGrant](ctx, q.db, `SELECT * FROM external_grants ORDER BY user_email`)
}

// UpsertExternalGrant creates or replaces the external grant of a user (one
// row per user, e-mail lower-cased). The duration must be a valid duration
// code and the expiry must follow the assignment: the database refuses the
// row otherwise. ImportedAt is set by the database.
func (q Q) UpsertExternalGrant(ctx context.Context, g ExternalGrant) error {
	_, err := q.db.Exec(ctx, `INSERT INTO external_grants (user_email, assigned_at, expires_at, duration)
		VALUES (lower($1),$2,$3,$4)
		ON CONFLICT (user_email) DO UPDATE SET assigned_at=EXCLUDED.assigned_at, expires_at=EXCLUDED.expires_at,
			duration=EXCLUDED.duration, imported_at=now()`,
		g.UserEmail, g.AssignedAt, g.ExpiresAt, g.Duration)
	return err
}
