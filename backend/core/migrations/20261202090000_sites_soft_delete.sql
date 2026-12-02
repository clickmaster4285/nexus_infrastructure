-- +goose Up
-- Soft delete: DELETE /api/sites/:id sets deleted_at instead of removing the row,
-- so future resources.site_id references and history stay intact.
ALTER TABLE sites ADD COLUMN deleted_at TIMESTAMPTZ NULL;

-- A code only has to be unique among live sites, so it can be reused after delete.
ALTER TABLE sites DROP CONSTRAINT sites_code_key;
CREATE UNIQUE INDEX sites_code_live_key ON sites (code) WHERE deleted_at IS NULL;

-- +goose Down
-- The old schema has no notion of deleted rows, and they could break UNIQUE(code).
DELETE FROM sites WHERE deleted_at IS NOT NULL;
DROP INDEX IF EXISTS sites_code_live_key;
ALTER TABLE sites ADD CONSTRAINT sites_code_key UNIQUE (code);
ALTER TABLE sites DROP COLUMN deleted_at;
