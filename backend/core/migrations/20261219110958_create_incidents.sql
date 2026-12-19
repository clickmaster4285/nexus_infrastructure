-- +goose Up
-- Incidents thin v1 (Step 3b). Postmortem later.
CREATE TABLE incidents (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title               TEXT NOT NULL CHECK (title <> ''),
    severity            TEXT NOT NULL
                        CHECK (severity IN ('SEV1', 'SEV2', 'SEV3', 'SEV4')),
    status              TEXT NOT NULL DEFAULT 'Investigating'
                        CHECK (status IN ('Investigating', 'Identified', 'Monitoring', 'Resolved')),
    commander           TEXT NOT NULL DEFAULT '',
    assignee            TEXT NULL,
    team                TEXT NOT NULL DEFAULT '',
    impact              TEXT NOT NULL DEFAULT '',
    root_cause          TEXT NOT NULL DEFAULT '',
    affected_services   TEXT[] NOT NULL DEFAULT '{}',
    affected_hosts      TEXT[] NOT NULL DEFAULT '{}',
    tags                TEXT[] NOT NULL DEFAULT '{}',
    started_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    acknowledged_at     TIMESTAMPTZ NULL,
    resolved_at         TIMESTAMPTZ NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT incidents_resolved_check CHECK (
        (status = 'Resolved' AND resolved_at IS NOT NULL) OR
        (status <> 'Resolved' AND resolved_at IS NULL)
    )
);

CREATE INDEX incidents_started_at_idx ON incidents (started_at DESC);
CREATE INDEX incidents_status_idx ON incidents (status);

CREATE TABLE incident_alerts (
    incident_id UUID NOT NULL REFERENCES incidents (id) ON DELETE CASCADE,
    alert_id    UUID NOT NULL REFERENCES alerts (id) ON DELETE CASCADE,
    PRIMARY KEY (incident_id, alert_id)
);

CREATE INDEX incident_alerts_alert_idx ON incident_alerts (alert_id);

CREATE TABLE incident_timeline_entries (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    incident_id UUID NOT NULL REFERENCES incidents (id) ON DELETE CASCADE,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    type        TEXT NOT NULL
                CHECK (type IN ('created', 'acknowledged', 'update', 'escalated', 'resolved', 'status_changed')),
    author      TEXT NOT NULL DEFAULT '',
    text        TEXT NOT NULL DEFAULT ''
);

CREATE INDEX incident_timeline_incident_idx
    ON incident_timeline_entries (incident_id, at);

-- +goose Down
DROP TABLE IF EXISTS incident_timeline_entries;
DROP TABLE IF EXISTS incident_alerts;
DROP TABLE IF EXISTS incidents;
