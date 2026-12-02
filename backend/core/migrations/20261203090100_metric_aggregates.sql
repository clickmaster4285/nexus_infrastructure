-- +goose NO TRANSACTION
-- +goose Up
-- NO TRANSACTION: CREATE MATERIALIZED VIEW ... WITH (timescaledb.continuous)
-- cannot run inside a transaction block. Each statement below runs on its own.

-- 1-minute roll-up. materialized_only = false: queries also see the not yet
-- materialized tail, so charts are current without waiting for the policy.
CREATE MATERIALIZED VIEW metric_points_1m
WITH (timescaledb.continuous, timescaledb.materialized_only = false) AS
SELECT time_bucket(INTERVAL '1 minute', time) AS bucket,
       resource_id,
       name,
       device,
       avg(value) AS avg,
       min(value) AS min,
       max(value) AS max
FROM metric_points
GROUP BY bucket, resource_id, name, device
WITH NO DATA;

-- 1-hour roll-up, same shape, for long ranges.
CREATE MATERIALIZED VIEW metric_points_1h
WITH (timescaledb.continuous, timescaledb.materialized_only = false) AS
SELECT time_bucket(INTERVAL '1 hour', time) AS bucket,
       resource_id,
       name,
       device,
       avg(value) AS avg,
       min(value) AS min,
       max(value) AS max
FROM metric_points
GROUP BY bucket, resource_id, name, device
WITH NO DATA;

SELECT add_continuous_aggregate_policy('metric_points_1m',
    start_offset      => INTERVAL '1 hour',
    end_offset        => INTERVAL '1 minute',
    schedule_interval => INTERVAL '1 minute');

SELECT add_continuous_aggregate_policy('metric_points_1h',
    start_offset      => INTERVAL '3 hours',
    end_offset        => INTERVAL '1 hour',
    schedule_interval => INTERVAL '30 minutes');

-- Roll-ups outlive the raw points (7 days).
SELECT add_retention_policy('metric_points_1m', INTERVAL '90 days');
SELECT add_retention_policy('metric_points_1h', INTERVAL '365 days');

-- +goose Down
DROP MATERIALIZED VIEW IF EXISTS metric_points_1h;
DROP MATERIALIZED VIEW IF EXISTS metric_points_1m;
