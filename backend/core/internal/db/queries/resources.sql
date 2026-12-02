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
