-- +goose Up
-- A version is unpublished when unpublished_at is set. Its content is NULL then,
-- but some versions from old releases also have no content.
ALTER TABLE skill_versions ADD COLUMN unpublished_at TEXT;
ALTER TABLE skill_versions ADD COLUMN unpublished_by TEXT NOT NULL DEFAULT '';
ALTER TABLE skill_versions ADD COLUMN unpublish_reason TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE skill_versions DROP COLUMN unpublish_reason;
ALTER TABLE skill_versions DROP COLUMN unpublished_by;
ALTER TABLE skill_versions DROP COLUMN unpublished_at;
