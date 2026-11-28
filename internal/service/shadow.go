package service

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/gcp"
	"github.com/francoisgn/gcp-gca-lic-mgmt/internal/store"
)

// Read-only shadow mode (GCP_READ_ONLY_SHADOW=true, see gcp/shadow.go): the
// portal observes Google while another tool stays the only writer.
//
// Rule followed by every caller of a Google write: a skipped write never
// records the action it stands for. The license is not recorded as assigned,
// not closed as removed, and the user receives no e-mail about an action
// that did not happen. The license records therefore keep describing Google
// — they are fed by the reconciliation (deviations) and by the back-port,
// which only write to the database — and nothing can loop: the same would-be
// action is simply reported again by the next run of the job.
//
// What a skipped write does leave in the database:
//   - one audit entry shadow_skip (see shadowHook);
//   - for a request started during the shadow mode, its end as FAILED with
//     an explicit reason (stepError). Requests that were already waiting
//     (queue, buffer) are not touched: the jobs do not resume them.

// AuditShadowSkip is the audit action of a write skipped in shadow mode.
const AuditShadowSkip = "shadow_skip"

// groupTarget is the audit target of the IAM bundle group operations.
const groupTarget = "IAM bundle group"

// ShadowSkipMessage is shown to administrators when an action needs a write
// to Google that the shadow mode refuses.
const ShadowSkipMessage = "Read-only shadow mode: nothing was changed in Google or in the portal."

// Shadow reports whether the portal runs in read-only shadow mode.
func (s *Service) Shadow() bool { return s.Cfg.ReadOnlyShadow }

// shadowHook writes the log line and the audit entry of a skipped write.
// The actor is "system": the boundary does not know who asked; the action of
// the administrator, when there is one, has its own audit entry.
func shadowHook(db *store.DB) gcp.ShadowHook {
	return func(ctx context.Context, op, target string, users []string) {
		if target == "" {
			target = groupTarget
		}
		auditShadowSkip(ctx, db, op, target, users)
	}
}

// auditShadowSkip records one skipped write (possibly about many users).
func auditShadowSkip(ctx context.Context, db *store.DB, op, target string, users []string) {
	slog.Warn("shadow mode: write to Google skipped", "op", op, "target", target, "count", len(users), "users", users)
	// Detached: the entry must be written even when the caller's deadline expired.
	actx, cancel := detached(ctx, 5*time.Second)
	defer cancel()
	if err := db.Audit(actx, "system", AuditShadowSkip, target, map[string]any{"op": op, "users": users}); err != nil {
		slog.Error("shadow mode: audit entry not written", "op", op, "err", err)
	}
}

// shadowSkipped reports whether err is a write refused by the shadow mode.
func shadowSkipped(err error) bool { return errors.Is(err, gcp.ErrShadowSkipped) }
