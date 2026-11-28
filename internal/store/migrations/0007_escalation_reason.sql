-- =============================================================================
-- 0007 — Escalation reason.
-- =============================================================================

-- The requester explains why an administrator should grant the license
-- although the automatic approval refused it. Mandatory for new escalations
-- (validated by the service, 10 to 1000 characters); NULL on the escalations
-- sent before this migration, displayed as "Not provided".
ALTER TABLE license_requests ADD COLUMN IF NOT EXISTS esc_reason TEXT;
