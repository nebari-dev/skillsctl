# Security policy

## Supported versions

Security fixes are made on `main` and shipped in the next release. Only the [latest release](https://github.com/nebari-dev/skillsctl/releases/latest) receives fixes.

## Reporting a vulnerability

Please do not report security vulnerabilities through public GitHub issues, pull requests, or discussions.

Report them privately through GitHub: [open a new advisory](https://github.com/nebari-dev/skillsctl/security/advisories/new). Only the maintainers can see the report.

Please include:

- The version (`skillsctl --version`, or `GET /status` on the server)
- The affected component (CLI, server, Helm chart, or install script)
- Steps to reproduce, or a proof of concept
- What an attacker would need, and what they would gain

Please give us a reasonable chance to release a fix before disclosing the issue publicly.

## Scope

In scope: the CLI, the registry server, the Helm chart, `install.sh`, and published release artifacts.

Malicious instructions inside a skill that someone published to a registry are a known limitation, described in the [security documentation](https://packs.nebari.dev/skillsctl/concepts/security/). Report those to whoever runs that registry.
