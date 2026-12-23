---
title: "Auth model"
---

SkillsCtl uses OIDC for authentication. The server validates tokens; the CLI gets tokens via the RFC 8628 device flow. The CLI discovers OIDC settings from the server automatically - users never configure OIDC on the client side. (The server itself still needs OIDC environment variables; see [Server configuration](/server/configuration/).)

## Server-side validation

The server validates every authenticated request by verifying the JWT signature against the issuer's JWKS. It fetches the JWKS from `{OIDC_ISSUER_URL}/.well-known/openid-configuration` at startup.

Token validation checks:
- Signature (using the issuer's public keys)
- Expiry
- Issuer and audience claims

The server does not maintain sessions. Each request carries the token directly.

## Zero-config CLI discovery

When a user runs `skillsctl auth login`, the CLI first calls `GET /auth/config` on the configured server. This endpoint returns the OIDC issuer URL and client ID. The CLI uses those values to start the device flow - the user does not need to configure OIDC settings manually.

This means you can point the CLI at any SkillsCtl server and authentication just works. The server is the single source of truth for OIDC configuration.

## Device flow (RFC 8628)

The CLI uses the RFC 8628 device authorization flow:

1. The CLI calls the OIDC device authorization endpoint with the client ID
2. The OIDC provider returns a user code and verification URL
3. The CLI prints the URL and code to the terminal
4. The user opens the URL in a browser and enters the code
5. The CLI polls the token endpoint until the user completes authorization
6. The CLI stores the ID token (plus refresh token and refresh metadata, when returned) at `~/.config/skillsctl/credentials.json` with `0600` permissions

Example flow:

```
$ skillsctl auth login

To authorize, open: https://keycloak.example.com/device
Enter code: ABCD-EFGH

Waiting for authorization...
Logged in as alice@example.com
```

The device flow works without a redirect URI, making it suitable for CLI tools where a browser redirect back to `localhost` is not reliable.

## Token storage

Tokens are stored at `~/.config/skillsctl/credentials.json`. The file is written with `0600` permissions (readable only by the owner) inside a `0700` parent directory. The file contains the ID token, its expiry, and - when the OIDC provider returns one - the refresh token plus the token endpoint, revocation endpoint and client ID needed to use and revoke it.

The file also records the registry you logged in to, and the CLI sends the token only to that registry:

- If `--api-url` or `api_url` points somewhere else, the CLI warns you and makes the request without a token. The file holds one login at a time, so run `skillsctl auth login` again to switch registries.
- A registry is identified by its scheme, host and port, not by a path. Do not host a registry next to applications you do not trust on the same host and port.
- If the registry redirects to another host, the command fails instead of following the redirect.
- The registry must use `https`. Plain `http` is accepted only for `localhost` and other loopback addresses.

Credentials saved by v0.3.0 or earlier do not record a registry and are not used. Run `skillsctl auth login` once after upgrading.

## Silent token refresh

When an authenticated command runs and the cached ID token is expired (or within 60 seconds of expiring), the CLI silently exchanges the refresh token for a fresh ID token using the OAuth 2.0 `refresh_token` grant (RFC 6749 §6). The renewed credentials are written back to `credentials.json` before the command proceeds. If the provider rotates the refresh token (Keycloak does by default), the new one is stored; otherwise the existing refresh token is kept.

Only when the refresh itself fails - for example, because the OIDC session timed out or an admin revoked the token - does the CLI fall back to reporting "not authenticated" and asking for a new `skillsctl auth login`. In typical use you should log in once per session lifespan (hours, not minutes), not once per command.

Check token status:

```bash
skillsctl auth status
```

Log out:

```bash
skillsctl auth logout
```

This deletes the credentials file and asks the OIDC provider to [revoke the refresh token](/cli/auth/#logout).

## Ownership and identity

Ownership of skills is keyed on the OIDC subject (`sub` claim), not on email. Subjects are stable across email changes - if a user changes their email in the OIDC provider, they retain ownership of skills they published. Email addresses are displayed for readability but are not used for access control decisions.

## Admin access

Admins can [unpublish](/cli/unpublish/) any skill, including the built-in `skillsctl-usage`. They can't publish to skills they don't own.

A user is an admin if the group in `OIDC_ADMIN_GROUP` (default: `skillsctl-admins`) is in the token claim named by `OIDC_GROUPS_CLAIM` (default: `groups`). The names must match exactly. Keycloak can put the full path of a group in the token, such as `/skillsctl-admins`, and then the setting needs the slash too.

The claim must be a list, and it must be in the ID token of the client that the CLI logs in with: `OIDC_DEVICE_CLIENT_ID`, or `OIDC_CLIENT_ID` if that is not set. The CLI only asks for the scopes `openid email profile`, so configure the provider to add the groups without a separate scope. If the claim is missing, admins get "permission denied".

Set `OIDC_ADMIN_GROUP` to an empty value to have no admins. Up to 0.3.2 the group had no abilities, so check who is in it before you upgrade.

## Dev mode

When the server runs with `DEV_MODE=true` and no `OIDC_ISSUER_URL`, auth is disabled. If neither is set, the server refuses to start. In dev mode, all requests succeed and a default identity is injected. The `/auth/config` endpoint returns empty values. The CLI does not prompt for login when talking to a dev-mode server.

## Next steps

- [Versioning and ownership](/concepts/versioning/) - how OIDC subjects relate to skill ownership
- [Configuration reference](/server/configuration/) - OIDC environment variables
