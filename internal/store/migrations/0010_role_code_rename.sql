-- =============================================================================
-- 0010 — Generic naming of the directory role code.
-- The allowlist table, the role-code columns and their constraints take the
-- neutral name used by the code and the documentation, together with the
-- values stored under the previous name (audit actions, drift field names,
-- reasons shown to users). Renames only: no row is added or removed.
-- =============================================================================

ALTER TABLE allowed_gps_codes RENAME TO allowed_role_codes;
ALTER TABLE allowed_role_codes RENAME CONSTRAINT allowed_gps_codes_pkey TO allowed_role_codes_pkey;
ALTER TABLE allowed_role_codes RENAME CONSTRAINT allowed_gps_codes_code_check TO allowed_role_codes_code_check;

ALTER TABLE license_requests RENAME COLUMN dir_gps_code TO dir_role_code;
ALTER TABLE license_assignments RENAME COLUMN gps_code TO role_code;
ALTER TABLE license_assignments RENAME COLUMN dir_current_gps_code TO dir_current_role_code;

-- Stored values.
UPDATE audit_log SET action = 'role_code.add' WHERE action = 'gps.add';
UPDATE audit_log SET action = 'role_code.remove' WHERE action = 'gps.remove';
UPDATE license_assignments SET drift_fields = array_replace(drift_fields, 'gps_code', 'role_code')
    WHERE 'gps_code' = ANY (drift_fields);

-- Reasons recorded by the eligibility check and shown in the portal. The
-- e-mail journal (notifications) is a record of what was sent: left as is.
UPDATE license_requests
    SET dir_reason = replace(replace(dir_reason, 'No GPS code', 'No role code'), 'GPS code', 'role code')
    WHERE dir_reason LIKE '%GPS code%';
UPDATE license_assignments
    SET ineligible_reason = replace(replace(ineligible_reason, 'No GPS code', 'No role code'), 'GPS code', 'role code')
    WHERE ineligible_reason LIKE '%GPS code%';
