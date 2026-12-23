---
title: "Quick start"
---

This guide walks you through running a local SkillsCtl registry server and connecting the CLI to it. The whole process takes about five minutes.

## Prerequisites

- Go 1.27.5 or later, or Go 1.21 or later with `GOTOOLCHAIN=auto` (to run the server from source)
- SkillsCtl CLI [installed](/getting-started/installation/)

## Start a local server

Clone the repository if you haven't already:

```bash
git clone https://github.com/nebari-dev/skillsctl.git
cd skillsctl
```

Start the server:

```bash
DEV_MODE=true go run ./backend/cmd/server
```

You should see output like:

```
2026/03/18 10:00:00 WARNING: running in dev mode with authentication disabled
2026/03/18 10:00:00 seed: seeded skillsctl-usage@0.0.0
2026/03/18 10:00:00 starting server on 127.0.0.1:8080 (db: sqlite skillsctl.db)
```

The server listens on `127.0.0.1:8080`. Leave this terminal open.

## Verify the server is running

In a new terminal, hit the health endpoint:

```bash
curl localhost:8080/healthz
```

Expected response:

```
ok
```

## Configure the CLI

Run the interactive setup:

```bash
skillsctl config init
```

The prompts ask for a server URL and skills directory. Accept the defaults by pressing Enter:

```
No configuration found. Let's set up skillsctl.

API URL [http://localhost:8080]:
Skills directory [/home/you/.claude/skills]:

Config saved to /home/you/.config/skillsctl/config.yaml
```

Verify the configuration was saved:

```bash
skillsctl config list
```

```
api_url: http://localhost:8080
```

## Test the connection

List available skills:

```bash
skillsctl explore
```

```
SOURCE    NAME             OWNER        TAGS                 VERSION
internal  skillsctl-usage  system:seed  cli,getting-started  0.0.0
```

The server seeds the `skillsctl-usage` skill on startup. You're connected and ready to publish your first skill.

## Dev mode note

`DEV_MODE=true` runs the server without OIDC. The server refuses to start if neither `DEV_MODE=true` nor OIDC is configured. In dev mode:

- Authentication is disabled - no login required
- All API operations are allowed without credentials
- A default user identity is injected automatically for ownership tracking

Dev mode is useful for local development and evaluation. For production deployments, configure OIDC. See the [server documentation](/server/) for details.

## Next steps

- [Explore skills](/getting-started/exploring/) - browse a registry with existing skills
- [Publish a skill](/getting-started/publishing/) - add your first skill to the local registry
- [Configuration](/getting-started/configuration/) - set options like a production server URL
