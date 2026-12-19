-- name: CreateIncident :one
INSERT INTO incidents (
    title, severity, status, commander, assignee, team, impact, root_cause,
    affected_services, affected_hosts, tags, started_at, updated_at
) VALUES (
    $1, $2, COALESCE(sqlc.narg('status'), 'Investigating'),
    COALESCE(sqlc.narg('commander'), ''),
    sqlc.narg('assignee'),
    COALESCE(sqlc.narg('team'), ''),
    COALESCE(sqlc.narg('impact'), ''),
    COALESCE(sqlc.narg('root_cause'), ''),
    COALESCE(sqlc.narg('affected_services'), '{}'::text[]),
    COALESCE(sqlc.narg('affected_hosts'), '{}'::text[]),
    COALESCE(sqlc.narg('tags'), '{}'::text[]),
    now(), now()
)
RETURNING *;

-- name: GetIncident :one
SELECT * FROM incidents
WHERE id = $1;

-- name: ListIncidents :many
SELECT * FROM incidents
ORDER BY started_at DESC;

-- name: UpdateIncident :one
UPDATE incidents SET
    title            = COALESCE(sqlc.narg('title'), title),
    severity         = COALESCE(sqlc.narg('severity'), severity),
    status           = COALESCE(sqlc.narg('status'), status),
    commander        = COALESCE(sqlc.narg('commander'), commander),
    assignee         = COALESCE(sqlc.narg('assignee'), assignee),
    team             = COALESCE(sqlc.narg('team'), team),
    impact           = COALESCE(sqlc.narg('impact'), impact),
    root_cause       = COALESCE(sqlc.narg('root_cause'), root_cause),
    affected_services = COALESCE(sqlc.narg('affected_services'), affected_services),
    affected_hosts   = COALESCE(sqlc.narg('affected_hosts'), affected_hosts),
    tags             = COALESCE(sqlc.narg('tags'), tags),
    acknowledged_at  = COALESCE(sqlc.narg('acknowledged_at'), acknowledged_at),
    resolved_at      = COALESCE(sqlc.narg('resolved_at'), resolved_at),
    updated_at       = now()
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: LinkIncidentAlert :exec
INSERT INTO incident_alerts (incident_id, alert_id)
VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: ListIncidentAlertIDs :many
SELECT alert_id FROM incident_alerts
WHERE incident_id = $1
ORDER BY alert_id;

-- name: CountAlertsByIDs :one
SELECT count(*)::bigint AS count
FROM alerts
WHERE id = ANY(sqlc.arg('ids')::uuid[]);

-- name: InsertTimelineEntry :one
INSERT INTO incident_timeline_entries (incident_id, at, type, author, text)
VALUES ($1, now(), $2, $3, $4)
RETURNING *;

-- name: ListTimelineEntries :many
SELECT * FROM incident_timeline_entries
WHERE incident_id = $1
ORDER BY at ASC, id ASC;