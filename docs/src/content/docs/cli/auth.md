---
title: "auth"
---

Manage authentication with the registry. Uses the OIDC device authorization flow (RFC 8628).

## Synopsis

```
skillsctl auth login
skillsctl auth status
skillsctl auth logout
```

## Subcommands

| Subcommand | Description |
|------------|-------------|
| `login` | Authenticate and cache credentials |
| `status` | Check current authentication state |
| `logout` | Delete cached credentials and revoke the refresh token |

## login

Fetches OIDC configuration from the server (`GET /auth/config`), then starts a device authorization flow. You are given a URL and a user code to enter in a browser. Once you authorize in the browser, the CLI caches the ID token, the refresh token and the endpoints to use and revoke it at `~/.config/skillsctl/credentials.json`. After the initial login, the CLI silently refreshes the ID token as needed (see [Auth model](/concepts/auth/#silent-token-refresh)), so you typically log in once per session lifespan (hours) rather than once per command.

```bash
skillsctl auth login
```

```
Open this URL in your browser:
  https://auth.example.com/device

Enter code: ABCD-1234

Waiting for authorization...
Logged in as alice@example.com
```

## status

Prints the current authentication state. Exits with code 0 if a cached ID token is present and unexpired, or code 1 if no credentials exist or the ID token has expired.

A login saved by v0.3.0 or earlier also exits with code 0, but the output says that it is no longer used and that you need to log in again.

Note: `status` reports only what's in the credentials file - it does not attempt a silent refresh. A "session expired" result here does not necessarily mean `publish`/`install`/`explore` will fail, because those commands silently refresh before making an API call. Running one of them (or re-running `auth login`) will reconcile the state.

```bash
skillsctl auth status
```

```
Logged in as alice@example.com
Token expires at 2026-04-18 10:00:00 UTC
Registry: https://skillsctl.example.com
```

If not logged in:

```bash
skillsctl auth status
echo $?
```

```
Not logged in.
1
```

## logout

Deletes the credentials file, and asks the OIDC provider to revoke the refresh token so that a copy of it stops working. Commands that require authentication then fail until you log in again.

An ID token that was already issued can't be revoked. A copy of it works until it expires, usually within minutes or hours.

```bash
skillsctl auth logout
```

```
Logged out
```

If the CLI can't confirm that the refresh token is revoked, it prints a warning and still logs you out on this machine. This happens when:

- The provider can't be reached or refuses the request. An administrator can end the session at the provider instead.
- The provider has no revocation endpoint, or has it on another host than the issuer.
- The credentials file is damaged.
- You logged in with 0.3.2 or older, which didn't save the endpoint. If you still need the token revoked, an administrator has to end the session.

If the credentials file can't be deleted, the command fails and you are still logged in.

## Credentials file

Tokens are cached at `~/.config/skillsctl/credentials.json`. Use `--credentials-path PATH` to specify a different location.

## Common errors

**Error: server does not have OIDC configured**
The registry is running in dev mode without authentication. No login is required or possible.

**Error: failed to fetch auth config from server: ...**
The CLI could not reach the server. Check `skillsctl config get api_url`.

**Authorization timed out.**
You did not complete the browser authorization within the allowed window. Run `skillsctl auth login` again.
