-- =============================================================================
-- 0009 — Admin reservation ("Assign / reserve").
-- Not to be confused with the seat reservation of migration 0002
-- (license_requests.reserved_at): that one holds a seat for a few seconds or
-- minutes while a request is being fulfilled. An admin reservation is a
-- lasting property of a license: an administrator set it aside for a user.
-- =============================================================================

-- A license reserved by an administrator ends only at its expiry or by an
-- administrator removal: it is excluded from the unused purge, from the
-- flags of the monthly directory re-check and is kept first when a new
-- subscription has fewer seats. admin_reserved_by / _at name the
-- administrator who reserved it and when (the last one, if reserved again).
ALTER TABLE license_assignments
    ADD COLUMN IF NOT EXISTS admin_reserved    BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS admin_reserved_by TEXT,
    ADD COLUMN IF NOT EXISTS admin_reserved_at TIMESTAMPTZ;

-- The request behind a manual assignment or a transfer target carries the
-- flag until its license is recorded, possibly later by a job (waiting list
-- served, buffer retried, seat lost in a subscription rollover).
ALTER TABLE license_requests
    ADD COLUMN IF NOT EXISTS admin_reservation BOOLEAN NOT NULL DEFAULT false;
