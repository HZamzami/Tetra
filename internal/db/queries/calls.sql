-- name: CreateCall :one
INSERT INTO calls (
  called_at, call_type_id, officer_user_id, writer_user_id, channel_id, caller_contact_id, caller_code,
  code_id, code, initial_code_id, risk_level_id, location_id, site, latitude, longitude, shift_id,
  status, malik_ref, notes, started_at, acknowledged_at, in_progress_at, closed_at, duration_sec,
  source, legacy_id, created_at, updated_at, place_id, place_code, outcome, duplicate_of_call_id
) VALUES (
  @called_at, @call_type_id, @officer_user_id, @writer_user_id, @channel_id, @caller_contact_id, @caller_code,
  @code_id, @code, @initial_code_id, @risk_level_id, @location_id, @site, @latitude, @longitude, @shift_id,
  @status, @malik_ref, @notes, @started_at, @acknowledged_at, @in_progress_at, @closed_at, @duration_sec,
  @source, @legacy_id, @created_at, @updated_at, @place_id, @place_code, @outcome, @duplicate_of_call_id
)
RETURNING id;

-- name: UpdateCall :exec
UPDATE calls SET
  called_at = @called_at, call_type_id = @call_type_id, officer_user_id = @officer_user_id, channel_id = @channel_id,
  caller_contact_id = @caller_contact_id, caller_code = @caller_code, code_id = @code_id, code = @code,
  risk_level_id = @risk_level_id, location_id = @location_id, site = @site, latitude = @latitude, longitude = @longitude,
  shift_id = @shift_id, status = @status, malik_ref = @malik_ref, notes = @notes,
  acknowledged_at = @acknowledged_at, in_progress_at = @in_progress_at, closed_at = @closed_at, updated_at = @updated_at,
  place_id = @place_id, place_code = @place_code, outcome = @outcome, duplicate_of_call_id = @duplicate_of_call_id
WHERE id = @id AND deleted_at IS NULL;

-- name: SetCallGeo :exec
UPDATE calls SET latitude = ?, longitude = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL;

-- name: SoftDeleteCall :exec
UPDATE calls SET deleted_at = ? WHERE id = ?;

-- name: GetCallView :one
SELECT c.id, c.called_at, c.call_type_id, t.code AS call_type_code, t.name_ar AS call_type,
       c.officer_user_id, ou.display_name AS officer_name, c.writer_user_id, wu.display_name AS writer_name,
       CAST(COALESCE(ch.name, '') AS TEXT) AS channel,
       c.caller_code, CAST(COALESCE(cc.name, '') AS TEXT) AS caller_name, CAST(COALESCE(cd.name, '') AS TEXT) AS caller_dept,
       c.code, CAST(COALESCE(k.key, '') AS TEXT) AS code_key, CAST(COALESCE(k.description, '') AS TEXT) AS code_desc,
       CAST(COALESCE(kc.name_ar, '') AS TEXT) AS category, CAST(COALESCE(ik.code, '') AS TEXT) AS initial_code,
       CAST(COALESCE(r.label_ar, '') AS TEXT) AS risk_label, r.severity AS risk_severity,
       CAST(COALESCE(l.name_ar, '') AS TEXT) AS location, c.site, c.latitude, c.longitude,
       CAST(COALESCE(sh.name_ar, '') AS TEXT) AS shift,
       c.status, c.malik_ref, c.notes, c.acknowledged_at, c.in_progress_at, c.closed_at, c.duration_sec,
       c.created_at, c.updated_at,
       c.place_id, c.place_code, CAST(COALESCE(pl.label, '') AS TEXT) AS place_label,
       CAST(COALESCE(pl.zone_ar, '') AS TEXT) AS place_zone, CAST(COALESCE(pl.block_ar, '') AS TEXT) AS place_block,
       CAST(COALESCE(c.outcome, '') AS TEXT) AS outcome, c.duplicate_of_call_id
FROM calls c
JOIN call_types t ON t.id = c.call_type_id
JOIN users ou ON ou.id = c.officer_user_id
JOIN users wu ON wu.id = c.writer_user_id
LEFT JOIN locations l ON l.id = c.location_id
LEFT JOIN channels ch ON ch.id = c.channel_id
LEFT JOIN contacts cc ON cc.id = c.caller_contact_id
LEFT JOIN departments cd ON cd.id = cc.department_id
LEFT JOIN codes k ON k.id = c.code_id
LEFT JOIN code_categories kc ON kc.id = k.category_id
LEFT JOIN codes ik ON ik.id = c.initial_code_id
LEFT JOIN risk_levels r ON r.id = c.risk_level_id
LEFT JOIN shifts sh ON sh.id = c.shift_id
LEFT JOIN places pl ON pl.id = c.place_id
WHERE c.id = ? AND c.deleted_at IS NULL;

-- name: ListCallViews :many
SELECT c.id, c.called_at, c.call_type_id, t.code AS call_type_code, t.name_ar AS call_type,
       c.officer_user_id, ou.display_name AS officer_name, c.writer_user_id, wu.display_name AS writer_name,
       CAST(COALESCE(ch.name, '') AS TEXT) AS channel,
       c.caller_code, CAST(COALESCE(cc.name, '') AS TEXT) AS caller_name, CAST(COALESCE(cd.name, '') AS TEXT) AS caller_dept,
       c.code, CAST(COALESCE(k.key, '') AS TEXT) AS code_key, CAST(COALESCE(k.description, '') AS TEXT) AS code_desc,
       CAST(COALESCE(kc.name_ar, '') AS TEXT) AS category, CAST(COALESCE(ik.code, '') AS TEXT) AS initial_code,
       CAST(COALESCE(r.label_ar, '') AS TEXT) AS risk_label, r.severity AS risk_severity,
       CAST(COALESCE(l.name_ar, '') AS TEXT) AS location, c.site, c.latitude, c.longitude,
       CAST(COALESCE(sh.name_ar, '') AS TEXT) AS shift,
       c.status, c.malik_ref, c.notes, c.acknowledged_at, c.in_progress_at, c.closed_at, c.duration_sec,
       c.created_at, c.updated_at,
       c.place_id, c.place_code, CAST(COALESCE(pl.label, '') AS TEXT) AS place_label,
       CAST(COALESCE(pl.zone_ar, '') AS TEXT) AS place_zone, CAST(COALESCE(pl.block_ar, '') AS TEXT) AS place_block,
       CAST(COALESCE(c.outcome, '') AS TEXT) AS outcome, c.duplicate_of_call_id
FROM calls c
JOIN call_types t ON t.id = c.call_type_id
JOIN users ou ON ou.id = c.officer_user_id
JOIN users wu ON wu.id = c.writer_user_id
LEFT JOIN locations l ON l.id = c.location_id
LEFT JOIN channels ch ON ch.id = c.channel_id
LEFT JOIN contacts cc ON cc.id = c.caller_contact_id
LEFT JOIN departments cd ON cd.id = cc.department_id
LEFT JOIN codes k ON k.id = c.code_id
LEFT JOIN code_categories kc ON kc.id = k.category_id
LEFT JOIN codes ik ON ik.id = c.initial_code_id
LEFT JOIN risk_levels r ON r.id = c.risk_level_id
LEFT JOIN shifts sh ON sh.id = c.shift_id
LEFT JOIN places pl ON pl.id = c.place_id
WHERE c.deleted_at IS NULL
  AND (CAST(@status AS TEXT) = '' OR c.status = @status OR (@status = 'active' AND c.status <> 'closed'))
  AND (CAST(@call_type AS TEXT) = '' OR t.code = @call_type)
  AND (CAST(@officer_id AS INTEGER) = 0 OR c.officer_user_id = @officer_id)
  AND (CAST(@date_from AS TEXT) = '' OR c.called_at >= @date_from)
  AND (CAST(@date_to AS TEXT) = '' OR c.called_at < @date_to)
  AND (CAST(@q AS TEXT) = ''
       OR CAST(c.id AS TEXT) = @q
       OR c.caller_code LIKE '%' || @q || '%'
       OR c.code LIKE '%' || @q || '%'
       OR (c.code LIKE '%.%' AND replace(c.code, '.', '') = @q)
       OR k.description LIKE '%' || @q || '%'
       OR c.site LIKE '%' || @q || '%'
       OR c.place_code LIKE '%' || @q || '%'
       OR (c.place_code LIKE '%/%' AND (replace(c.place_code, '/', '') = @q OR (length(@q) >= 4 AND replace(c.place_code, '/', '') LIKE @q || '%')))
       OR c.notes LIKE '%' || @q || '%'
       OR c.malik_ref = @q
       OR c.id IN (SELECT p.call_id FROM call_parties p WHERE p.contact_code LIKE '%' || @q || '%')
       OR c.id IN (SELECT e.call_id FROM call_events e WHERE e.kind = 'note' AND e.detail LIKE '%' || @q || '%'))
ORDER BY c.called_at DESC, c.id DESC
LIMIT @lim;

-- name: CountCallsByStatus :many
SELECT status, count(*) AS n FROM calls WHERE deleted_at IS NULL GROUP BY status;

-- name: ListUnitStatusCalls :many
SELECT c.id, c.called_at, c.caller_code, CAST(COALESCE(cc.name, '') AS TEXT) AS caller_name,
       CAST(COALESCE(cd.name, '') AS TEXT) AS caller_dept, k.key AS status_key, k.description AS status_desc
FROM calls c
JOIN call_types t ON t.id = c.call_type_id
JOIN codes k ON k.id = c.code_id
LEFT JOIN contacts cc ON cc.id = c.caller_contact_id
LEFT JOIN departments cd ON cd.id = cc.department_id
WHERE c.deleted_at IS NULL AND t.code = @type_code AND c.caller_code <> '' AND c.called_at >= @since
ORDER BY c.called_at DESC, c.id DESC;

-- name: DeleteCallParties :exec
DELETE FROM call_parties WHERE call_id = ?;

-- name: AddCallParty :exec
INSERT INTO call_parties (call_id, pos, contact_id, contact_code, response, responded_at) VALUES (?, ?, ?, ?, ?, ?);

-- name: ListPartiesForCalls :many
SELECT p.call_id, p.pos, p.contact_code, p.response, p.responded_at,
       CAST(COALESCE(ct.name, '') AS TEXT) AS contact_name, CAST(COALESCE(d.name, '') AS TEXT) AS department
FROM call_parties p
LEFT JOIN contacts ct ON ct.id = p.contact_id
LEFT JOIN departments d ON d.id = ct.department_id
WHERE p.call_id IN (sqlc.slice('ids'))
ORDER BY p.call_id, p.pos;

-- name: DeleteCallStations :exec
DELETE FROM call_stations WHERE call_id = ?;

-- name: AddCallStation :exec
INSERT INTO call_stations (call_id, station_id, pos, source, is_prepared, prepared_at, is_arrived, arrived_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListCallStations :many
SELECT s.station_id, st.name_ar AS station, s.pos, s.source, s.is_prepared, s.prepared_at, s.is_arrived, s.arrived_at
FROM call_stations s JOIN stations st ON st.id = s.station_id
WHERE s.call_id = ?
ORDER BY s.pos;

-- name: InsertEvent :exec
INSERT INTO call_events (call_id, at, is_time_known, kind, user_id, contact_code, station_id, detail) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListEventsForCalls :many
SELECT e.id, e.call_id, e.at, e.is_time_known, e.kind, e.user_id, u.display_name AS user_name, e.contact_code,
       CAST(COALESCE(st.name_ar, '') AS TEXT) AS station, e.detail
FROM call_events e
JOIN users u ON u.id = e.user_id
LEFT JOIN stations st ON st.id = e.station_id
WHERE e.call_id IN (sqlc.slice('ids'))
ORDER BY e.call_id, e.at, e.id;

-- name: SetEventTime :exec
UPDATE call_events SET at = ?, is_time_known = ? WHERE id = ? AND call_id = ?;

-- name: MoveReceivedEvent :exec
-- The call time was corrected: the first line follows it, and no line whose
-- time is unknown may sort before it.
UPDATE call_events SET at = @called_at
WHERE call_id = @call_id AND (kind = 'received' OR (is_time_known = 0 AND at < @called_at));

-- name: UpdateNote :execrows
UPDATE call_events SET detail = ? WHERE id = ? AND call_id = ? AND user_id = ? AND kind = 'note';

-- name: DeleteNote :execrows
DELETE FROM call_events WHERE id = ? AND call_id = ? AND user_id = ? AND kind = 'note';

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

-- name: DeleteCallStationUnits :exec
DELETE FROM call_station_units WHERE call_id = ?;

-- name: AddCallStationUnit :exec
INSERT INTO call_station_units (call_id, station_id, contact_id, contact_code, pos, is_prepared, prepared_at, is_arrived, arrived_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListCallStationUnits :many
SELECT u.station_id, st.name_ar AS station, u.contact_code, u.pos, u.is_prepared, u.prepared_at, u.is_arrived, u.arrived_at
FROM call_station_units u JOIN stations st ON st.id = u.station_id
WHERE u.call_id = ?
ORDER BY u.station_id, u.pos;

-- name: DeleteCallAgencies :exec
DELETE FROM call_agencies WHERE call_id = ?;

-- name: AddCallAgency :exec
INSERT OR IGNORE INTO call_agencies (call_id, contact_id, contact_code) VALUES (?, ?, ?);

-- name: ListCallAgencies :many
SELECT contact_code FROM call_agencies WHERE call_id = ? ORDER BY contact_code;

-- name: ListImportedCalls :many
SELECT c.id, c.called_at, t.code AS call_type_code, CAST(COALESCE(l.name_ar, '') AS TEXT) AS location,
       c.code, c.risk_level_id, c.malik_ref, c.notes, c.place_id, c.latitude, c.status,
       CAST(COALESCE(c.outcome, '') AS TEXT) AS outcome, c.writer_user_id,
       (SELECT count(*) FROM call_stations s WHERE s.call_id = c.id) AS stations,
       (SELECT count(*) FROM call_agencies a WHERE a.call_id = c.id) AS agencies
FROM calls c
JOIN call_types t ON t.id = c.call_type_id
LEFT JOIN locations l ON l.id = c.location_id
WHERE c.source = 'import' AND c.deleted_at IS NULL
ORDER BY c.id;

-- name: FillCallFromLegacy :exec
UPDATE calls SET
  place_id      = coalesce(place_id, sqlc.narg('place_id')),
  place_code    = CASE WHEN place_code = '' THEN @place_code ELSE place_code END,
  latitude      = coalesce(latitude, sqlc.narg('lat')),
  longitude     = coalesce(longitude, sqlc.narg('lng')),
  malik_ref     = CASE WHEN malik_ref = '' THEN @malik_ref ELSE malik_ref END,
  risk_level_id = coalesce(risk_level_id, sqlc.narg('risk_level_id')),
  outcome       = coalesce(outcome, sqlc.narg('outcome')),
  updated_at    = @updated_at
WHERE id = @id;
