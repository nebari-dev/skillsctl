---
title: "explore"
---

Browse skills available in the registry. With no arguments, lists all skills. Use `explore show` to see details about a specific skill.

## Synopsis

```
skillsctl explore [--tag TAG] [--source all|internal|external]
skillsctl explore show NAME [--verbose]
```

## Subcommands

| Subcommand | Description |
|------------|-------------|
| `show NAME` | Show details for a named skill |

## Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--tag TAG` | | Filter by tag. Repeat it to list skills that have any of the tags. |
| `--source VALUE` | `all` | Filter by source: `all`, `internal`, or `external`. |
| `--verbose` | `false` | (show only) List the files in the skill and print the content of `SKILL.md`. |

## Examples

List all skills:

```bash
skillsctl explore
```

```
SOURCE    NAME               OWNER              TAGS         VERSION  INSTALLS
internal  git-conventional   alice@example.com  git,commits  1.2.0    42
internal  python-docstrings  bob@example.com    python,docs  0.4.1    7
external  k8s-yaml-lint      carol@example.com  kubernetes   0.1.0    3
```

Filter by tag:

```bash
skillsctl explore --tag git
```

```
SOURCE    NAME              OWNER              TAGS         VERSION  INSTALLS
internal  git-conventional  alice@example.com  git,commits  1.2.0    42
```

Filter by source:

```bash
skillsctl explore --source external
```

```
SOURCE    NAME           OWNER              TAGS        VERSION  INSTALLS
external  k8s-yaml-lint  carol@example.com  kubernetes  0.1.0    3
```

Show details for a skill:

```bash
skillsctl explore show git-conventional
```

```
Name:        git-conventional
Description: Enforce conventional commit messages
Owner:       alice@example.com
Tags:        git, commits
Version:     1.2.0
Installs:    42
Source:      internal

Versions:
  1.2.0  sha256:f05765711ce05e1f8d1cc8e94b8e09d97a7e35a09c69dc2375dd0b11618d156d
  1.1.0  sha256:ea5e4da3312179cf8d09c230c786864f062e0c5c2a9ae4ede4c4abd1faaf3883
  1.0.0  sha256:b36bef8e7c70b802f86e40b0909b703c64d44368d1c3cd7579fce75e894a559b
```

Show details including the full skill content:

```bash
skillsctl explore show git-conventional --verbose
```

The output adds the version and digest it shows, the files in the skill, and a `--- Content ---` section with the content of `SKILL.md`. Other files are only listed. To read them, install the skill into an empty directory with `--skills-dir`.

The CLI prints control characters, and characters that hide or reorder text, as escapes such as `\x1b` and `\u202e`. Some scripts and emoji use such characters too. If you see escapes you do not expect in a skill, find out why they are there before you install it.

## Common errors

**No skills found.**
The registry is empty, or no skills match the given filters. Try `skillsctl explore` without filters to confirm connectivity.

**Error: failed to connect to registry: ...**
The CLI cannot reach the server. Check `skillsctl config get api_url` and verify the server is running.

## Install counts

`INSTALLS` is how many times a skill was downloaded, over all its versions. Reinstalls and automated installs count too, so it is not the number of people who use the skill. The registry doesn't record who installed what.

Reading a skill with `explore show --verbose` doesn't count, but CLI releases up to 0.3.2 can't tell the registry that they only read it, so theirs does.

Counts start at 0 when the server is upgraded from 0.3.2 or older, which didn't count. The CLI shows them once a skill in the list has been installed.
