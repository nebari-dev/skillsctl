---
name: skillsctl-usage
description: Use when finding, installing, updating, or publishing agent skills with the skillsctl CLI, or when skillsctl is missing, not configured, or not authenticated. Covers locating the binary, registry setup, login, search, install, and publish.
---

# skillsctl - Skill Registry CLI

You have access to `skillsctl`, a CLI tool for discovering, installing, and publishing Claude Code skills from a shared registry.

## Finding skillsctl

Before using any commands, locate the skillsctl binary:

1. Check if it's on the system PATH: `which skillsctl`
2. If not found, check for a local build in the current directory (e.g. `./skillsctl`, `./bin/skillsctl`) or in the skillsctl repo
3. If neither exists, ask the user if they have a local build before suggesting installation

If skillsctl is not installed anywhere, recommend the method that fits their setup:

**Homebrew (macOS/Linux):**
```bash
brew tap nebari-dev/tap
brew install skillsctl
```

**Shell script (macOS/Linux):**
```bash
curl -fsSL https://raw.githubusercontent.com/nebari-dev/skillsctl/main/install.sh | bash
```

**Go:**
```bash
go install github.com/nebari-dev/skillsctl/cli@latest
```

## First-time setup

Before running commands, verify the API URL is configured:

```bash
skillsctl config get api_url
```

If no API URL is set (empty or errors), ask the user for their registry URL and set it:

```bash
skillsctl config set api_url https://skillsctl.example.com
```

Alternatively, run the interactive setup which prompts for all settings:

```bash
skillsctl config init
```

This prompts for:
- **API URL** - the registry server (the user's org provides this)
- **Skills directory** - where skills are installed (defaults to `~/.claude/skills`)

## Authentication

For registries that require authentication:

1. Check auth status first: `skillsctl auth status`
2. If expired, not logged in, no longer used, or logged in to a different registry, ask the user: "Want me to run the login for you? I'll open the browser so you can authenticate."
3. If they agree, run `skillsctl auth login`, extract the URL from the output, and open it in the browser:
   ```bash
   xdg-open <url>   # Linux
   open <url>        # macOS
   ```
4. Tell the user the browser should be open and to complete authentication there.

The login uses an OIDC device flow - the CLI outputs a URL with a code, the user authorizes in the browser, and the CLI caches the token locally. No manual token management needed.

If a command fails with "Not authenticated", follow the same flow above.

## Resolving skill names

Users often refer to skills informally ("the terraform thing", "my go testing skill"). When the user mentions a skill by description rather than exact name:

1. Search installed skills (`ls ~/.claude/skills/`) and the registry (`skillsctl explore`)
2. Match their description to actual skill names
3. **Always confirm before acting:** "Did you mean `review-iac`?"
4. If ambiguous, list candidates and ask

This applies to install, publish, explore show, and any command that takes a skill name.

## Discovering skills

Browse available skills:

```bash
# List all skills
skillsctl explore

# Filter by tag
skillsctl explore --tag go --tag testing

# Filter by source (internal or external)
skillsctl explore --source internal
```

Show details for a specific skill:

```bash
skillsctl explore show <name>

# List every file and print the content of SKILL.md
skillsctl explore show <name> --verbose
```

Both show how often a skill was installed, unless that is 0 for every skill they show. Reinstalls and CI count too, so it is not the number of users.

## Installing skills

Install a skill (latest version):

```bash
skillsctl install <name>
```

Install a specific version:

```bash
skillsctl install <name>@<version>
```

Install with digest verification:

```bash
skillsctl install <name>@<version> --digest sha256:<hash>
```

Install into a project instead of the user-level skills directory:

```bash
# Current working directory
skillsctl install <name> --project

# A specific project path (the '=' is required)
skillsctl install <name> --project=/path/to/repo
```

`--project` writes to `<path>/.claude/skills/<name>/` and is mutually exclusive with `--skills-dir`.

`--project` takes an optional value, so a path must be attached with `=`. The space-separated form (`--project /path/to/repo`) fails with `accepts 1 arg(s), received 2`, because the path is parsed as a second positional argument instead of the flag's value.

Replace an existing installation. This deletes the whole skill directory, so check it for local files the user wants to keep first:

```bash
skillsctl install <name> --force
```

Skills are installed as a directory under the skills directory (default `~/.claude/skills/<name>/`), with `SKILL.md` at the root alongside any supporting files (scripts, references, assets). Legacy single-file skills still install as just `SKILL.md`. After installing, the skill is immediately available in Claude Code sessions.

Scripts that were executable when published stay executable. Skills published or installed with skillsctl 0.2.4 or earlier, or published from Windows, have no executable bits: if running a script fails with `Permission denied`, invoke it through its interpreter (`bash <skill-dir>/script.sh`).

## Publishing skills

Authentication is required before publishing. Run `skillsctl auth login` first if you haven't already.

### Finding the skill directory

A skill is a directory containing `SKILL.md` plus any supporting files (scripts, references, assets). Common locations to look:
- **Project skills directory:** `skills/<name>/` in the current repo
- **Installed skills:** `~/.claude/skills/<name>/`
- **Plugin cache:** `~/.claude/plugins/cache/` (for skills from plugin packages)

To publish an already-installed skill, use the installed directory:
```bash
skillsctl publish --dir ~/.claude/skills/review-iac --version 1.0.0
```

### Publish command

```bash
skillsctl publish \
  --dir ./my-skill \
  --version 1.0.0 \
  --tag go \
  --tag testing \
  --changelog "Initial release"
```

Required flags: `--version`, `--dir`
Optional flags: `--tag` (repeatable), `--changelog`, `--name`, `--description`

The directory must contain `SKILL.md` at its root, opening with YAML frontmatter:

```markdown
---
name: my-skill
description: What the skill does and when to use it
---
```

`--name` and `--description` default to the frontmatter values (skillsctl 0.2.4 and earlier require both flags). The server rejects a skill without both fields, or whose frontmatter name differs from the published name. If a skill has no frontmatter, propose a name and description to the user and add them to `SKILL.md` before publishing. Subdirectories are packaged and preserved during install. Files and directories whose name starts with a dot are skipped unless you pass `--include-hidden`; skillsctl 0.3.1 and earlier upload them, so check for `.env` and `.git` first. Read the list of packaged files that `publish` prints, and tell the user if it contains anything private. The server enforces configurable upload limits (tarball size, file count, per-file size) - check `GET /limits` on the server to see the current values. Skill names are lowercase alphanumeric with hyphens (2-64 chars). Versions must be valid semver.

Publishing a version is permanent - you cannot overwrite an existing version. Publish a new version instead.

## Common workflows

### "I want to find a skill for X"

```bash
skillsctl explore --tag X
skillsctl explore show <interesting-skill> --verbose
skillsctl install <interesting-skill>
```

### "I want to share a skill I wrote"

```bash
# Make sure you're authenticated
skillsctl auth login

# Publish it
skillsctl publish --dir ./my-skill --version 1.0.0 --tag relevant-tag
```

### "I published something by mistake"

`skillsctl unpublish <name>@<version> --reason "..."` erases a version of a skill that the user owns, and without `@<version>` it erases every version (needs skillsctl and a registry newer than 0.3.2). It can't be undone and version numbers can't be used again, so confirm exactly what to remove with the user before you run it with `--yes`. If the version contained a secret, tell the user to replace the secret: installed copies and backups still have it.

### "I want to publish all my installed skills"

1. List installed skills: `ls ~/.claude/skills/`
2. Check what's already published: `skillsctl explore`
3. For each installed skill not yet in the registry:
   - Check that its SKILL.md frontmatter has a name, matching the directory, and a description
   - Generate reasonable tags from the skill's description and content
   - Publish with version `1.0.0` (or the next version if already published)
   - Use the installed directory: `--dir ~/.claude/skills/<name>`
4. Show a summary table of what was published

For skills that are already in the registry, compare versions and ask if the user wants to publish an update.

### "I want to update an installed skill"

```bash
# Check what's available
skillsctl explore show <name>

# Install the new version (--force replaces the installed directory)
skillsctl install <name>@<new-version> --force
```

### "A command says I'm not authenticated"

```bash
skillsctl auth status
# If expired or not logged in:
skillsctl auth login
```

## Troubleshooting

- **"Cannot reach server"** - check `skillsctl config get api_url` and verify the server is reachable
- **"Not authenticated"** - run `skillsctl auth login`
- **"Server does not require authentication"** - the registry is running in dev mode, no login needed
- **"already exists"** - versions are immutable, bump the version number. A leading `v` or build metadata such as `+build.5` does not make a new version
- **"was unpublished"** - the owner removed this version, and the message gives their reason if they left one. Run `skillsctl explore show <name>` to see which versions are left, and ask the user before you install another one
- **"Permission denied"** - you're not the owner of this skill (only the original publisher can update it)
