-- departments
-- name: UpsertDepartment :one
INSERT INTO departments (name) VALUES (?)
ON CONFLICT (name) DO UPDATE SET name = excluded.name
RETURNING id;

-- contacts
-- name: CountContacts :one
SELECT count(*) FROM contacts;

-- name: ListContacts :many
SELECT c.id, c.code, c.name, c.department_id, CAST(COALESCE(d.name, '') AS TEXT) AS department,
       c.station_id, CAST(COALESCE(st.name_ar, '') AS TEXT) AS station, c.org_type, c.organization,
       c.phone, c.phone_issue, c.is_active, c.sort
FROM contacts c
LEFT JOIN departments d ON d.id = c.department_id
LEFT JOIN stations st ON st.id = c.station_id
ORDER BY c.sort, c.code;

-- name: CreateContact :one
INSERT INTO contacts (code, name, department_id, station_id, org_type, organization, phone, phone_issue, is_active, sort, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id;

-- name: UpdateContact :exec
UPDATE contacts
SET code = ?, name = ?, department_id = ?, station_id = ?, org_type = ?, organization = ?, phone = ?, phone_issue = ?, is_active = ?, updated_at = ?
WHERE id = ?;

-- name: DeleteContact :exec
DELETE FROM contacts WHERE id = ?;

-- name: DeactivateContact :exec
UPDATE contacts SET is_active = 0, updated_at = ? WHERE id = ?;

-- locations / stations
-- name: CountLocations :one
SELECT count(*) FROM locations;

-- name: CreateLocation :exec
INSERT INTO locations (code, name_ar, sort) VALUES (?, ?, ?)
ON CONFLICT (code) DO NOTHING;

-- name: ListLocations :many
SELECT * FROM locations ORDER BY sort;

-- name: UpsertStation :one
INSERT INTO stations (name_ar) VALUES (?)
ON CONFLICT (name_ar) DO UPDATE SET name_ar = excluded.name_ar
RETURNING id;

-- name: ListStations :many
SELECT * FROM stations ORDER BY sort, name_ar;

-- channels / shifts
-- name: CountChannels :one
SELECT count(*) FROM channels;

-- name: ListChannels :many
SELECT * FROM channels ORDER BY sort, id;

-- name: CreateChannel :one
INSERT INTO channels (name, sort) VALUES (?, ?) RETURNING id;

-- name: SetChannelActive :exec
UPDATE channels SET is_active = ? WHERE id = ?;

-- name: CountShifts :one
SELECT count(*) FROM shifts;

-- name: ListShifts :many
SELECT * FROM shifts ORDER BY start_minute;

-- name: CreateShift :exec
INSERT INTO shifts (name_ar, start_minute) VALUES (?, ?);

-- name: UpdateShift :exec
UPDATE shifts SET name_ar = ?, start_minute = ? WHERE id = ?;

-- call types / categories / risk levels / codes
-- name: CountCallTypes :one
SELECT count(*) FROM call_types;

-- name: CreateCallType :exec
INSERT INTO call_types (code, name_ar, default_status, sort) VALUES (?, ?, ?, ?);

-- name: ListCallTypes :many
SELECT * FROM call_types ORDER BY sort;

-- name: UpsertCategory :one
INSERT INTO code_categories (call_type_id, name_ar, sort) VALUES (?, ?, ?)
ON CONFLICT (call_type_id, name_ar) DO UPDATE SET name_ar = excluded.name_ar
RETURNING id;

-- name: ListCategories :many
SELECT * FROM code_categories ORDER BY call_type_id, sort, id;

-- name: UpsertRiskLevel :one
INSERT INTO risk_levels (label_ar, severity, sort) VALUES (?, ?, ?)
ON CONFLICT (label_ar) DO UPDATE SET label_ar = excluded.label_ar
RETURNING id;

-- name: ListRiskLevels :many
SELECT * FROM risk_levels ORDER BY sort, id;

-- name: CountCodes :one
SELECT count(*) FROM codes;

-- name: ListCodes :many
SELECT k.id, k.call_type_id, t.code AS call_type, k.category_id, CAST(COALESCE(c.name_ar, '') AS TEXT) AS category,
       k.code, k.key, k.description, k.default_text, k.is_active, k.sort
FROM codes k
JOIN call_types t ON t.id = k.call_type_id
LEFT JOIN code_categories c ON c.id = k.category_id
ORDER BY t.sort, k.sort, k.id;

-- name: CreateCode :one
INSERT INTO codes (call_type_id, category_id, code, key, description, default_text, is_active, sort)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id;

-- name: UpdateCode :exec
UPDATE codes SET call_type_id = ?, category_id = ?, code = ?, key = ?, description = ?, default_text = ?, is_active = ? WHERE id = ?;

-- name: DeleteCode :exec
DELETE FROM codes WHERE id = ?;

-- name: DeactivateCode :exec
UPDATE codes SET is_active = 0 WHERE id = ?;

-- name: DeleteCodeRiskLevels :exec
DELETE FROM code_risk_levels WHERE code_id = ?;

-- name: AddCodeRiskLevel :exec
INSERT INTO code_risk_levels (code_id, risk_level_id, sort) VALUES (?, ?, ?);

-- name: ListAllCodeRiskLevels :many
SELECT l.code_id, r.id AS risk_level_id, r.label_ar, r.severity
FROM code_risk_levels l JOIN risk_levels r ON r.id = l.risk_level_id
ORDER BY l.code_id, l.sort;

-- name: DeleteCodeStations :exec
DELETE FROM code_stations WHERE code_id = ?;

-- name: AddCodeStation :exec
INSERT INTO code_stations (code_id, location_id, station_id, sort) VALUES (?, ?, ?, ?);

-- name: ListAllCodeStations :many
SELECT s.code_id, s.location_id, st.name_ar AS station
FROM code_stations s JOIN stations st ON st.id = s.station_id
ORDER BY s.code_id, s.location_id, s.sort;
