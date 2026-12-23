-- Names in braces are replaced before this runs. See migrations.go.
-- A version is unpublished when unpublished_at is set. Its content is NULL then,
-- but some versions from old releases also have no content.
ALTER TABLE {versions} ADD COLUMN unpublished_at TIMESTAMPTZ;
ALTER TABLE {versions} ADD COLUMN unpublished_by TEXT NOT NULL DEFAULT '';
ALTER TABLE {versions} ADD COLUMN unpublish_reason TEXT NOT NULL DEFAULT '';
