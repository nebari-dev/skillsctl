// Package sqlstore implements store.Repository on top of database/sql.
//
// The publishing rules (ownership, immutable versions, which version is latest)
// live here once. Everything that differs between database engines is behind
// Dialect. Engine packages open the connection, run their migrations and supply
// a Dialect; see the database package for how one is chosen.
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"

	"github.com/nebari-dev/skillsctl/backend/internal/store"
)

// Dialect holds the differences between database engines.
type Dialect struct {
	// SkillsTable and VersionsTable are the table names as they appear in
	// queries, quoted and schema-qualified if the engine needs it.
	SkillsTable, VersionsTable string
	// Now is an SQL expression for the current time, in the form the engine's
	// timestamp columns store.
	Now string
	// LockRow is appended to a SELECT to lock the row until the transaction
	// ends. Leave it empty if the engine allows only one writer.
	LockRow string
	// Isolation is the level that writes run at. LockRow only works at read
	// committed, where a statement sees what was committed while it waited.
	Isolation sql.IsolationLevel
	// Rebind converts ? parameters to the engine's own syntax. Nil keeps them.
	Rebind func(query string) string
	// AnyTag returns a condition that is true when the tags column contains any
	// of the values bound to the given comma-separated placeholders.
	AnyTag func(placeholders string) string
	// IsUniqueViolation reports whether err is a primary key or unique
	// constraint violation.
	IsUniqueViolation func(err error) bool
	// NoWait makes conn give up at once if another program holds a lock, until
	// restore is called. Nil if the engine stops waiting when the context ends.
	NoWait func(ctx context.Context, conn *sql.Conn) (restore func(), err error)
	// Erase removes content that was set to NULL from the database files. It
	// runs after the transaction. Nil leaves that to the engine.
	Erase func(ctx context.Context, db *sql.DB) error
}

// Repository is a store.Repository backed by an SQL database.
type Repository struct {
	db      *sql.DB
	dialect Dialect
	names   *strings.Replacer
	// counting has room for one value, so that one install is counted at a time.
	// Counts that wait for a lock would otherwise use up the connections.
	counting chan struct{}
}

var _ store.Repository = (*Repository)(nil)

// New creates a repository on a database whose migrations have already run.
func New(db *sql.DB, dialect Dialect) *Repository {
	return &Repository{db: db, dialect: dialect, counting: make(chan struct{}, 1), names: strings.NewReplacer(
		"{skills}", dialect.SkillsTable,
		"{versions}", dialect.VersionsTable,
		"{now}", dialect.Now,
		"{lock}", dialect.LockRow,
	)}
}

// sql turns a query template into the engine's SQL. The {names} come from the
// Dialect. Everything that varies per request must be a ? parameter.
func (r *Repository) sql(template string) string {
	query := r.names.Replace(template)
	if r.dialect.Rebind != nil {
		query = r.dialect.Rebind(query)
	}
	return query
}

// Close closes the underlying database.
func (r *Repository) Close() error {
	return r.db.Close()
}

//nolint:gosec // G202: query is built with string concatenation but all user values use ? parameters
func (r *Repository) ListSkills(ctx context.Context, tags []string, sourceFilter skillsctlv1.SkillSource, pageSize int32, pageToken string) ([]*skillsctlv1.Skill, string, error) {
	if pageToken != "" {
		return nil, "", store.ErrPaginationNotSupported
	}

	query := `SELECT name, description, owner, tags, latest_version, install_count, created_at, updated_at, source, marketplace_id, upstream_url FROM {skills}`
	conditions := []string{"latest_version <> ''"} // empty when every version was unpublished
	var args []any

	if sourceFilter != skillsctlv1.SkillSource_SKILL_SOURCE_UNSPECIFIED {
		conditions = append(conditions, "source = ?")
		args = append(args, int(sourceFilter))
	}

	if len(tags) > 0 {
		// Match skills that have ANY of the requested tags.
		placeholders := make([]string, len(tags))
		for i, tag := range tags {
			placeholders[i] = "?"
			args = append(args, tag)
		}
		conditions = append(conditions, r.dialect.AnyTag(strings.Join(placeholders, ",")))
	}

	query += " WHERE " + strings.Join(conditions, " AND ")

	query += " ORDER BY updated_at DESC"

	const defaultPageSize = 100
	const maxPageSize = 500
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}
	if pageSize > maxPageSize {
		pageSize = maxPageSize
	}
	query += " LIMIT ?"
	args = append(args, pageSize)

	rows, err := r.db.QueryContext(ctx, r.sql(query), args...)
	if err != nil {
		return nil, "", fmt.Errorf("list skills: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var skills []*skillsctlv1.Skill
	for rows.Next() {
		skill, err := scanSkillFields(rows)
		if err != nil {
			return nil, "", err
		}
		skills = append(skills, skill)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("list skills rows: %w", err)
	}
	return skills, "", nil
}

func (r *Repository) GetSkill(ctx context.Context, name string) (*skillsctlv1.Skill, []*skillsctlv1.SkillVersion, error) {
	row := r.db.QueryRowContext(ctx,
		r.sql(`SELECT name, description, owner, tags, latest_version, install_count, created_at, updated_at, source, marketplace_id, upstream_url FROM {skills} WHERE name = ?`),
		name,
	)
	skill, err := scanSkillFields(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, fmt.Errorf("%w: %s", store.ErrNotFound, name)
		}
		return nil, nil, fmt.Errorf("get skill %s: %w", name, err)
	}

	versions, err := r.versions(ctx, r.db, name)
	if err != nil {
		return nil, nil, err
	}
	return skill, versions, nil
}

// queryer is satisfied by both *sql.DB and *sql.Tx.
type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// versions returns every version of a skill, the most recently published first.
func (r *Repository) versions(ctx context.Context, q queryer, name string) ([]*skillsctlv1.SkillVersion, error) {
	rows, err := q.QueryContext(ctx,
		r.sql(`SELECT `+versionColumns+` FROM {versions} WHERE skill_name = ? ORDER BY published_at DESC`),
		name,
	)
	if err != nil {
		return nil, fmt.Errorf("get skill versions %s: %w", name, err)
	}
	defer func() { _ = rows.Close() }()

	var versions []*skillsctlv1.SkillVersion
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		versions = append(versions, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get skill versions rows %s: %w", name, err)
	}
	return versions, nil
}

func (r *Repository) CreateSkillVersion(ctx context.Context, skill *skillsctlv1.Skill, version *skillsctlv1.SkillVersion, content []byte) error {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: r.dialect.Isolation})
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	// Lock the skill so that concurrent publishes see each other's result.
	var existingOwner, existingLatest string
	lockSkill := func() error {
		return tx.QueryRowContext(ctx,
			r.sql(`SELECT owner, latest_version FROM {skills} WHERE name = ?{lock}`),
			skill.Name,
		).Scan(&existingOwner, &existingLatest)
	}

	created := false
	err = lockSkill()
	if errors.Is(err, sql.ErrNoRows) {
		// First publish - create skill.
		created, err = r.insertSkill(ctx, tx, skill, version.Version)
		if err == nil && !created {
			// Another server created it in the meantime.
			err = lockSkill()
		}
	}
	if err != nil {
		return fmt.Errorf("find or create skill: %w", err)
	}

	if !created {
		// Existing skill - check ownership.
		if existingOwner != skill.Owner {
			return fmt.Errorf("%w: not the owner of skill %q", store.ErrPermissionDenied, skill.Name)
		}
		versions, err := r.versions(ctx, tx, skill.Name)
		if err != nil {
			return err
		}
		if err := store.CheckNewVersion(skill.Name, version.Version, versions); err != nil {
			return err
		}
		// Update latest_version only if semver-greater.
		if store.CompareVersions(version.Version, existingLatest) > 0 {
			_, err = tx.ExecContext(ctx,
				r.sql(`UPDATE {skills} SET latest_version = ? WHERE name = ?`),
				version.Version, skill.Name,
			)
			if err != nil {
				return fmt.Errorf("update latest_version: %w", err)
			}
		}
		// Always update updated_at on every successful publish.
		_, err = tx.ExecContext(ctx,
			r.sql(`UPDATE {skills} SET updated_at = {now} WHERE name = ?`),
			skill.Name,
		)
		if err != nil {
			return fmt.Errorf("update updated_at: %w", err)
		}
		// Update description and tags if provided.
		if skill.Description != "" {
			_, err = tx.ExecContext(ctx, r.sql(`UPDATE {skills} SET description = ? WHERE name = ?`), skill.Description, skill.Name)
			if err != nil {
				return fmt.Errorf("update description: %w", err)
			}
		}
		if len(skill.Tags) > 0 {
			tagsJSON, jsonErr := json.Marshal(skill.Tags)
			if jsonErr != nil {
				return fmt.Errorf("marshal tags: %w", jsonErr)
			}
			_, err = tx.ExecContext(ctx, r.sql(`UPDATE {skills} SET tags = ? WHERE name = ?`), string(tagsJSON), skill.Name)
			if err != nil {
				return fmt.Errorf("update tags: %w", err)
			}
		}
	}

	// Insert version - PRIMARY KEY constraint enforces immutability.
	_, err = tx.ExecContext(ctx,
		r.sql(`INSERT INTO {versions} (skill_name, version, published_by, published_by_subject, changelog, digest, size_bytes, content) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`),
		skill.Name, version.Version, version.PublishedBy, version.PublishedBySubject, version.Changelog, version.Digest, version.SizeBytes, content,
	)
	if err != nil {
		if r.dialect.IsUniqueViolation(err) {
			return fmt.Errorf("%w: version %s of %s", store.ErrAlreadyExists, version.Version, skill.Name)
		}
		return fmt.Errorf("insert version: %w", err)
	}

	return tx.Commit()
}

// insertSkill creates the skill and reports whether it did. It returns false if
// a concurrent publish created the skill first.
func (r *Repository) insertSkill(ctx context.Context, tx *sql.Tx, skill *skillsctlv1.Skill, version string) (bool, error) {
	tags := skill.Tags
	if tags == nil {
		tags = []string{} // store [] and not null
	}
	tagsJSON, err := json.Marshal(tags)
	if err != nil {
		return false, fmt.Errorf("marshal tags: %w", err)
	}
	res, err := tx.ExecContext(ctx,
		r.sql(`INSERT INTO {skills} (name, description, owner, tags, latest_version, source) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (name) DO NOTHING`),
		skill.Name, skill.Description, skill.Owner, string(tagsJSON), version,
		int(skillsctlv1.SkillSource_SKILL_SOURCE_INTERNAL),
	)
	if err != nil {
		return false, fmt.Errorf("insert skill: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (r *Repository) GetSkillContent(ctx context.Context, name string, version string, digest string) ([]byte, *skillsctlv1.SkillVersion, error) {
	// Build query - use a subquery to resolve latest version atomically when
	// version is empty, avoiding a TOCTOU race between two separate reads.
	query := `SELECT ` + versionColumns + `, content FROM {versions} WHERE skill_name = ?`
	var args []any
	args = append(args, name)

	if version == "" {
		query += ` AND version = (SELECT latest_version FROM {skills} WHERE name = ?)`
		args = append(args, name)
	} else {
		query += ` AND version = ?`
		args = append(args, version)
	}

	var content []byte
	v, err := scanVersion(r.db.QueryRowContext(ctx, r.sql(query), args...), &content)
	if errors.Is(err, sql.ErrNoRows) {
		if version == "" {
			// The skill exists without a latest version if all were unpublished.
			var latest string
			err := r.db.QueryRowContext(ctx, r.sql(`SELECT latest_version FROM {skills} WHERE name = ?`), name).Scan(&latest)
			if err == nil && latest == "" {
				return nil, nil, &store.UnpublishedError{Name: name}
			}
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, nil, fmt.Errorf("get latest version: %w", err)
			}
			return nil, nil, fmt.Errorf("%w: %s (no version available)", store.ErrNotFound, name)
		}
		return nil, nil, fmt.Errorf("%w: %s@%s", store.ErrNotFound, name, version)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("get skill content: %w", err)
	}

	if v.UnpublishedAt != nil {
		return nil, nil, &store.UnpublishedError{Name: name, Version: v}
	}

	if content == nil {
		return nil, nil, fmt.Errorf("%w: no content for %s@%s", store.ErrNotFound, name, version)
	}

	if digest != "" && v.Digest != digest {
		return nil, nil, fmt.Errorf("%w: expected %s, got %s", store.ErrDigestMismatch, digest, v.Digest)
	}

	return content, v, nil
}

func (r *Repository) CountInstall(ctx context.Context, name string) error {
	select {
	case r.counting <- struct{}{}:
		defer func() { <-r.counting }()
	case <-ctx.Done():
		return fmt.Errorf("count install: %w", ctx.Err())
	}
	conn, err := r.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("count install: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if r.dialect.NoWait != nil {
		restore, err := r.dialect.NoWait(ctx, conn)
		if err != nil {
			return fmt.Errorf("count install: %w", err)
		}
		defer restore()
	}
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{Isolation: r.dialect.Isolation})
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, r.sql(`UPDATE {skills} SET install_count = install_count + 1 WHERE name = ?`), name)
	if err != nil {
		return fmt.Errorf("count install: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("count install: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("%w: %s", store.ErrNotFound, name)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func (r *Repository) Unpublish(ctx context.Context, u store.Unpublish) ([]*skillsctlv1.SkillVersion, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: r.dialect.Isolation})
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	// Publishing takes the same lock, so neither misses the other's change to
	// which version is latest.
	var owner, latest string
	err = tx.QueryRowContext(ctx, r.sql(`SELECT owner, latest_version FROM {skills} WHERE name = ?{lock}`), u.Name).Scan(&owner, &latest)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: %s", store.ErrNotFound, u.Name)
	}
	if err != nil {
		return nil, fmt.Errorf("lock skill: %w", err)
	}
	if !u.Admin && owner != u.Actor {
		return nil, fmt.Errorf("%w: not the owner of skill %q", store.ErrPermissionDenied, u.Name)
	}

	versions, err := r.versions(ctx, tx, u.Name)
	if err != nil {
		return nil, err
	}
	targets := map[string]bool{}
	for _, v := range versions {
		if u.Version != "" && v.Version != u.Version {
			continue
		}
		if v.UnpublishedAt == nil {
			targets[v.Version] = true
		} else if u.Version != "" {
			return nil, &store.UnpublishedError{Name: u.Name, Version: v}
		}
	}
	if len(targets) == 0 {
		if u.Version != "" {
			return nil, fmt.Errorf("%w: %s@%s", store.ErrNotFound, u.Name, u.Version)
		}
		return nil, &store.UnpublishedError{Name: u.Name}
	}

	for version := range targets {
		_, err = tx.ExecContext(ctx,
			r.sql(`UPDATE {versions} SET content = NULL, unpublished_at = {now}, unpublished_by = ?, unpublished_by_subject = ?, unpublish_reason = ? WHERE skill_name = ? AND version = ?`),
			u.By, u.Actor, u.Reason, u.Name, version,
		)
		if err != nil {
			return nil, fmt.Errorf("unpublish version: %w", err)
		}
	}
	// Read the records again for the time the database set.
	versions, err = r.versions(ctx, tx, u.Name)
	if err != nil {
		return nil, err
	}
	if targets[latest] {
		_, err = tx.ExecContext(ctx, r.sql(`UPDATE {skills} SET latest_version = ? WHERE name = ?`), store.LatestVersion(versions), u.Name)
		if err != nil {
			return nil, fmt.Errorf("update latest_version: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}
	if r.dialect.Erase != nil {
		// The version is unpublished, whether or not this works or the client
		// is still waiting.
		if err := r.dialect.Erase(context.WithoutCancel(ctx), r.db); err != nil {
			log.Printf("unpublished %q, but old content remains in the database files for now: %v", u.Name, err)
		}
	}
	return slices.DeleteFunc(versions, func(v *skillsctlv1.SkillVersion) bool { return !targets[v.Version] }), nil
}

// scanner is satisfied by both *sql.Row and *sql.Rows.
type scanner interface {
	Scan(dest ...any) error
}

func scanSkillFields(sc scanner) (*skillsctlv1.Skill, error) {
	var (
		name, desc, owner, tagsJSON, version string
		installs                             int64
		createdAt, updatedAt                 string
		source                               int
		marketplaceID, upstreamURL           string
	)
	if err := sc.Scan(&name, &desc, &owner, &tagsJSON, &version, &installs, &createdAt, &updatedAt, &source, &marketplaceID, &upstreamURL); err != nil {
		return nil, err
	}

	var tags []string
	if err := json.Unmarshal([]byte(tagsJSON), &tags); err != nil {
		return nil, fmt.Errorf("unmarshal tags for %s: %w", name, err)
	}

	skill := &skillsctlv1.Skill{
		Name:          name,
		Description:   desc,
		Owner:         owner,
		Tags:          tags,
		LatestVersion: version,
		InstallCount:  installs,
		Source:        validSkillSource(source),
		MarketplaceId: marketplaceID,
		UpstreamUrl:   upstreamURL,
	}

	if createdAt != "" {
		t, err := parseTimestamp(createdAt)
		if err != nil {
			return nil, fmt.Errorf("parse created_at for %s: %w", name, err)
		}
		skill.CreatedAt = t
	}
	if updatedAt != "" {
		t, err := parseTimestamp(updatedAt)
		if err != nil {
			return nil, fmt.Errorf("parse updated_at for %s: %w", name, err)
		}
		skill.UpdatedAt = t
	}

	return skill, nil
}

// versionColumns are the columns that scanVersion reads.
const versionColumns = `version, changelog, oci_ref, digest, size_bytes, published_by, published_at, draft, unpublished_at, unpublished_by, unpublish_reason, published_by_subject, unpublished_by_subject`

// scanVersion reads versionColumns, and any columns after them into more.
func scanVersion(sc scanner, more ...any) (*skillsctlv1.SkillVersion, error) {
	var (
		version, changelog, ociRef, digest, publishedBy string
		sizeBytes                                       int64
		publishedAt                                     string
		draft                                           bool
		unpublishedAt                                   sql.NullString
		unpublishedBy, reason                           string
		publisherSubject, unpublisherSubject            string
	)
	dest := []any{&version, &changelog, &ociRef, &digest, &sizeBytes, &publishedBy, &publishedAt, &draft, &unpublishedAt, &unpublishedBy, &reason, &publisherSubject, &unpublisherSubject}
	if err := sc.Scan(append(dest, more...)...); err != nil {
		return nil, fmt.Errorf("scan version: %w", err)
	}

	v := &skillsctlv1.SkillVersion{
		Version:     version,
		Changelog:   changelog,
		OciRef:      ociRef,
		Digest:      digest,
		SizeBytes:   sizeBytes,
		PublishedBy: publishedBy,
		Draft:       draft,

		UnpublishedBy:   unpublishedBy,
		UnpublishReason: reason,

		PublishedBySubject:   publisherSubject,
		UnpublishedBySubject: unpublisherSubject,
	}

	if publishedAt != "" {
		t, err := parseTimestamp(publishedAt)
		if err != nil {
			return nil, fmt.Errorf("parse published_at: %w", err)
		}
		v.PublishedAt = t
	}
	if unpublishedAt.Valid {
		t, err := parseTimestamp(unpublishedAt.String)
		if err != nil {
			return nil, fmt.Errorf("parse unpublished_at: %w", err)
		}
		v.UnpublishedAt = t
	}

	return v, nil
}

// validSkillSource returns the SkillSource for a known enum value, or
// SKILL_SOURCE_UNSPECIFIED if the integer doesn't map to a known value.
func validSkillSource(v int) skillsctlv1.SkillSource {
	if v < 0 || v > math.MaxInt32 {
		return skillsctlv1.SkillSource_SKILL_SOURCE_UNSPECIFIED
	}
	if _, ok := skillsctlv1.SkillSource_name[int32(v)]; ok { //nolint:gosec // overflow guarded above
		return skillsctlv1.SkillSource(v) //nolint:gosec // overflow guarded above
	}
	return skillsctlv1.SkillSource_SKILL_SOURCE_UNSPECIFIED
}

// parseTimestamp tries multiple time formats because the canonical format from
// SQLite's strftime('%Y-%m-%dT%H:%M:%fZ') includes milliseconds, but data may
// also be inserted manually or by goose seeds using simpler formats.
func parseTimestamp(s string) (*timestamppb.Timestamp, error) {
	formats := []string{
		time.RFC3339Nano, // how database/sql renders a native timestamp column
		"2006-01-02T15:04:05.000Z",
		"2006-01-02T15:04:05Z",
		"2006-01-02 15:04:05",
	}
	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			return timestamppb.New(t), nil
		}
	}
	return nil, fmt.Errorf("cannot parse timestamp %q", s)
}
