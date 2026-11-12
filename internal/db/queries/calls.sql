-- name: CreateCall :one
INSERT INTO calls (
  called_at, officer_user_id, writer_user_id, channel_id, caller_contact_id, caller_code,
  case_code_id, case_code, risk_level_id, location_id, shift_id, status, malik_ref, call_log, notes,
  started_at, closed_at, duration_sec, source, legacy_id, created_at, updated_at
) VALUES (
  @called_at, @officer_user_id, @writer_user_id, @channel_id, @caller_contact_id, @caller_code,
  @case_code_id, @case_code, @risk_level_id, @location_id, @shift_id, @status, @malik_ref, @call_log, @notes,
  @started_at, @closed_at, @duration_sec, @source, @legacy_id, @created_at, @updated_at
)
RETURNING id;

-- name: UpdateCall :exec
UPDATE calls SET
  called_at = @called_at, officer_user_id = @officer_user_id, channel_id = @channel_id,
  caller_contact_id = @caller_contact_id, caller_code = @caller_code,
  case_code_id = @case_code_id, case_code = @case_code, risk_level_id = @risk_level_id,
  location_id = @location_id, shift_id = @shift_id, status = @status, malik_ref = @malik_ref,
  call_log = @call_log, notes = @notes, closed_at = @closed_at, updated_at = @updated_at
WHERE id = @id AND deleted_at IS NULL;

-- name: SoftDeleteCall :exec
UPDATE calls SET deleted_at = ? WHERE id = ?;

-- name: GetCallView :one
SELECT c.id, c.called_at, c.officer_user_id, ou.display_name AS officer_name,
       c.writer_user_id, wu.display_name AS writer_name,
       CAST(COALESCE(ch.name, '') AS TEXT) AS channel,
       c.caller_code, CAST(COALESCE(cc.name, '') AS TEXT) AS caller_name, CAST(COALESCE(cd.name, '') AS TEXT) AS caller_dept,
       c.case_code, CAST(COALESCE(k.description, '') AS TEXT) AS case_desc, CAST(COALESCE(kt.name_ar, '') AS TEXT) AS case_type,
       CAST(COALESCE(r.label_ar, '') AS TEXT) AS risk_label, r.severity AS risk_severity,
       l.name_ar AS location, CAST(COALESCE(sh.name_ar, '') AS TEXT) AS shift,
       c.status, c.malik_ref, c.call_log, c.notes, c.closed_at, c.duration_sec, c.created_at, c.updated_at
FROM calls c
JOIN users ou ON ou.id = c.officer_user_id
JOIN users wu ON wu.id = c.writer_user_id
JOIN locations l ON l.id = c.location_id
LEFT JOIN channels ch ON ch.id = c.channel_id
LEFT JOIN contacts cc ON cc.id = c.caller_contact_id
LEFT JOIN departments cd ON cd.id = cc.department_id
LEFT JOIN case_codes k ON k.id = c.case_code_id
LEFT JOIN case_types kt ON kt.id = k.case_type_id
LEFT JOIN risk_levels r ON r.id = c.risk_level_id
LEFT JOIN shifts sh ON sh.id = c.shift_id
WHERE c.id = ? AND c.deleted_at IS NULL;

-- name: ListCallViews :many
SELECT c.id, c.called_at, c.officer_user_id, ou.display_name AS officer_name,
       c.writer_user_id, wu.display_name AS writer_name,
       CAST(COALESCE(ch.name, '') AS TEXT) AS channel,
       c.caller_code, CAST(COALESCE(cc.name, '') AS TEXT) AS caller_name, CAST(COALESCE(cd.name, '') AS TEXT) AS caller_dept,
       c.case_code, CAST(COALESCE(k.description, '') AS TEXT) AS case_desc, CAST(COALESCE(kt.name_ar, '') AS TEXT) AS case_type,
       CAST(COALESCE(r.label_ar, '') AS TEXT) AS risk_label, r.severity AS risk_severity,
       l.name_ar AS location, CAST(COALESCE(sh.name_ar, '') AS TEXT) AS shift,
       c.status, c.malik_ref, c.call_log, c.notes, c.closed_at, c.duration_sec, c.created_at, c.updated_at
FROM calls c
JOIN users ou ON ou.id = c.officer_user_id
JOIN users wu ON wu.id = c.writer_user_id
JOIN locations l ON l.id = c.location_id
LEFT JOIN channels ch ON ch.id = c.channel_id
LEFT JOIN contacts cc ON cc.id = c.caller_contact_id
LEFT JOIN departments cd ON cd.id = cc.department_id
LEFT JOIN case_codes k ON k.id = c.case_code_id
LEFT JOIN case_types kt ON kt.id = k.case_type_id
LEFT JOIN risk_levels r ON r.id = c.risk_level_id
LEFT JOIN shifts sh ON sh.id = c.shift_id
WHERE c.deleted_at IS NULL
  AND (CAST(@status AS TEXT) = '' OR c.status = @status)
  AND (CAST(@officer_id AS INTEGER) = 0 OR c.officer_user_id = @officer_id)
  AND (CAST(@date_from AS TEXT) = '' OR c.called_at >= @date_from)
  AND (CAST(@date_to AS TEXT) = '' OR c.called_at < @date_to)
  AND (CAST(@q AS TEXT) = ''
       OR CAST(c.id AS TEXT) = @q
       OR c.caller_code LIKE '%' || @q || '%'
       OR c.case_code LIKE '%' || @q || '%'
       OR k.description LIKE '%' || @q || '%'
       OR c.call_log LIKE '%' || @q || '%'
       OR c.notes LIKE '%' || @q || '%'
       OR c.malik_ref = @q
       OR EXISTS (SELECT 1 FROM call_parties p WHERE p.call_id = c.id AND p.contact_code LIKE '%' || @q || '%'))
ORDER BY c.called_at DESC, c.id DESC
LIMIT @lim;

-- name: CountCallsByStatus :many
SELECT status, count(*) AS n FROM calls WHERE deleted_at IS NULL GROUP BY status;

-- name: ListNetworkEvents :many
SELECT c.id, c.called_at, c.caller_code, CAST(COALESCE(cc.name, '') AS TEXT) AS caller_name,
       CAST(COALESCE(cd.name, '') AS TEXT) AS caller_dept, c.case_code
FROM calls c
LEFT JOIN contacts cc ON cc.id = c.caller_contact_id
LEFT JOIN departments cd ON cd.id = cc.department_id
WHERE c.deleted_at IS NULL AND c.case_code IN (@code_in, @code_out) AND c.called_at >= @since
ORDER BY c.called_at DESC, c.id DESC;

-- name: DeleteCallParties :exec
DELETE FROM call_parties WHERE call_id = ?;

-- name: AddCallParty :exec
INSERT INTO call_parties (call_id, pos, contact_id, contact_code) VALUES (?, ?, ?, ?);

-- name: ListPartiesForCalls :many
SELECT p.call_id, p.pos, p.contact_code, CAST(COALESCE(ct.name, '') AS TEXT) AS contact_name,
       CAST(COALESCE(d.name, '') AS TEXT) AS department
FROM call_parties p
LEFT JOIN contacts ct ON ct.id = p.contact_id
LEFT JOIN departments d ON d.id = ct.department_id
WHERE p.call_id IN (sqlc.slice('ids'))
ORDER BY p.call_id, p.pos;

-- name: DeleteCallStations :exec
DELETE FROM call_stations WHERE call_id = ?;

-- name: AddCallStation :exec
INSERT INTO call_stations (call_id, station_id, pos, source, prepared_at, arrived_at) VALUES (?, ?, ?, ?, ?, ?);

-- name: ListCallStations :many
SELECT s.station_id, st.name_ar AS station, s.pos, s.source, s.prepared_at, s.arrived_at
FROM call_stations s JOIN stations st ON st.id = s.station_id
WHERE s.call_id = ?
ORDER BY s.pos;

-- name: InsertAudit :exec
INSERT INTO audit_log (at, user_id, call_id, action, detail) VALUES (?, ?, ?, ?, ?);

-- name: ListAudit :many
SELECT a.id, a.at, a.user_id, u.display_name AS user_name, a.call_id, a.action, a.detail
FROM audit_log a JOIN users u ON u.id = a.user_id
ORDER BY a.at DESC, a.id DESC LIMIT ?;

-- name: ListCallAudit :many
SELECT a.id, a.at, a.user_id, u.display_name AS user_name, a.call_id, a.action, a.detail
FROM audit_log a JOIN users u ON u.id = a.user_id
WHERE a.call_id = ?
ORDER BY a.at, a.id;
