-- name: GetLiveResourceByExternalID :one
SELECT * FROM resources
WHERE external_id = $1 AND deleted_at IS NULL;

-- name: CreateAgentResource :one
-- A server discovered by an agent; waits for approval (status pending).
-- No row (pgx.ErrNoRows) when the site is missing or soft-deleted.
INSERT INTO resources (site_id, kind, name, hostname, ip, status, source, external_id, attributes)
SELECT s.id,
       'server',
       CASE WHEN sqlc.arg('hostname')::text = '' THEN 'unknown-host' ELSE sqlc.arg('hostname')::text END,
       sqlc.arg('hostname')::text,
       sqlc.narg('ip')::inet,
       'pending',
       'agent',
       sqlc.arg('external_id')::text,
       sqlc.arg('attrs')::jsonb
FROM sites s
WHERE s.id = sqlc.arg('site_id') AND s.deleted_at IS NULL
RETURNING *;

-- name: ClaimResourceForAgent :one
UPDATE resources SET
    external_id  = sqlc.arg('external_id')::text,
    source       = 'agent',
    hostname     = sqlc.arg('hostname')::text,
    ip           = sqlc.narg('ip')::inet,
    attributes   = attributes || sqlc.arg('attrs')::jsonb,
    last_seen_at = now(),
    status       = CASE WHEN sqlc.arg('reset_pending')::bool THEN 'pending' ELSE status END,
    updated_at   = now()
WHERE id = sqlc.arg('id') AND deleted_at IS NULL
  AND site_id = sqlc.arg('site_id')::uuid
RETURNING *;

-- name: UpdateResourceInventory :exec
UPDATE resources SET
    hostname   = sqlc.arg('hostname')::text,
    ip         = sqlc.narg('ip')::inet,
    attributes = attributes || sqlc.arg('attrs')::jsonb,
    updated_at = now()
WHERE id = sqlc.arg('id') AND deleted_at IS NULL;

-- name: RevokeLiveAgentsForResource :exec
UPDATE agents SET revoked_at = now()
WHERE resource_id = $1 AND revoked_at IS NULL;

-- name: CreateAgent :one
INSERT INTO agents (resource_id, key_hash, machine_id, version, enrolled_via)
VALUES (
    sqlc.arg('resource_id')::uuid,
    sqlc.arg('key_hash')::text,
    sqlc.arg('machine_id')::text,
    sqlc.arg('version')::text,
    sqlc.narg('enrolled_via')::uuid
)
RETURNING *;

-- name: GetLiveAgentByKeyHash :one
SELECT a.id AS agent_id, a.resource_id AS resource_id, r.site_id AS site_id
FROM agents a
JOIN resources r ON r.id = a.resource_id AND r.deleted_at IS NULL
WHERE a.key_hash = $1 AND a.revoked_at IS NULL;

-- name: GetLiveAgentForResource :one
SELECT a.*
FROM agents a
JOIN resources r ON r.id = a.resource_id AND r.deleted_at IS NULL
WHERE a.resource_id = $1 AND a.revoked_at IS NULL;

-- name: TouchAgent :exec
WITH a AS (
    UPDATE agents SET last_seen_at = now() WHERE agents.id = sqlc.arg('agent_id')
)
UPDATE resources SET last_seen_at = now() WHERE resources.id = sqlc.arg('resource_id');

-- name: UpdateAgentVersion :exec
-- The version the agent reports in Hello (an in-place upgrade keeps the key,
-- so enroll never sees it). No write when it hasn't changed.
UPDATE agents SET version = sqlc.arg('version')::text
WHERE id = sqlc.arg('agent_id') AND version <> sqlc.arg('version')::text;
