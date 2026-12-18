-- +goose Up
-- Piece 3: UI statuses + ack/assign/silence fields; one open alert per rule.
ALTER TABLE alerts DROP CONSTRAINT IF EXISTS alerts_status_check;
ALTER TABLE alerts ADD CONSTRAINT alerts_status_check
    CHECK (status IN ('firing', 'acknowledged', 'silenced', 'resolved'));

ALTER TABLE alerts DROP CONSTRAINT IF EXISTS alerts_resolved_at_check;
ALTER TABLE alerts ADD CONSTRAINT alerts_resolved_at_check CHECK (
    (status = 'resolved' AND resolved_at IS NOT NULL) OR
    (status <> 'resolved' AND resolved_at IS NULL)
);

ALTER TABLE alerts
    ADD COLUMN IF NOT EXISTS acknowledged_at  TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS acknowledged_by  TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS assignee         TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS silenced_until   TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS resolved_by      TEXT NOT NULL DEFAULT '';

DROP INDEX IF EXISTS alerts_one_firing_per_rule;
CREATE UNIQUE INDEX alerts_one_open_per_rule
    ON alerts (rule_id)
    WHERE status IN ('firing', 'acknowledged', 'silenced');

-- +goose Down
DROP INDEX IF EXISTS alerts_one_open_per_rule;
DROP INDEX IF EXISTS alerts_one_firing_per_rule;
CREATE UNIQUE INDEX alerts_one_firing_per_rule
    ON alerts (rule_id)
    WHERE status = 'firing';

ALTER TABLE alerts
    DROP COLUMN IF EXISTS acknowledged_at,
    DROP COLUMN IF EXISTS acknowledged_by,
    DROP COLUMN IF EXISTS assignee,
    DROP COLUMN IF EXISTS silenced_until,
    DROP COLUMN IF EXISTS resolved_by;

ALTER TABLE alerts DROP CONSTRAINT IF EXISTS alerts_resolved_at_check;
ALTER TABLE alerts ADD CONSTRAINT alerts_resolved_at_check CHECK (
    (status = 'firing' AND resolved_at IS NULL) OR
    (status = 'resolved' AND resolved_at IS NOT NULL)
);
ALTER TABLE alerts DROP CONSTRAINT IF EXISTS alerts_status_check;
ALTER TABLE alerts ADD CONSTRAINT alerts_status_check
    CHECK (status IN ('firing', 'resolved'));