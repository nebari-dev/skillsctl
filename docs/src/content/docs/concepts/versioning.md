---
title: "Versioning and ownership"
---

## Versions

### Semver is required

Every skill version must follow semantic versioning: `MAJOR.MINOR.PATCH`. The server rejects versions that don't match this format.

Examples of valid versions: `1.0.0`, `2.3.1`, `0.1.0`, `1.0.0-rc.1`

A leading `v` and build metadata, the part after a `+`, are allowed but don't make a different version. If `1.0.0` exists, the server refuses `v1.0.0` and `1.0.0+build.5` for the same skill. The registry keeps the version as you wrote it, so a skill published as `v1.0.0` is installed with `my-skill@v1.0.0`.

Releases up to 0.3.2 accepted these as separate versions. If a skill already has such a pair, both stay available. Pin the digest to be sure which one you install, or [unpublish](/cli/unpublish/) the one you don't need.

Examples of invalid versions: `1.0`, `latest`, `2024-01-15`

### Versions are immutable

Once a version is published, its content cannot be changed. If you publish `my-skill@1.0.0`, that content is fixed. To update the skill, publish `1.0.1` or `1.1.0`.

Immutability means installs are reproducible. If you pin a version and record its SHA-256 digest, you can verify the content has not changed:

```bash
skillsctl install my-skill@1.0.0 --digest sha256:abc123...
```

### Unpublishing a version

The owner of a skill and admins can [unpublish](/cli/unpublish/) a version, or the whole skill. The registry erases the content and keeps a record: the digest, the changelog, who published it, and who removed it, when and why. The version number can't be used again, so a version you have pinned never changes its content. It either installs as it was, or fails with a message that it was unpublished.

### latest_version tracking

The registry tracks a `latest_version` field for each skill. When a new version is published, `latest_version` is updated only if the new version is semver-greater than the current latest. Publishing an old version (e.g., a backport to `1.x` while `2.0.0` is current) does not change `latest_version`. When the latest version is unpublished, the highest version that is left becomes the latest. A skill with no versions left is not listed, but its name still belongs to its owner.

`skillsctl install my-skill` without a version specifier installs `latest_version`.

### Changelogs

Each version can include a changelog message. Pass it with `--changelog` when publishing:

```bash
skillsctl publish \
  --dir ./my-skill \
  --version 1.1.0 \
  --changelog "add output format instructions, fix typo in section 2"
```

Changelogs are stored with each version and help users decide whether to update.

### Digest verification

Every version has a SHA-256 digest computed from its content. The digest is displayed when you publish:

```
Published my-skill@1.0.0 (sha256:038468518ad8122e13112743f890c7ba96ac5665b71de548eceb23e9ef237805)
```

Pin a version with its digest to detect if the content has been tampered with:

```bash
skillsctl install my-skill@1.0.0 --digest sha256:0384685...
```

If the digest does not match, installation fails.

## Ownership

### Keyed on OIDC subject

Skill ownership is tied to the OIDC subject (`sub` claim) of the user who first published the skill. The subject is an opaque identifier assigned by the OIDC provider - it does not change when the user updates their email or display name.

Using subject instead of email means:
- A user who changes their email retains ownership of their skills
- Ownership is stable across provider-side profile updates
- Two accounts at the same provider always have different subjects

### What ownership enforces

Once a skill is owned by a subject, only that subject can publish new versions of it. Only that subject and admins can unpublish. Other users receive an error if they attempt to publish to a skill name they don't own.

Ownership is established on first publish. There is no separate ownership claim step.

### Transferring ownership

Ownership transfer is not currently supported. Members of `OIDC_ADMIN_GROUP` can unpublish any skill, but they cannot publish to skills they do not own. To take over an unmaintained skill, an operator with database access can update its owner field directly.

## Next steps

- [Auth model](/concepts/auth/) - how OIDC subjects are established
- [Security](/concepts/security/) - how immutability and digests fit into the security model
