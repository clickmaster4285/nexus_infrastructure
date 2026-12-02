-- name: CreateEnrollmentToken :one
-- INSERT … SELECT FROM sites: pgx.ErrNoRows when the site is missing or soft-deleted,
-- or when resource_id is set but is not a live server at that site.
INSERT INTO enrollment_tokens (site_id, label, token_hash, resource_id, expires_at, created_by)
SELECT s.id,
       sqlc.arg('label')::text,
       sqlc.arg('token_hash')::text,
       sqlc.narg('resource_id')::uuid,
       sqlc.arg('expires_at')::timestamptz,
       sqlc.narg('created_by')::uuid
FROM sites s
WHERE s.id = sqlc.arg('site_id') AND s.deleted_at IS NULL
  AND (sqlc.narg('resource_id')::uuid IS NULL OR EXISTS (
        SELECT 1 FROM resources r
        WHERE r.id = sqlc.narg('resource_id')::uuid AND r.site_id = s.id
          AND r.kind = 'server' AND r.deleted_at IS NULL))
RETURNING *;

-- name: ListEnrollmentTokensForSite :many
SELECT * FROM enrollment_tokens
WHERE site_id = $1
ORDER BY created_at DESC;

-- name: GetEnrollmentTokenByHash :one
SELECT * FROM enrollment_tokens
WHERE token_hash = $1;

-- name: RevokeEnrollmentToken :execrows
UPDATE enrollment_tokens SET revoked_at = now()
WHERE id = $1 AND revoked_at IS NULL;

-- name: SpendEnrollmentToken :execrows
-- One statement decides validity, so attach tokens (resource_id set) are single-use.
UPDATE enrollment_tokens SET uses = uses + 1
WHERE id = $1
  AND revoked_at IS NULL
  AND expires_at > now()
  AND (resource_id IS NULL OR uses = 0);
