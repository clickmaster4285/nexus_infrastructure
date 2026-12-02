-- name: ListResources :many
-- Optional filters: a NULL param means "don't filter on this".
SELECT * FROM resources
WHERE deleted_at IS NULL
  AND (sqlc.narg('site_id')::uuid IS NULL OR site_id = sqlc.narg('site_id'))
  AND (sqlc.narg('kind')::text IS NULL OR kind = sqlc.narg('kind'))
ORDER BY kind, name;

-- name: GetResource :one
SELECT * FROM resources
WHERE id = $1 AND deleted_at IS NULL;

-- name: CountLiveResourcesForSite :one
-- Used to block deleting a site that still has resources.
SELECT count(*) FROM resources
WHERE site_id = $1 AND deleted_at IS NULL;

-- name: CreateResource :one
-- INSERT … SELECT FROM sites: no row is inserted (pgx.ErrNoRows) when the site
-- is missing or soft-deleted, so the check and the insert can't race.
INSERT INTO resources (site_id, kind, name, hostname, ip, public_ip, vendor, model,
                       environment, tags, status, source, external_id, attributes)
SELECT s.id,
       sqlc.arg('kind')::text,
       sqlc.arg('name')::text,
       sqlc.arg('hostname')::text,
       sqlc.narg('ip')::inet,
       sqlc.narg('public_ip')::inet,
       sqlc.arg('vendor')::text,
       sqlc.arg('model')::text,
       sqlc.arg('environment')::text,
       sqlc.arg('tags')::text[],
       sqlc.arg('status')::text,
       'manual',
       sqlc.narg('external_id')::text,
       sqlc.arg('attributes')::jsonb
FROM sites s
WHERE s.id = sqlc.arg('site_id') AND s.deleted_at IS NULL
RETURNING *;
