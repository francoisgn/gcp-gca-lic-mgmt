-- =============================================================================
-- 0005 — External grants: license dates known outside the portal.
-- =============================================================================

-- Optional reference data filled by a deployment-specific importer: for a
-- user, the dates and the duration of the license as granted by another
-- system (a previous license tool, a spreadsheet, a ticketing export...).
-- Used when the portal adopts a license found in Google only (back-port):
-- these dates win over the ones reported by Google, which are reset each time
-- the order (subscription) is replaced. An empty table (the default) changes
-- nothing. One row per user, e-mail lower-cased.
CREATE TABLE external_grants (
    user_email  TEXT PRIMARY KEY CHECK (user_email = lower(user_email)),
    assigned_at TIMESTAMPTZ NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL,
    duration    TEXT NOT NULL CHECK (duration ~ '^[1-9][0-9]*[dwMY]$'), -- domain.Duration: 7d, 1M, 1Y...
    imported_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (expires_at > assigned_at)
);
