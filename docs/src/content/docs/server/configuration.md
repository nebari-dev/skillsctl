---
title: "Configuration reference"
---

The SkillsCtl server is configured entirely through environment variables. There is no configuration file.

## Environment variables

### Server

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `8080` | TCP port the server listens on |
| `LISTEN_HOST` | all interfaces, or `127.0.0.1` in dev mode | Address the server listens on. Write IPv6 addresses without brackets. The container image sets it to `0.0.0.0`. |
| `HEALTH_PORT` | none | Port on `127.0.0.1` that `skillsctl-server healthcheck` uses. It keeps answering when all connections on `PORT` are in use. The Helm chart sets it. |
| `MAX_CONNECTIONS` | `512` | Number of connections that can be open at once on `PORT`. Others wait. `0` removes the limit. |
| `DB_PATH` | `./skillsctl.db` | Path to the SQLite database file. Not used when `SKILLSCTL_DB_URL` is set. |
| `DEV_MODE` | `false` | Set to "true" to run without authentication. Required when OIDC is not configured. |
| `APP_VERSION` | `0.0.0` | Application version, used for seeding default skills. |

Migrations run on startup. The SQLite database file is created if it does not exist.

### PostgreSQL

The server uses SQLite unless you give it a PostgreSQL connection string. PostgreSQL lets you run several servers against one database. It is tested with PostgreSQL 17.

| Variable | Default | Description |
|----------|---------|-------------|
| `SKILLSCTL_DB_URL` | none | Connection string, such as `postgres://user:password@host:5432/dbname?sslmode=verify-full`. |
| `SKILLSCTL_DB_SCHEMA` | the connection's current schema, usually `public` | Schema that holds all tables. Created if it does not exist and the role is allowed to create schemas. |
| `SKILLSCTL_DB_TABLE_PREFIX` | none | Prefix for every table and index name, such as `skillsctl_`. Lets several applications share a schema. |

Schema names and prefixes can contain lowercase letters, digits and underscores, and cannot start with a digit. A schema name cannot be a reserved SQL key word such as `user`. A prefix can be up to 32 characters long. The server refuses to start if you set either one without `SKILLSCTL_DB_URL`.

The database must already exist. The role needs permission to create tables in the schema, because the server runs its own migrations. Servers that start at the same time wait for each other to finish migrating.

Set the schema and prefix before the first start. If you change them later, the server creates new, empty tables and leaves the old ones in place.

Use `sslmode=verify-full` in production. The PostgreSQL default, `prefer`, does not check the server's certificate and falls back to an unencrypted connection. If you use a connection pooler such as PgBouncer, run it in session mode, because migrations take a session-level lock.

`GET /healthz` reports that the server is running. It does not check the database, so monitor that separately.

Switching an existing server from SQLite to PostgreSQL does not copy its skills. They have to be published again.

### Upload limits

| Variable | Default | Description |
|----------|---------|-------------|
| `LIMITS_MAX_PACKED_BYTES` | `5242880` (5 MB) | Maximum size of the tar.gz uploaded by `skillsctl publish`. |
| `LIMITS_MAX_TOTAL_BYTES` | `20971520` (20 MB) | Maximum total uncompressed size of all files in a skill package. |
| `LIMITS_MAX_FILES` | `100` | Maximum number of files in a skill package. The number of directories has the same limit. |
| `LIMITS_MAX_FILE_BYTES` | `1048576` (1 MB) | Maximum size of any single file in a skill package. |

A skill uploaded as a single `SKILL.md` must fit in `LIMITS_MAX_FILE_BYTES`. The server also rejects any request that is too large to hold a valid upload. Setting `LIMITS_MAX_PACKED_BYTES` or `LIMITS_MAX_FILE_BYTES` to `0` removes that protection.

The CLI has its own ceilings, and applies them when a server sets a higher limit or none: 50 MiB packed, 200 MiB in total, 1000 files, and 50 MiB for a single file. Skills above them cannot be published or installed with the CLI.

The server re-validates every uploaded tarball against these limits and rejects packages that exceed them. It also rejects tarballs that are missing `SKILL.md` at the root, contain symlinks or hardlinks, use absolute paths, have a backslash in a path, or include path components that traverse parent directories.

The current limits are published at `GET /limits` as JSON:

```json
{
  "MaxPackedBytes": 5242880,
  "MaxTotalBytes": 20971520,
  "MaxFiles": 100,
  "MaxFileBytes": 1048576
}
```

This endpoint is unauthenticated and is used by the CLI to surface human-readable errors before uploading.

## Connection limit

The server keeps at most `MAX_CONNECTIONS` connections open, so that clients without a valid token cannot use up its memory. Further connections wait until one closes. An idle connection counts for up to two minutes after its last request. A connection that the server has closed counts until the client has received the whole response, for up to 30 seconds.

Somebody can still open that many connections and keep other users out. If untrusted clients can reach the registry, put a proxy or ingress in front of it that limits connections and requests per client, and that reads the complete request headers before it connects to the server.

## Request header size

The server accepts about 32 KB of request headers in total and answers larger requests with `431 Request Header Fields Too Large`. The login token is sent in a header. If you see this error, the token is probably very large, for example because it lists hundreds of groups. Configure your OIDC provider to include fewer.

## GET /status

Reports the release this binary was built from and what the startup seed did:

```json
{
  "buildVersion": "0.2.3",
  "seed": {
    "version": "0.2.3",
    "skills": [
      {"name": "skillsctl-usage", "version": "0.2.3", "outcome": "seeded"}
    ]
  }
}
```

`outcome` is one of:

| Outcome | Meaning |
|---------|---------|
| `seeded` | This run published the version. |
| `already-present` | The version existed, so nothing was written. Whatever content is in the registry was published by whichever binary got there first, not necessarily this one. |
| `not-owner` | Another publisher owns the skill, so the embedded copy can no longer update it. |

When the binary's stamped version disagrees with `APP_VERSION`, seeding is declined and `seed.declined` carries the reason instead of a version. That happens when a pod from an older image reads a configmap a newer release already updated; publishing under that version would make it permanently wrong, because versions are immutable.

Use this endpoint after a deploy to confirm the release actually republished its embedded skills. This endpoint is unauthenticated.

### OIDC

| Variable | Required | Description |
|----------|----------|-------------|
| `OIDC_ISSUER_URL` | No | OIDC issuer URL. If unset, `DEV_MODE=true` is required and auth is disabled. |
| `OIDC_CLIENT_ID` | No | OIDC client ID. Returned to the CLI via `/auth/config` so the CLI can self-configure. |
| `OIDC_ADMIN_GROUP` | No | Admin group name, matched against the JWT `groups` claim (or `OIDC_GROUPS_CLAIM`). Not used by any operation yet. |
| `OIDC_GROUPS_CLAIM` | No | JWT claim name containing group membership. Default: `groups`. |
| `OIDC_DEVICE_CLIENT_ID` | No | Public client ID for CLI device flow. Returned to CLI via /auth/config. |

## Dev mode

When `DEV_MODE` is set to `true`, the server starts without authentication. If `OIDC_ISSUER_URL` is not set and `DEV_MODE` is not `true`, the server exits with an error.

- All requests are accepted without credentials
- A default identity is injected for ownership tracking
- The server only listens on `127.0.0.1`, unless `LISTEN_HOST` is set. The container image sets it to `0.0.0.0`, because nothing could reach the container otherwise.
- The `/auth/config` endpoint returns empty OIDC settings

Dev mode is intended for local development only. Do not run it in production.

## OIDC setup

To enable authentication, set at minimum `OIDC_ISSUER_URL` and `OIDC_CLIENT_ID`. The server fetches the JWKS from the issuer's discovery endpoint (`{OIDC_ISSUER_URL}/.well-known/openid-configuration`) and validates token signatures on each request.

Example with Keycloak:

```bash
export OIDC_ISSUER_URL=https://keycloak.example.com/realms/myrealm
export OIDC_CLIENT_ID=skillsctl
export OIDC_ADMIN_GROUP=platform-admins
```

Example with Auth0:

```bash
export OIDC_ISSUER_URL=https://your-tenant.auth0.com/
export OIDC_CLIENT_ID=your-client-id
export OIDC_ADMIN_GROUP=skillsctl-admins
export OIDC_GROUPS_CLAIM=https://your-tenant.auth0.com/groups
```

Auth0 uses namespaced custom claims. Set `OIDC_GROUPS_CLAIM` to the full claim name you configured.

### Admin access

The server has no admin operations yet. `OIDC_ADMIN_GROUP` (default: `skillsctl-admins`) and `OIDC_GROUPS_CLAIM` are read at startup, but membership in the group grants nothing beyond what any authenticated user can do.

### What the CLI needs

The CLI discovers OIDC settings from the server automatically by calling `GET /auth/config`. The response includes `OIDC_ISSUER_URL` and `OIDC_CLIENT_ID`. The CLI uses these to initiate the device flow without any manual configuration. Users just run `skillsctl auth login`.

## SQLite settings

When it uses SQLite, the server configures it with these pragmas on every connection:

- `WAL` journal mode - allows concurrent reads during writes. WAL does not work over network filesystems, so run a single server on storage local to its node
- `busy_timeout=5000` - retries for up to 5 seconds before returning a busy error
- `foreign_keys=ON` - enforces referential integrity

These settings are not configurable. The busy timeout of 5 seconds is appropriate for the expected write rate of a skill registry (publishing is infrequent).

## Database size

Skill content is stored in the database, in the `skill_versions` table. At 10KB average content size, 1Gi of disk holds approximately 50,000 skill versions. The PVC default of 1Gi is sufficient for most deployments; increase `persistence.size` in the Helm values if needed.

## Kubernetes (Helm)

When deploying with Helm, set OIDC values through the chart's `oidc` values block. The chart maps these to the corresponding environment variables in the pod spec. See [Kubernetes deployment](/server/kubernetes/) for the full values reference.
