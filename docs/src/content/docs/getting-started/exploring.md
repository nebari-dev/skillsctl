---
title: "Exploring skills"
---

The `skillsctl explore` command lets you browse and search skills in the registry.

## List all skills

```bash
skillsctl explore
```

Output is a table showing key metadata for each skill:

```
SOURCE    NAME               OWNER           TAGS                      VERSION  INSTALLS
internal  code-review        alice@corp.dev  review,quality            1.3.0    31
internal  git-commit         bob@corp.dev    git,workflow              2.0.1    58
internal  sql-optimizer      alice@corp.dev  sql,database,performance  1.0.2    12
internal  openapi-writer     carol@corp.dev  api,docs,openapi          1.1.0    4
internal  test-generator     bob@corp.dev    testing,tdd               0.9.0    19
internal  pr-description     carol@corp.dev  git,github,workflow       1.2.0    27
internal  dockerfile-linter  dave@corp.dev   docker,devops             1.0.0    0
```

Columns:

- **SOURCE** - where the skill came from (`internal` for your registry, `external` for federated)
- **NAME** - skill identifier used with `install` and `explore show`
- **OWNER** - publisher's identity (OIDC subject or email)
- **TAGS** - comma-separated labels for filtering
- **VERSION** - latest published version
- **INSTALLS** - how often the skill was [downloaded](/cli/explore/#install-counts), shown once any skill in the list has been

## Filter by tag

Use `--tag` to narrow results to skills with a specific tag. Repeat the flag to list skills that have any of the tags:

```bash
skillsctl explore --tag git
```

```
SOURCE    NAME            OWNER           TAGS                 VERSION  INSTALLS
internal  git-commit      bob@corp.dev    git,workflow         2.0.1    58
internal  pr-description  carol@corp.dev  git,github,workflow  1.2.0    27
```

```bash
skillsctl explore --tag git --tag workflow
```

```
SOURCE    NAME            OWNER           TAGS                 VERSION  INSTALLS
internal  git-commit      bob@corp.dev    git,workflow         2.0.1    58
internal  pr-description  carol@corp.dev  git,github,workflow  1.2.0    27
```

## View skill details

Use `explore show` to see full metadata for a skill, including its version history:

```bash
skillsctl explore show git-commit
```

```
Name:        git-commit
Description: Helps write clear, conventional commit messages following team standards
Owner:       bob@corp.dev
Tags:        git, workflow
Version:     2.0.1
Installs:    58
Source:      internal

Versions:
  2.0.1  sha256:15b049b0b40831980cb05f8fe95cd4618f985c876410515e2cbd7af3f0bec0cb
  2.0.0  sha256:25512b35cbc10dfd29347bc64a18653e14ae80ad8fb46cb969662148a25431d2
  1.1.0  sha256:ea5e4da3312179cf8d09c230c786864f062e0c5c2a9ae4ede4c4abd1faaf3883
  1.0.0  sha256:b36bef8e7c70b802f86e40b0909b703c64d44368d1c3cd7579fce75e894a559b
```

The digest identifies the exact content of a version. Pass it to [`skillsctl install --digest`](/cli/install/) to refuse anything else.

## View skill content

Add `--verbose` to list the files in the skill and print its `SKILL.md`:

```bash
skillsctl explore show git-commit --verbose
```

```
Name:        git-commit
Description: Helps write clear, conventional commit messages following team standards
Owner:       bob@corp.dev
Tags:        git, workflow
Version:     2.0.1
Installs:    58
Source:      internal

Versions:
  2.0.1  sha256:15b049b0b40831980cb05f8fe95cd4618f985c876410515e2cbd7af3f0bec0cb
  2.0.0  sha256:25512b35cbc10dfd29347bc64a18653e14ae80ad8fb46cb969662148a25431d2
  1.1.0  sha256:ea5e4da3312179cf8d09c230c786864f062e0c5c2a9ae4ede4c4abd1faaf3883
  1.0.0  sha256:b36bef8e7c70b802f86e40b0909b703c64d44368d1c3cd7579fce75e894a559b

Showing git-commit@2.0.1 (sha256:15b049b0b40831980cb05f8fe95cd4618f985c876410515e2cbd7af3f0bec0cb)

Files (2):
  SKILL.md          812 bytes
  scripts/check.sh  240 bytes  executable

--- Content ---
You are helping write a git commit message. Follow conventional commits format:

<type>(<scope>): <subject>

Types: feat, fix, docs, style, refactor, test, chore
...
```

## Next steps

- [Install a skill](/getting-started/installing/) - add a skill to your Claude Code workspace
- [Publish a skill](/getting-started/publishing/) - share your own skills
