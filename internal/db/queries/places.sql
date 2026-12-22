-- name: DeactivatePlaces :exec
UPDATE places SET is_active = 0;

-- name: UpsertPlace :exec
INSERT INTO places (location_id, code, kind, label, description, zone_ar, block_ar, is_developed, parent_code,
                    latitude, longitude, coord_quality, search_key, is_active)
VALUES (@location_id, @code, @kind, @label, @description, @zone_ar, @block_ar, @is_developed, @parent_code,
        @latitude, @longitude, @coord_quality, @search_key, 1)
ON CONFLICT (location_id, code) DO UPDATE SET
  kind = excluded.kind, label = excluded.label, description = excluded.description, zone_ar = excluded.zone_ar,
  block_ar = excluded.block_ar, is_developed = excluded.is_developed, parent_code = excluded.parent_code,
  latitude = excluded.latitude, longitude = excluded.longitude, coord_quality = excluded.coord_quality,
  search_key = excluded.search_key, is_active = 1;

-- name: ListPlaces :many
SELECT p.*, l.name_ar AS location FROM places p JOIN locations l ON l.id = p.location_id
WHERE p.is_active = 1
ORDER BY l.sort, p.code;

-- name: GetPlaceByCode :one
SELECT p.*, l.name_ar AS location FROM places p JOIN locations l ON l.id = p.location_id
WHERE p.location_id = ? AND p.code = ?;
