-- +goose Up
-- Phase 3: live metrics live in TimescaleDB, not in `resources`.
-- One narrow table (one row per sample) instead of a column per metric: new
-- metrics (disk, net, temperature, …) need no migration, only a new `name`.
CREATE EXTENSION IF NOT EXISTS timescaledb;

CREATE TABLE metric_points (
    time        TIMESTAMPTZ      NOT NULL,
    resource_id UUID             NOT NULL,              -- no FK: hypertable inserts stay cheap
    name        TEXT             NOT NULL,              -- e.g. cpu.usage, mem.used_pct, disk.used_pct
    device      TEXT             NOT NULL DEFAULT '',   -- e.g. a mount point or NIC; '' when not per-device
    value       DOUBLE PRECISION NOT NULL
);

-- 1-day chunks keep retention drops cheap and recent chunks small.
SELECT create_hypertable('metric_points', by_range('time', INTERVAL '1 day'));

-- Serves "one series for one resource, newest first".
CREATE INDEX metric_points_series_idx ON metric_points (resource_id, name, device, time DESC);

-- Raw points are only kept for a week; the roll-ups (next migration) keep history.
-- No compression for now: roughly 1M rows per host over 7 days.
SELECT add_retention_policy('metric_points', INTERVAL '7 days');

-- +goose Down
-- The extension stays: it is harmless and other objects may rely on it.
DROP TABLE IF EXISTS metric_points;
