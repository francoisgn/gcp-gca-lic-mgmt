-- =============================================================================
-- 0008 — Assigned-by on every administrator-provided license.
-- =============================================================================

-- assigned_by names the administrator who provided a license. It used to be
-- left empty when the license was created later by a job (waiting list served
-- or buffer retried after an approval or a manual assignment). The service
-- now fills it on every path; this fills the existing records from the
-- decision of their request. Only empty values are written, automatic
-- assignments (no approval) stay empty.
UPDATE license_assignments a
   SET assigned_by = r.decided_by
  FROM license_requests r
 WHERE r.id = a.request_id
   AND a.assigned_by IS NULL
   AND a.source = 'ADMIN'
   AND r.decision = 'APPROVED'
   AND r.decided_by IS NOT NULL;
