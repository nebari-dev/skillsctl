-- +goose Up
-- The OIDC subjects are empty on records from before they were stored.
ALTER TABLE skill_versions ADD COLUMN published_by_subject TEXT NOT NULL DEFAULT '';
ALTER TABLE skill_versions ADD COLUMN unpublished_by_subject TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE skill_versions DROP COLUMN unpublished_by_subject;
ALTER TABLE skill_versions DROP COLUMN published_by_subject;
