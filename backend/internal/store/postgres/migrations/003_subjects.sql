-- Names in braces are replaced before this runs. See migrations.go.
-- The OIDC subjects are empty on records from before they were stored.
ALTER TABLE {versions} ADD COLUMN published_by_subject TEXT NOT NULL DEFAULT '';
ALTER TABLE {versions} ADD COLUMN unpublished_by_subject TEXT NOT NULL DEFAULT '';
