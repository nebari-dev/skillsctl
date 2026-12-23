#!/bin/sh
set -e

REPO="nebari-dev/skillsctl"
if [ -n "${INSTALL_DIR:-}" ]; then
  FALLBACK_DIR="$INSTALL_DIR" # asked for this directory, so use no other
else
  INSTALL_DIR="/usr/local/bin"
  FALLBACK_DIR="$HOME/.local/bin"
fi

# Detect OS
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$OS" in
  linux) OS="linux" ;;
  darwin) OS="darwin" ;;
  mingw*|msys*|cygwin*)
    echo "Windows detected. Download from https://github.com/$REPO/releases"
    echo "Or run: go install github.com/$REPO/cli@latest"
    exit 1
    ;;
  *)
    echo "Unsupported OS: $OS"
    exit 1
    ;;
esac

# Detect arch
ARCH=$(uname -m)
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *)
    echo "Unsupported architecture: $ARCH"
    exit 1
    ;;
esac

# Use the requested version, or look up the latest
VERSION="${SKILLSCTL_VERSION:-}"
if [ -z "$VERSION" ]; then
  echo "Fetching latest release..."
  VERSION=$(curl -fsSL "https://api.github.com/repos/$REPO/releases/latest" | grep '"tag_name"' | sed -E 's/.*"([^"]+)".*/\1/')
fi
if [ -z "$VERSION" ]; then
  echo "Failed to fetch latest version. Check https://github.com/$REPO/releases"
  echo "or set SKILLSCTL_VERSION to install a specific one."
  exit 1
fi
VERSION_NUM="${VERSION#v}"
VERSION="v$VERSION_NUM"

echo "Installing skillsctl $VERSION for ${OS}/${ARCH}..."

# Download
ARCHIVE="skillsctl_${VERSION_NUM}_${OS}_${ARCH}.tar.gz"
URL="https://github.com/$REPO/releases/download/${VERSION}/${ARCHIVE}"
CHECKSUMS_URL="https://github.com/$REPO/releases/download/${VERSION}/checksums.txt"

TMPDIR=$(mktemp -d)
trap 'rm -rf "$TMPDIR"' EXIT

curl -fsSL "$URL" -o "$TMPDIR/$ARCHIVE" || {
  echo "Download failed: $URL"
  exit 1
}
curl -fsSL "$CHECKSUMS_URL" -o "$TMPDIR/checksums.txt" || {
  echo "Failed to download checksums"
  exit 1
}

# Verify checksum
EXPECTED=$(awk -v archive="$ARCHIVE" '$2 == archive {print $1}' "$TMPDIR/checksums.txt")
if [ -z "$EXPECTED" ]; then
  echo "Archive not found in checksums file"
  exit 1
fi

if command -v sha256sum > /dev/null 2>&1; then
  ACTUAL=$(sha256sum "$TMPDIR/$ARCHIVE" | awk '{print $1}')
elif command -v shasum > /dev/null 2>&1; then
  ACTUAL=$(shasum -a 256 "$TMPDIR/$ARCHIVE" | awk '{print $1}')
else
  echo "Cannot verify the download: neither sha256sum nor shasum was found. Install one and try again."
  exit 1
fi

if [ "$ACTUAL" != "$EXPECTED" ]; then
  echo "Checksum mismatch!"
  echo "  Expected: $EXPECTED"
  echo "  Got:      $ACTUAL"
  exit 1
fi

# Verify who built the archive. checksums.txt comes from the same place as the
# archive, so it cannot show that.
if [ -n "${SKILLSCTL_SKIP_ATTESTATION:-}" ]; then
  echo "Not checked who built this release: SKILLSCTL_SKIP_ATTESTATION is set."
elif ! gh auth token --hostname github.com > /dev/null 2>&1 ||
  ! gh attestation verify --help 2>&1 | grep -q -e --source-ref; then
  echo "Not checked who built this release. That needs the GitHub CLI (gh) 2.68 or newer, logged in."
elif gh attestation verify "$TMPDIR/$ARCHIVE" --hostname github.com --repo "$REPO" \
  --signer-workflow "$REPO/.github/workflows/release.yml" --source-ref "refs/tags/$VERSION" > "$TMPDIR/gh.log" 2>&1; then
  echo "Verified that the release workflow of $REPO built this archive."
else
  cat "$TMPDIR/gh.log"
  echo "Could not verify who built this archive, so it was not installed."
  echo "If the error above is about your login or network, fix that and try again."
  echo "Releases up to 0.2.4 cannot be verified. To install anyway, set SKILLSCTL_SKIP_ATTESTATION=1."
  exit 1
fi

# Extract
tar -xzf "$TMPDIR/$ARCHIVE" -C "$TMPDIR"

# Install
if [ -w "$INSTALL_DIR" ]; then
  mv "$TMPDIR/skillsctl" "$INSTALL_DIR/skillsctl"
  echo "Installed to $INSTALL_DIR/skillsctl"
else
  mkdir -p "$FALLBACK_DIR"
  mv "$TMPDIR/skillsctl" "$FALLBACK_DIR/skillsctl"
  echo "Installed to $FALLBACK_DIR/skillsctl"
  case ":$PATH:" in
    *":$FALLBACK_DIR:"*) ;;
    *) echo "Add $FALLBACK_DIR to your PATH: export PATH=\"$FALLBACK_DIR:\$PATH\"" ;;
  esac
fi

# Verify
skillsctl --version 2>/dev/null || echo "Install complete. Run 'skillsctl --version' to verify."
