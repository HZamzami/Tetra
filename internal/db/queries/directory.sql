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
       c.phone, c.phone_issue, c.is_active, c.sort
FROM contacts c LEFT JOIN departments d ON d.id = c.department_id
ORDER BY c.sort, c.code;

-- name: CreateContact :one
INSERT INTO contacts (code, name, department_id, phone, phone_issue, is_active, sort, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id;

-- name: UpdateContact :exec
UPDATE contacts
SET code = ?, name = ?, department_id = ?, phone = ?, phone_issue = ?, is_active = ?, updated_at = ?
WHERE id = ?;

-- name: DeleteContact :exec
DELETE FROM contacts WHERE id = ?;

-- name: DeactivateContact :exec
UPDATE contacts SET is_active = 0, updated_at = ? WHERE id = ?;

-- locations / stations
-- name: CountLocations :one
SELECT count(*) FROM locations;

-- name: CreateLocation :exec
INSERT INTO locations (code, name_ar, sort) VALUES (?, ?, ?);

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

-- case types / risk levels / case codes
-- name: UpsertCaseType :one
INSERT INTO case_types (name_ar, sort) VALUES (?, ?)
ON CONFLICT (name_ar) DO UPDATE SET name_ar = excluded.name_ar
RETURNING id;

-- name: UpsertRiskLevel :one
INSERT INTO risk_levels (label_ar, severity, sort) VALUES (?, ?, ?)
ON CONFLICT (label_ar) DO UPDATE SET label_ar = excluded.label_ar
RETURNING id;

-- name: ListRiskLevels :many
SELECT * FROM risk_levels ORDER BY sort, id;

-- name: CountCaseCodes :one
SELECT count(*) FROM case_codes;

-- name: ListCaseCodes :many
SELECT k.id, k.code, k.description, k.case_type_id, CAST(COALESCE(t.name_ar, '') AS TEXT) AS case_type,
       k.default_log, k.is_active, k.sort
FROM case_codes k LEFT JOIN case_types t ON t.id = k.case_type_id
ORDER BY k.sort, k.id;

-- name: CreateCaseCode :one
INSERT INTO case_codes (code, description, case_type_id, default_log, is_active, sort)
VALUES (?, ?, ?, ?, ?, ?)
RETURNING id;

-- name: UpdateCaseCode :exec
UPDATE case_codes SET code = ?, description = ?, case_type_id = ?, default_log = ?, is_active = ? WHERE id = ?;

-- name: DeleteCaseCode :exec
DELETE FROM case_codes WHERE id = ?;

-- name: DeactivateCaseCode :exec
UPDATE case_codes SET is_active = 0 WHERE id = ?;

-- name: DeleteCaseCodeRiskLevels :exec
DELETE FROM case_code_risk_levels WHERE case_code_id = ?;

-- name: AddCaseCodeRiskLevel :exec
INSERT INTO case_code_risk_levels (case_code_id, risk_level_id, sort) VALUES (?, ?, ?);

-- name: ListAllCaseCodeRiskLevels :many
SELECT l.case_code_id, r.id AS risk_level_id, r.label_ar, r.severity
FROM case_code_risk_levels l JOIN risk_levels r ON r.id = l.risk_level_id
ORDER BY l.case_code_id, l.sort;

-- name: DeleteCaseCodeStations :exec
DELETE FROM case_code_stations WHERE case_code_id = ?;

-- name: AddCaseCodeStation :exec
INSERT INTO case_code_stations (case_code_id, location_id, station_id, sort) VALUES (?, ?, ?, ?);

-- name: ListAllCaseCodeStations :many
SELECT s.case_code_id, s.location_id, st.name_ar AS station
FROM case_code_stations s JOIN stations st ON st.id = s.station_id
ORDER BY s.case_code_id, s.location_id, s.sort;
