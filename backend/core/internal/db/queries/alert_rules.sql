-- name: ListAlertRules :many
SELECT * FROM alert_rules
WHERE deleted_at IS NULL
ORDER BY created_at DESC;

-- name: ListEnabledAlertRules :many
SELECT * FROM alert_rules
WHERE deleted_at IS NULL AND enabled = TRUE
ORDER BY created_at;

-- name: GetAlertRule :one
SELECT * FROM alert_rules
WHERE id = $1 AND deleted_at IS NULL;

-- name: CreateAlertRule :one
INSERT INTO alert_rules (
    name, description, resource_id, metric_name, operator,
    threshold, duration_seconds, severity, enabled
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9
)
RETURNING *;

-- name: UpdateAlertRule :one
-- NULL / invalid narg → keep current (PATCH).
UPDATE alert_rules SET
    name             = COALESCE(sqlc.narg('name'), name),
    description      = COALESCE(sqlc.narg('description'), description),
    resource_id      = COALESCE(sqlc.narg('resource_id'), resource_id),
    metric_name      = COALESCE(sqlc.narg('metric_name'), metric_name),
    operator         = COALESCE(sqlc.narg('operator'), operator),
    threshold        = COALESCE(sqlc.narg('threshold'), threshold),
    duration_seconds = COALESCE(sqlc.narg('duration_seconds'), duration_seconds),
    severity         = COALESCE(sqlc.narg('severity'), severity),
    enabled          = COALESCE(sqlc.narg('enabled'), enabled),
    updated_at       = now()
WHERE id = sqlc.arg('id') AND deleted_at IS NULL
RETURNING *;

-- name: SoftDeleteAlertRule :execrows
UPDATE alert_rules
SET deleted_at = now(), updated_at = now()
WHERE id = $1 AND deleted_at IS NULL;