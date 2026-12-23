---
title: "Publishing skills"
---

Skills are directories containing a `SKILL.md` file (and any supporting files) that provide Claude Code with specialized instructions, context, or behavior. Publishing a skill makes it available to everyone with access to your registry.

## Write a skill

A skill is a directory with `SKILL.md` at its root. Subdirectories like `scripts/`, `references/`, and `assets/` are packaged and preserved during publish and install.

Here is an example skill that helps write SQL queries. Create the directory structure:

```
sql-writer/
  SKILL.md
```

And put this in `sql-writer/SKILL.md`:

```markdown
---
name: sql-writer
description: Helps write and optimize PostgreSQL queries. Use when asked to write, review, or speed up SQL.
---

# SQL Query Writer

You help write and optimize SQL queries for PostgreSQL databases.

## Guidelines

- Always use explicit column names - never SELECT *
- Add comments explaining complex joins or subqueries
- Suggest indexes when a query would benefit from them
- Use CTEs (WITH clauses) for readability when queries have multiple steps
- Format queries with consistent indentation: 2 spaces per level

## Output format

When writing a query, provide:
1. The query itself, formatted and commented
2. A brief explanation of the approach
3. Any index recommendations, if applicable

## Examples

User: "Get all users who placed an order in the last 30 days"

```sql
-- Users with recent order activity
SELECT DISTINCT
  u.id,
  u.email,
  u.created_at
FROM users u
INNER JOIN orders o ON o.user_id = u.id
WHERE o.created_at >= NOW() - INTERVAL '30 days'
ORDER BY u.id;
```
```

The frontmatter between the `---` lines is required: `name` identifies the skill, and agents read `description` to decide when to use it. See [Writing skills](/concepts/writing-skills/).

## Publish the skill

Use `skillsctl publish` with the required flags:

```bash
skillsctl publish \
  --dir ./sql-writer \
  --version 1.0.0 \
  --tag sql \
  --tag database \
  --changelog "initial release"
```

Flags:

| Flag | Required | Description |
|------|----------|-------------|
| `--version` | yes | Semantic version (e.g. `1.0.0`) |
| `--dir` | yes | Path to the skill directory (must contain `SKILL.md` at its root) |
| `--name` | no | Skill identifier. Defaults to the frontmatter `name`, which it must match |
| `--description` | no | Short description shown in `explore`. Defaults to the frontmatter `description` |
| `--tag` | no | Tag for filtering (repeatable) |
| `--changelog` | no | Release notes for this version |
| `--include-hidden` | no | Also package files and directories whose name starts with a dot |

Hidden files such as `.env` and `.git` are left out by default, and `publish` lists what it packaged. The directory is packaged into a deterministic tar.gz before upload. The server enforces configurable upload limits (total size, file count, per-file size); `GET /limits` returns the current values.

On success:

```
Published sql-writer@1.0.0 (sha256:4ec7c53222c8a758c722e2111541035ce700d5ae7bd0898c5f1b1a743e6450fd)
```

The digest is printed inline. Save it if you want to share a verified install command with your team.

## Versions are immutable

Once published, a version cannot be overwritten. If you try:

```bash
skillsctl publish --dir ./sql-writer --version 1.0.0
```

```
Error: already exists: version 1.0.0 of sql-writer
```

To release an update, increment the version:

```bash
skillsctl publish \
  --dir ./sql-writer \
  --version 1.1.0 \
  --tag sql \
  --tag database \
  --changelog "add CTE guidance and index recommendations"
```

Version immutability ensures that anyone who installed `sql-writer@1.0.0` with a pinned version or digest will always get exactly what was published, even after newer versions are released.

## Authentication

On a server configured with OIDC, you must be logged in before publishing:

```bash
skillsctl auth login
skillsctl publish --dir ./sql-writer --version 1.0.0
```

Run `skillsctl auth login` and follow the device flow prompt in your browser. The CLI discovers the OIDC issuer URL automatically from the server.

On a dev mode server (no OIDC), publish works without authentication.

## Ownership

The skill is owned by the OIDC subject used when publishing. Only the original owner can publish new versions of the same skill name. Ownership is based on the immutable OIDC subject, not email, so it survives email address changes.

## Next steps

- [Configuration](/getting-started/configuration/) - set a non-default server URL
- [Exploring skills](/getting-started/exploring/) - verify your skill appears in the registry
