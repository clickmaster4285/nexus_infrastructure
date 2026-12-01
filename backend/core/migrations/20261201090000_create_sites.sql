-- +goose Up
-- A site is a physical place (data center, office, edge POP).
-- Resources (servers, network devices, IoT) will reference sites.id later.
CREATE TABLE sites (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name         TEXT NOT NULL,
    code         TEXT NOT NULL UNIQUE,               -- short human id, e.g. DC-1
    city         TEXT NOT NULL DEFAULT '',
    country      TEXT NOT NULL DEFAULT '',
    country_code CHAR(2) NOT NULL DEFAULT '',        -- ISO 3166-1 alpha-2, e.g. US
    lat          DOUBLE PRECISION NOT NULL CHECK (lat BETWEEN -90 AND 90),
    lng          DOUBLE PRECISION NOT NULL CHECK (lng BETWEEN -180 AND 180),
    status       TEXT NOT NULL DEFAULT 'healthy'
                 CHECK (status IN ('healthy', 'degraded', 'offline', 'maintenance')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX sites_status_idx ON sites (status);

-- +goose Down
DROP TABLE IF EXISTS sites;
