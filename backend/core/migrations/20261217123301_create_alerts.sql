-- +goose Up
-- Firing / resolved alerts from threshold rules (Step 3b Piece 2).
CREATE TABLE alerts (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    rule_id       UUID NOT NULL REFERENCES alert_rules (id) ON DELETE RESTRICT,
    resource_id   UUID NOT NULL REFERENCES resources (id) ON DELETE RESTRICT,
    status        TEXT NOT NULL DEFAULT 'firing'
                  CHECK (status IN ('firing', 'resolved')),
    severity      TEXT NOT NULL
                  CHECK (severity IN ('critical', 'warning', 'info')),
    metric_name   TEXT NOT NULL CHECK (metric_name <> ''),
    threshold     DOUBLE PRECISION NOT NULL,
    value         DOUBLE PRECISION NOT NULL,
    opened_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    resolved_at   TIMESTAMPTZ NULL,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT alerts_resolved_at_check CHECK (
        (status = 'firing' AND resolved_at IS NULL) OR
        (status = 'resolved' AND resolved_at IS NOT NULL)
    )
);

CREATE UNIQUE INDEX alerts_one_firing_per_rule
    ON alerts (rule_id)
    WHERE status = 'firing';

CREATE INDEX alerts_opened_at_idx ON alerts (opened_at DESC);
CREATE INDEX alerts_resource_idx ON alerts (resource_id);

-- +goose Down
DROP TABLE IF EXISTS alerts;