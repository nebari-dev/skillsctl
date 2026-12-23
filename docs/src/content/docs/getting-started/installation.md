---
title: "Installation"
---

SkillsCtl is distributed as a single static binary. Choose the method that fits your environment.

## Homebrew (recommended for macOS and Linux)

Homebrew is the recommended install method for macOS and Linux users. It handles upgrades cleanly and integrates with your system PATH.

```bash
brew tap nebari-dev/tap
brew install skillsctl
```

To upgrade later:

```bash
brew upgrade skillsctl
```

## curl installer

For Linux and macOS systems without Homebrew, use the install script to download the latest release:

```bash
curl -fsSL https://raw.githubusercontent.com/nebari-dev/skillsctl/main/install.sh | bash
```

The script installs the binary to `/usr/local/bin/skillsctl` by default. Set `INSTALL_DIR` to override:

```bash
curl -fsSL https://raw.githubusercontent.com/nebari-dev/skillsctl/main/install.sh | INSTALL_DIR=$HOME/.local/bin bash
```

Set `SKILLSCTL_VERSION` to install a specific release instead of the latest:

```bash
curl -fsSL https://raw.githubusercontent.com/nebari-dev/skillsctl/main/install.sh | SKILLSCTL_VERSION=0.2.4 bash
```

The script checks the archive against the release's `checksums.txt` and stops if it cannot. That detects a damaged download. To check who built a release, see [Verify a release](#verify-a-release).

## go install

If you have Go 1.21 or later installed, you can install directly from source. Building needs Go 1.27.5, which older versions download by themselves. If yours reports `GOTOOLCHAIN=local`, as Go from Linux distributions and Docker images often does, run the command with `GOTOOLCHAIN=auto`:

```bash
go install github.com/nebari-dev/skillsctl/cli@latest
```

The binary is placed in `$(go env GOPATH)/bin/skillsctl`. Make sure that directory is in your `PATH`.

## Build from source

Clone the repository and build manually:

```bash
git clone https://github.com/nebari-dev/skillsctl.git
cd skillsctl
CGO_ENABLED=0 go build -o skillsctl ./cli
```

Move the binary somewhere on your `PATH`:

```bash
mv skillsctl /usr/local/bin/
```

## Verify the installation

After installing, confirm the binary is reachable and check the version:

```bash
skillsctl --version
```

Expected output (the version number will match whatever release you installed):

```
skillsctl version 0.1.7
```

## Verify a release

Releases after 0.2.4 carry build provenance attestations, which show that this repository's release workflow built an artifact, and from which tag. With the [GitHub CLI](https://cli.github.com/) installed and logged in, download an archive from the [releases page](https://github.com/nebari-dev/skillsctl/releases) and run:

```bash
gh attestation verify skillsctl_<version>_linux_amd64.tar.gz \
  --repo nebari-dev/skillsctl \
  --signer-workflow nebari-dev/skillsctl/.github/workflows/release.yml \
  --source-ref refs/tags/v<version>
```

The server image can be checked the same way:

```bash
gh attestation verify oci://ghcr.io/nebari-dev/skillsctl-backend:<version> \
  --repo nebari-dev/skillsctl \
  --signer-workflow nebari-dev/skillsctl/.github/workflows/release.yml \
  --source-ref refs/tags/v<version>
```

## Shell completion

skillsctl supports shell completion for bash, zsh, fish, and PowerShell. Generate and install the completion script for your shell:

```bash
# bash
skillsctl completion bash > /etc/bash_completion.d/skillsctl

# zsh (add to ~/.zshrc or a file sourced by it)
skillsctl completion zsh > "${fpath[1]}/_skillsctl"

# fish
skillsctl completion fish > ~/.config/fish/completions/skillsctl.fish
```

## Next steps

- [Quick start](/getting-started/quickstart/) - run a local registry server
- [Configuration](/getting-started/configuration/) - point the CLI at your registry
