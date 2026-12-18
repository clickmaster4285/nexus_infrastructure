-- name: InsertMetricPointsSkipDuplicates :execrows
-- Skips rows that already exist (same resource, name, device and time), so
-- an agent's resend after a lost reply never stores a point twice.
INSERT INTO metric_points (time, resource_id, name, device, value)
SELECT unnest(sqlc.arg('times')::timestamptz[]),
       sqlc.arg('resource_id')::uuid,
       unnest(sqlc.arg('names')::text[]),
       unnest(sqlc.arg('devices')::text[]),
       unnest(sqlc.arg('vals')::float8[])
ON CONFLICT DO NOTHING;

-- name: MetricSeriesRaw :many
SELECT time_bucket(sqlc.arg('step')::interval, time)::timestamptz AS t,
       name,
       device,
       avg(value)::float8 AS value
FROM metric_points
WHERE resource_id = sqlc.arg('resource_id')
  AND name = ANY(sqlc.arg('names')::text[])
  AND time >= sqlc.arg('from')::timestamptz AND time < sqlc.arg('to')::timestamptz
GROUP BY name, device, t
ORDER BY name, device, t;

-- name: MetricSeries1m :many
SELECT time_bucket(sqlc.arg('step')::interval, bucket)::timestamptz AS t,
       name,
       device,
       avg(avg)::float8 AS value
FROM metric_points_1m
WHERE resource_id = sqlc.arg('resource_id')
  AND name = ANY(sqlc.arg('names')::text[])
  AND bucket >= sqlc.arg('from')::timestamptz AND bucket < sqlc.arg('to')::timestamptz
GROUP BY name, device, t
ORDER BY name, device, t;

-- name: MetricSeries1h :many
SELECT time_bucket(sqlc.arg('step')::interval, bucket)::timestamptz AS t,
       name,
       device,
       avg(avg)::float8 AS value
FROM metric_points_1h
WHERE resource_id = sqlc.arg('resource_id')
  AND name = ANY(sqlc.arg('names')::text[])
  AND bucket >= sqlc.arg('from')::timestamptz AND bucket < sqlc.arg('to')::timestamptz
GROUP BY name, device, t
ORDER BY name, device, t;

-- name: LatestMetrics :many
SELECT DISTINCT ON (name, device) name, device, value, time
FROM metric_points
WHERE resource_id = $1 AND time > now() - interval '15 minutes'
ORDER BY name, device, time DESC;

-- name: LatestMetricValue :one
-- Newest point for one series in the last 15 minutes (evaluator).
-- device = '' means "any device": prefer an exact empty-device series (cpu/mem),
-- otherwise the highest value among labeled series (disk mounts / net ifaces).
SELECT value, time
FROM metric_points
WHERE resource_id = $1
  AND name = $2
  AND time > now() - interval '15 minutes'
  AND (
    device = sqlc.arg(device)::text
    OR sqlc.arg(device)::text = ''
  )
ORDER BY
  CASE WHEN device = sqlc.arg(device)::text THEN 0 ELSE 1 END,
  value DESC,
  time DESC
LIMIT 1;