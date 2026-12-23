-- Names in braces are replaced before this runs. See migrations.go.
CREATE TABLE {skills} (
    name            TEXT PRIMARY KEY,
    description     TEXT NOT NULL,
    owner           TEXT NOT NULL,
    tags            JSONB NOT NULL DEFAULT '[]',
    latest_version  TEXT NOT NULL,
    install_count   BIGINT NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    source          INTEGER NOT NULL,
    marketplace_id  TEXT NOT NULL DEFAULT '',
    upstream_url    TEXT NOT NULL DEFAULT ''
);

CREATE INDEX {skills_updated_idx} ON {skills} (updated_at DESC);

CREATE TABLE {versions} (
    skill_name    TEXT NOT NULL REFERENCES {skills} (name) ON DELETE CASCADE,
    version       TEXT NOT NULL,
    oci_ref       TEXT NOT NULL DEFAULT '',
    digest        TEXT NOT NULL DEFAULT '',
    published_by  TEXT NOT NULL DEFAULT '',
    changelog     TEXT NOT NULL DEFAULT '',
    size_bytes    BIGINT NOT NULL DEFAULT 0,
    draft         BOOLEAN NOT NULL DEFAULT FALSE,
    published_at  TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    content       BYTEA,
    PRIMARY KEY (skill_name, version)
);
