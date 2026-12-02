-- name: InsertMetricPoints :copyfrom
INSERT INTO metric_points (time, resource_id, name, device, value)
VALUES ($1, $2, $3, $4, $5);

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
