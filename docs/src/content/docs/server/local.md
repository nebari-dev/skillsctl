---
title: "Local and Docker"
---

This page covers running the SkillsCtl server on a local machine, either from source or with Docker.

## Running from source

You need Go 1.27.5 or later, or Go 1.21 or later with `GOTOOLCHAIN=auto`. Clone the repository if you haven't already:

```bash
git clone https://github.com/nebari-dev/skillsctl.git
cd skillsctl
```

Start the server:

```bash
DEV_MODE=true go run ./backend/cmd/server
```

Or build and run the binary:

```bash
CGO_ENABLED=0 go build -ldflags="-s -w" -o skillsctl-server ./backend/cmd/server
DEV_MODE=true ./skillsctl-server
```

Expected startup output:

```
2026/03/18 10:00:00 WARNING: running in dev mode with authentication disabled
2026/03/18 10:00:00 seed: seeded skillsctl-usage@0.0.0
2026/03/18 10:00:00 starting server on 127.0.0.1:8080 (db: sqlite skillsctl.db)
```

The server listens on `127.0.0.1:8080` and creates `skillsctl.db` in the current directory.

Verify it is running:

```bash
curl localhost:8080/healthz
```

Expected response: `ok`

## Dev mode

The examples on this page set `DEV_MODE=true`, which runs the server without OIDC. Without it, the server exits unless `OIDC_ISSUER_URL` and `OIDC_CLIENT_ID` are set. In dev mode:

- Authentication is disabled - all requests are accepted
- A default user identity is injected so ownership tracking works
- No credentials are needed to publish or install skills
- The server only listens on `127.0.0.1`, except in the [container image](#running-with-docker). Set `LISTEN_HOST=0.0.0.0` to let other machines connect. Anyone who can reach the server can then publish skills.

Dev mode is useful for local development and evaluation. Do not run dev mode in production.

## Configuring the port and database path

Set environment variables before starting:

```bash
DEV_MODE=true PORT=9090 DB_PATH=/var/data/skillsctl.db go run ./backend/cmd/server
```

Or export them:

```bash
export DEV_MODE=true
export PORT=9090
export DB_PATH=/var/data/skillsctl.db
go run ./backend/cmd/server
```

See [Configuration reference](/server/configuration/) for all available variables.

## Running with Docker

Pull the image:

```bash
docker pull ghcr.io/nebari-dev/skillsctl-backend:latest
```

Run with a local volume for the database:

```bash
docker run -d \
  --name SkillsCtl \
  -p 127.0.0.1:8080:8080 \
  -v skillsctl-data:/data \
  -e DB_PATH=/data/skillsctl.db \
  -e DEV_MODE=true \
  ghcr.io/nebari-dev/skillsctl-backend:latest
```

The container accepts connections from everywhere, so the example publishes the port on `127.0.0.1` only. Keep that while you use dev mode.

The container runs as UID 65534 (non-root). Mount the volume at a path writable by that user, or pre-create the directory with appropriate permissions.

Verify:

```bash
curl localhost:8080/healthz
```

## Running with Docker Compose

A minimal `docker-compose.yml` for local use:

```yaml
services:
  skillsctl:
    image: ghcr.io/nebari-dev/skillsctl-backend:latest
    ports:
      - "127.0.0.1:8080:8080"
    volumes:
      - skillsctl-data:/data
    environment:
      DB_PATH: /data/skillsctl.db
      DEV_MODE: "true"

volumes:
  skillsctl-data:
```

Start it:

```bash
docker compose up -d
```

## Connecting the CLI

Once the server is running, configure the CLI to point at it:

```bash
skillsctl config init
```

Accept the default `http://localhost:8080` when prompted. If the server is on a different host or port, enter that URL instead.

## Next steps

- [Kubernetes deployment](/server/kubernetes/) - Helm chart for production clusters
- [Configuration reference](/server/configuration/) - all environment variables
