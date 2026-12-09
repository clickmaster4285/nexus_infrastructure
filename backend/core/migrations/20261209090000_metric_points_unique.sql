-- +goose Up
-- Live connections, Step 1: a resent batch must never be stored twice.

-- Same columns as the old index, so chart queries keep using it; now UNIQUE,
-- so the same point (resource, name, device, time) can exist only once.
-- (On a hypertable a unique index must include the time column; this one does.)
DROP INDEX IF EXISTS metric_points_series_idx;
CREATE UNIQUE INDEX metric_points_series_key ON metric_points (resource_id, name, device, time DESC);

-- Late data: ingest accepts points up to 25 h old (agent disk buffer = 24 h).
-- The roll-ups must re-check that far back, or late points never reach the
-- 24h/7d/30d charts. One extra bucket on top: 26 h (1-minute), 27 h (1-hour).
-- A refresh only recomputes buckets that really changed, so this stays cheap.
-- Must stay below raw retention (7 d), or a refresh would wipe roll-up rows.
SELECT remove_continuous_aggregate_policy('metric_points_1m');
SELECT add_continuous_aggregate_policy('metric_points_1m',
    start_offset      => INTERVAL '26 hours',
    end_offset        => INTERVAL '1 minute',
    schedule_interval => INTERVAL '1 minute');

SELECT remove_continuous_aggregate_policy('metric_points_1h');
SELECT add_continuous_aggregate_policy('metric_points_1h',
    start_offset      => INTERVAL '27 hours',
    end_offset        => INTERVAL '1 hour',
    schedule_interval => INTERVAL '30 minutes');

-- +goose Down
SELECT remove_continuous_aggregate_policy('metric_points_1h');
SELECT add_continuous_aggregate_policy('metric_points_1h',
    start_offset      => INTERVAL '3 hours',
    end_offset        => INTERVAL '1 hour',
    schedule_interval => INTERVAL '30 minutes');

SELECT remove_continuous_aggregate_policy('metric_points_1m');
SELECT add_continuous_aggregate_policy('metric_points_1m',
    start_offset      => INTERVAL '1 hour',
    end_offset        => INTERVAL '1 minute',
    schedule_interval => INTERVAL '1 minute');

DROP INDEX IF EXISTS metric_points_series_key;
CREATE INDEX metric_points_series_idx ON metric_points (resource_id, name, device, time DESC);
