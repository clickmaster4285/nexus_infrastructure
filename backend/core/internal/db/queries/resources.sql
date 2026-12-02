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

-- name: UpdateResource :one
-- Partial update (PATCH). NULL param = keep the current value.
-- ip / public_ip / external_id are nullable columns, so they use an explicit
-- set_* flag: set_ip=true with ip=NULL clears it; set_ip=false keeps it.
-- A new site_id must be a live site, otherwise no row is updated (ErrNoRows).
UPDATE resources r SET
    site_id     = COALESCE(sqlc.narg('site_id')::uuid, r.site_id),
    kind        = COALESCE(sqlc.narg('kind')::text, r.kind),
    name        = COALESCE(sqlc.narg('name')::text, r.name),
    hostname    = COALESCE(sqlc.narg('hostname')::text, r.hostname),
    ip          = CASE WHEN sqlc.arg('set_ip')::bool THEN sqlc.narg('ip')::inet ELSE r.ip END,
    public_ip   = CASE WHEN sqlc.arg('set_public_ip')::bool THEN sqlc.narg('public_ip')::inet ELSE r.public_ip END,
    vendor      = COALESCE(sqlc.narg('vendor')::text, r.vendor),
    model       = COALESCE(sqlc.narg('model')::text, r.model),
    environment = COALESCE(sqlc.narg('environment')::text, r.environment),
    tags        = COALESCE(sqlc.narg('tags')::text[], r.tags),
    status      = COALESCE(sqlc.narg('status')::text, r.status),
    external_id = CASE WHEN sqlc.arg('set_external_id')::bool THEN sqlc.narg('external_id')::text ELSE r.external_id END,
    attributes  = COALESCE(sqlc.narg('attributes')::jsonb, r.attributes),
    updated_at  = now()
WHERE r.id = sqlc.arg('id') AND r.deleted_at IS NULL
  AND (sqlc.narg('site_id')::uuid IS NULL
       OR EXISTS (SELECT 1 FROM sites s WHERE s.id = sqlc.narg('site_id')::uuid AND s.deleted_at IS NULL))
RETURNING *;

-- name: SoftDeleteResource :execrows
-- 0 rows affected → not found or already deleted (handler returns 404).
UPDATE resources SET deleted_at = now(), updated_at = now()
WHERE id = $1 AND deleted_at IS NULL;
