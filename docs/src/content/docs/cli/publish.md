---
title: "publish"
---

Upload a skill directory to the registry. Requires authentication unless the server is running in dev mode.

## Synopsis

```
skillsctl publish --dir PATH --version VERSION \
  [--name NAME] [--description DESC] [--tag TAG ...] [--changelog TEXT] \
  [--include-hidden]
```

## Flags

### Required

| Flag | Description |
|------|-------------|
| `--version VERSION` | Semantic version string, e.g. `1.0.0`. |
| `--dir PATH` | Path to the skill directory to upload. Must contain `SKILL.md` at its root, with [frontmatter](/concepts/writing-skills/#basic-structure). The directory is packaged into a deterministic tar.gz before upload. |

### Optional

| Flag | Description |
|------|-------------|
| `--name NAME` | Skill name. Defaults to the `name` in the SKILL.md frontmatter, which it must match. Use lowercase letters, numbers, and hyphens. |
| `--description DESC` | Description shown in `explore`. Defaults to the `description` in the SKILL.md frontmatter. A different value prints a warning, because agents read the frontmatter. |
| `--tag TAG` | Tag to apply to the skill. Can be repeated to add multiple tags. |
| `--changelog TEXT` | Release notes for this version. |
| `--include-hidden` | Also package files and directories whose name starts with a dot. |

## Which files are published

Everything in the directory is packaged except files and directories whose name starts with a dot, such as `.env` and `.git`. Before uploading, `publish` lists the files it packaged and the ones it skipped. Check the list for secrets: anyone who can read the registry can download them, and a published version cannot be changed.

If your skill needs a hidden file, pass `--include-hidden`. It includes all of them.

skillsctl 0.3.1 and earlier package hidden files without listing them.

## Examples

Publish a new skill:

```bash
skillsctl publish --dir ./git-conventional --version 1.0.0
```

```
Published git-conventional@1.0.0 (sha256:...)
```

Publish with tags and a changelog:

```bash
skillsctl publish \
  --dir ./git-conventional \
  --version 1.1.0 \
  --tag git \
  --tag commits \
  --changelog "Add breaking change detection"
```

```
Published git-conventional@1.1.0 (sha256:...)
```

## Version immutability

Once a version is published, it cannot be overwritten. Publishing `git-conventional@1.0.0` a second time returns an error. Increment the version number to publish an update.

To take back a version, use [`unpublish`](/cli/unpublish/). Its version number stays taken.

## Authentication

On servers with OIDC configured, you must be logged in before publishing. Run `skillsctl auth login` first. Ownership of a skill is tied to your OIDC subject (not your email), so the same account must be used for all versions of a skill.

## Common errors

**Error: already exists: version X of NAME**
That version has already been published, or was [unpublished](/cli/unpublish/). Choose a new version number.

**Error: already exists: NAME@X, and Y is the same version**
A leading `v` and anything after a `+` [don't make a different version](/concepts/versioning/#semver-is-required). Choose a new version number.

**Error: missing SKILL.md at root of directory**
The directory passed to `--dir` must contain a `SKILL.md` file at its top level.

**Error: SKILL.md must start with YAML frontmatter between '---' lines**
The skill has no frontmatter. Add a block with `name` and `description` at the top of `SKILL.md`.

**Error: SKILL.md frontmatter name "X" must match the published name "Y"**
Drop `--name`, or change the frontmatter `name`.

**Error: too many files** or **too many directories**
The skill has more files, or more directories, than the server's `MaxFiles` limit (default 100).

**Error: tarball packed size X exceeds limit Y**
The tar.gz exceeds the server's `MaxPackedBytes` limit (default 5 MB). Remove large files or split the skill into multiple skills.

**Error: backslash in path**
Rename the file. Windows treats a backslash as a path separator.

**Error: archive is too large when unpacked**
The unpacked archive, including its headers, is larger than the server's limits allow.

**Error: file too large**
An individual file in the directory exceeds the server's `MaxFileBytes` limit (default 1 MB).

**Error: unauthenticated**
The server requires a valid token. Run `skillsctl auth login` and try again.

**Error: permission denied: skill owned by another user**
A different account published earlier versions of this skill. You cannot publish new versions for a skill you do not own.
