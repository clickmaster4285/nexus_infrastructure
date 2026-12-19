-- name: OpenAlert :one
INSERT INTO alerts (
    rule_id, resource_id, status, severity, metric_name, threshold, value, opened_at, updated_at
) VALUES (
    $1, $2, 'firing', $3, $4, $5, $6, now(), now()
)
RETURNING *;

-- name: ResolveAlert :one
UPDATE alerts SET
    status = 'resolved',
    value = $2,
    resolved_at = now(),
    resolved_by = COALESCE(sqlc.narg('resolved_by'), resolved_by),
    silenced_until = NULL,
    updated_at = now()
WHERE id = $1 AND status IN ('firing', 'acknowledged', 'silenced')
RETURNING *;

-- name: ListAlertsWithNames :many
SELECT a.id, a.rule_id, a.resource_id, a.status, a.severity, a.metric_name,
       a.threshold, a.value, a.opened_at, a.resolved_at, a.updated_at,
       a.acknowledged_at, a.acknowledged_by, a.assignee, a.silenced_until, a.resolved_by,
       r.name AS rule_name,
       res.name AS host_name
FROM alerts a
JOIN alert_rules r ON r.id = a.rule_id
JOIN resources res ON res.id = a.resource_id
ORDER BY a.opened_at DESC;

-- name: GetAlert :one
SELECT * FROM alerts
WHERE id = $1;

-- name: GetOpenAlertByRule :one
SELECT * FROM alerts
WHERE rule_id = $1 AND status IN ('firing', 'acknowledged', 'silenced');

-- name: TouchOpenAlert :one
UPDATE alerts SET
    value = $2,
    updated_at = now()
WHERE id = $1 AND status IN ('firing', 'acknowledged', 'silenced')
RETURNING *;

-- name: AcknowledgeAlert :one
UPDATE alerts SET
    status = 'acknowledged',
    acknowledged_at = now(),
    acknowledged_by = $2,
    updated_at = now()
WHERE id = $1 AND status = 'firing'
RETURNING *;

-- name: AssignAlert :one
UPDATE alerts SET
    assignee = $2,
    updated_at = now()
WHERE id = $1 AND status IN ('firing', 'acknowledged', 'silenced')
RETURNING *;

-- name: SilenceAlert :one
UPDATE alerts SET
    status = 'silenced',
    silenced_until = $2,
    updated_at = now()
WHERE id = $1 AND status IN ('firing', 'acknowledged', 'silenced')
RETURNING *;

-- name: UnsilenceToFiring :one
UPDATE alerts SET
    status = 'firing',
    silenced_until = NULL,
    value = $2,
    updated_at = now()
WHERE id = $1 AND status = 'silenced'
RETURNING *;


-- name: CountOpenTroubleAlerts :one
SELECT count(*)::bigint AS n
FROM alerts
WHERE resource_id = $1
  AND status IN ('firing', 'acknowledged');