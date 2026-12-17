-- +goose Up
-- Minimal threshold alert rules (Step 3b Piece 1). Evaluator comes in Piece 2.
CREATE TABLE alert_rules (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name              TEXT NOT NULL CHECK (name <> ''),
    description       TEXT NOT NULL DEFAULT '',
    resource_id       UUID NOT NULL REFERENCES resources (id) ON DELETE RESTRICT,
    metric_name       TEXT NOT NULL CHECK (metric_name <> ''),
    operator          TEXT NOT NULL DEFAULT '>'
                      CHECK (operator IN ('>')),
    threshold         DOUBLE PRECISION NOT NULL,
    duration_seconds  INT NULL CHECK (duration_seconds IS NULL OR duration_seconds >= 0),
    severity          TEXT NOT NULL DEFAULT 'warning'
                      CHECK (severity IN ('critical', 'warning', 'info')),
    enabled           BOOLEAN NOT NULL DEFAULT TRUE,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at        TIMESTAMPTZ NULL
);

CREATE INDEX alert_rules_resource_live_idx
    ON alert_rules (resource_id)
    WHERE deleted_at IS NULL;

CREATE INDEX alert_rules_enabled_live_idx
    ON alert_rules (enabled)
    WHERE deleted_at IS NULL AND enabled = TRUE;

-- +goose Down
DROP TABLE IF EXISTS alert_rules;