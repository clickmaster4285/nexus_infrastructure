-- +goose Up
-- Enrollment tokens let a host agent join a site. With resource_id set the token
-- is an "attach" token: it can be spent once, to adopt that existing resource.
CREATE TABLE enrollment_tokens (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id     UUID NOT NULL REFERENCES sites (id) ON DELETE RESTRICT,
    label       TEXT NOT NULL DEFAULT '',
    token_hash  TEXT NOT NULL UNIQUE,
    resource_id UUID NULL REFERENCES resources (id) ON DELETE CASCADE,
    expires_at  TIMESTAMPTZ NOT NULL,
    revoked_at  TIMESTAMPTZ NULL,
    uses        INT NOT NULL DEFAULT 0,
    created_by  UUID NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX enrollment_tokens_site_idx ON enrollment_tokens (site_id);

-- One row per enrolled agent key. At most one live (non-revoked) agent per resource.
CREATE TABLE agents (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    resource_id  UUID NOT NULL REFERENCES resources (id) ON DELETE CASCADE,
    key_hash     TEXT NOT NULL UNIQUE,
    machine_id   TEXT NOT NULL,
    version      TEXT NOT NULL DEFAULT '',
    enrolled_via UUID NULL REFERENCES enrollment_tokens (id) ON DELETE SET NULL,
    last_seen_at TIMESTAMPTZ NULL,
    revoked_at   TIMESTAMPTZ NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX agents_resource_live_key ON agents (resource_id) WHERE revoked_at IS NULL;

-- +goose Down
DROP TABLE IF EXISTS agents;
DROP TABLE IF EXISTS enrollment_tokens;
