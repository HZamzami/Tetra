-- name: CountUsers :one
SELECT count(*) FROM users;

-- name: GetUser :one
SELECT * FROM users WHERE id = ?;

-- name: GetUserByUsername :one
SELECT * FROM users WHERE username = ?;

-- name: ListUsers :many
SELECT u.*, CAST(COALESCE(c.code, '') AS TEXT) AS contact_code
FROM users u LEFT JOIN contacts c ON c.id = u.contact_id
ORDER BY u.is_active DESC, u.display_name;

-- name: ListActiveUsers :many
SELECT * FROM users WHERE is_active = 1 ORDER BY display_name;

-- name: CreateUser :one
INSERT INTO users (username, display_name, password_hash, role, contact_id, must_change_password, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: UpdateUser :exec
UPDATE users SET display_name = ?, role = ?, contact_id = ?, is_active = ? WHERE id = ?;

-- name: SetUserPassword :exec
UPDATE users SET password_hash = ?, must_change_password = ? WHERE id = ?;
