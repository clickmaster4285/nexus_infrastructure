-- +goose Up
-- A resource is one monitored thing at a site: server, network device, IoT device, …
-- One table for every kind; kind-specific fields live in `attributes`.
-- Live metrics (CPU, memory, latency, …) are NOT stored here (Phase 3, Timescale).
CREATE TABLE resources (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id       UUID NOT NULL REFERENCES sites (id) ON DELETE RESTRICT,
    kind          TEXT NOT NULL
                  CHECK (kind IN ('server', 'network', 'iot', 'storage', 'other')),
    name          TEXT NOT NULL CHECK (name <> ''),
    hostname      TEXT NOT NULL DEFAULT '',
    ip            INET NULL,                        -- private / management address
    public_ip     INET NULL,
    vendor        TEXT NOT NULL DEFAULT '',         -- e.g. Dell, Cisco
    model         TEXT NOT NULL DEFAULT '',
    environment   TEXT NOT NULL DEFAULT '',         -- e.g. Production, Staging
    tags          TEXT[] NOT NULL DEFAULT '{}',
    -- pending = discovered, waiting for a person to approve it.
    status        TEXT NOT NULL DEFAULT 'online'
                  CHECK (status IN ('pending', 'online', 'degraded', 'offline', 'maintenance')),
    -- How it got into the inventory.
    source        TEXT NOT NULL DEFAULT 'manual'
                  CHECK (source IN ('manual', 'agent', 'discovery', 'cloud')),
    -- Stable identity for de-duplication: 'serial:…', 'mac:…', 'aws:i-…'. NULL if unknown.
    external_id   TEXT NULL CHECK (external_id <> ''),
    -- Kind-specific fields, e.g. server {"os": "...", "provider": "..."}, network {"deviceType": "switch"}.
    attributes    JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(attributes) = 'object'),
    last_seen_at  TIMESTAMPTZ NULL,                 -- last agent/collector report
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at    TIMESTAMPTZ NULL
);

CREATE INDEX resources_site_live_idx ON resources (site_id) WHERE deleted_at IS NULL;
CREATE INDEX resources_kind_idx ON resources (kind);
CREATE INDEX resources_status_idx ON resources (status);
CREATE UNIQUE INDEX resources_external_id_live_key ON resources (external_id)
    WHERE deleted_at IS NULL AND external_id IS NOT NULL;

-- +goose Down
DROP TABLE IF EXISTS resources;
