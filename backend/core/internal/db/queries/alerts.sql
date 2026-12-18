-- name: ListAlerts :many
SELECT * FROM alerts
ORDER BY opened_at DESC;

-- name: GetFiringAlertByRule :one
SELECT * FROM alerts
WHERE rule_id = $1 AND status = 'firing';

-- name: OpenAlert :one
INSERT INTO alerts (
    rule_id, resource_id, status, severity, metric_name, threshold, value, opened_at, updated_at
) VALUES (
    $1, $2, 'firing', $3, $4, $5, $6, now(), now()
)
RETURNING *;

-- name: TouchFiringAlert :one
UPDATE alerts SET
    value = $2,
    updated_at = now()
WHERE id = $1 AND status = 'firing'
RETURNING *;

-- name: ResolveAlert :one
UPDATE alerts SET
    status = 'resolved',
    value = $2,
    resolved_at = now(),
    updated_at = now()
WHERE id = $1 AND status = 'firing'
RETURNING *;