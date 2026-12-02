-- name: ListSites :many
SELECT * FROM sites
WHERE deleted_at IS NULL
ORDER BY code;

-- name: GetSite :one
SELECT * FROM sites
WHERE id = $1 AND deleted_at IS NULL;

-- name: CreateSite :one
INSERT INTO sites (name, code, city, country, country_code, lat, lng, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: UpdateSite :one
-- Partial update: a NULL param means "keep the current value" (PATCH semantics).
UPDATE sites SET
    name         = COALESCE(sqlc.narg('name'), name),
    code         = COALESCE(sqlc.narg('code'), code),
    city         = COALESCE(sqlc.narg('city'), city),
    country      = COALESCE(sqlc.narg('country'), country),
    country_code = COALESCE(sqlc.narg('country_code'), country_code),
    lat          = COALESCE(sqlc.narg('lat'), lat),
    lng          = COALESCE(sqlc.narg('lng'), lng),
    status       = COALESCE(sqlc.narg('status'), status),
    updated_at   = now()
WHERE id = sqlc.arg('id') AND deleted_at IS NULL
RETURNING *;

-- name: SoftDeleteSite :execrows
-- 0 rows affected → not found or already deleted (handler returns 404).
UPDATE sites SET deleted_at = now(), updated_at = now()
WHERE id = $1 AND deleted_at IS NULL;
