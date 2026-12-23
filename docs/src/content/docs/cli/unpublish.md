---
title: "unpublish"
---

Remove a version of your skill from the registry. Only the owner of the skill can do this. Requires authentication unless the server is running in dev mode, and a server that is newer than 0.3.2.

## Synopsis

```
skillsctl unpublish NAME@VERSION [--reason TEXT] [--yes]
```

## Flags

| Flag | Description |
|------|-------------|
| `--reason TEXT` | Why you are removing the version, up to 500 characters. Everyone who can read the registry sees it. |
| `--yes` | Don't ask for confirmation. Required in scripts, where the input is not a terminal. |

## Example

```bash
skillsctl unpublish git-conventional@1.1.0 --reason "contained a key"
```

```
Unpublish git-conventional@1.1.0? This can't be undone. [y/N] y
Unpublished git-conventional@1.1.0.
Installed copies and database backups still have the content. If it contained a secret, replace the secret.
```

Installing the version now fails:

```
Error: git-conventional@1.1.0 was unpublished: contained a key
```

`skillsctl explore show git-conventional` lists it under `Unpublished`, with who removed it, when and why.

## What is removed

The registry erases the content of the version. This can't be undone, and the version number can't be used again. Publish a new version number instead.

These stay:

- The record of the version: its number, digest, changelog and publisher. The description and tags of the skill stay too. If you put a secret in one of these, unpublishing doesn't remove it.
- Copies that people have installed.
- Backups of the registry's database.
- On PostgreSQL, the old content can stay in the database's files until PostgreSQL reuses the space. On SQLite, the server overwrites it. If that fails, the server logs that the content remains, and tries again the next time it starts or a version is unpublished.

The first time a version is unpublished on SQLite, the server rewrites the whole database, because releases up to 0.3.2 left stray copies in it. Other requests wait until that is done. It needs free space next to the database, up to twice the size of the database.

If the version contained a secret, replace the secret. Someone may have installed the version before you removed it.

## Common errors

**Error: permission denied. You are not the owner of this skill**
Log in with the account that first published the skill.

**Error: NAME@VERSION was unpublished**
The version is already gone. The first reason is kept.

**Error: this registry does not support unpublishing**
The server is 0.3.2 or older.

**Error: cannot ask for confirmation, because the input is not a terminal**
Pass `--yes`.
