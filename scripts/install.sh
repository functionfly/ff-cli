#!/usr/bin/env bash
set -e
umask 077

REPO="functionfly/ff-cli"
OS="$(uname -s)"
ARCH="$(uname -m)"

case "$OS" in
  Linux*)   OS=linux ;;
  Darwin*)  OS=darwin ;;
  MINGW*|MSYS*|CYGWIN*) OS=windows ;;
  *) echo "Unsupported OS: $OS" >&2; exit 1 ;;
esac

case "$ARCH" in
  x86_64)   ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) echo "Unsupported arch: $ARCH" >&2; exit 1 ;;
esac

case "${OS}_${ARCH}" in
  linux_amd64)   EXT="tar.gz" ;;
  linux_arm64)   EXT="tar.gz" ;;
  darwin_amd64)  EXT="tar.gz" ;;
  darwin_arm64)  EXT="tar.gz" ;;
  windows_amd64) EXT="zip" ;;
  *) echo "No asset for ${OS}/${ARCH}" >&2; exit 1 ;;
esac

# Private work directory. The installer used to stage downloads at
# predictable shared /tmp paths (e.g. /tmp/ff_1.2.3_linux_amd64.tar.gz),
# which a local attacker could pre-create as a symlink or swap between the
# checksum check and extraction. A fresh 0700 mktemp directory closes that
# race; the trap removes it on every exit path.
WORKDIR="$(mktemp -d "${TMPDIR:-/tmp}/ff-install.XXXXXX")"
trap 'rm -rf "$WORKDIR"' EXIT INT TERM

fetch() {
  curl -fsSL --proto '=https' --tlsv1.2 "$@"
}

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    echo "No sha256sum or shasum found — cannot verify downloads, refusing to install." >&2
    return 1
  fi
}

if [ -n "$VERSION" ]; then
  # Accept both "1.2.3" and "v1.2.3". The tag always carries the v; the
  # archive name never does. Getting this wrong yields a 404 that reads like
  # "release not found" rather than "you passed the wrong form".
  case "$VERSION" in
    v*) TAG="$VERSION"; VERSION="${TAG#v}" ;;
    *)  TAG="v${VERSION}" ;;
  esac
else
  TAG="$(fetch "https://api.github.com/repos/${REPO}/releases/latest" | grep '"tag_name"' | sed -E 's/.*"tag_name":\s*"([^"]+)".*/\1/')"
  VERSION="${TAG#v}"
fi

if [ -z "$TAG" ] || [ -z "$VERSION" ]; then
  echo "Could not determine the release version. Set VERSION explicitly, e.g. VERSION=1.2.3" >&2
  exit 1
fi

FILENAME="ff_${VERSION}_${OS}_${ARCH}.${EXT}"
URL="https://github.com/${REPO}/releases/download/${TAG}/${FILENAME}"

INSTALL_DIR="${INSTALL_DIR:-/usr/local/bin}"

ARCHIVE="${WORKDIR}/${FILENAME}"
CHECKSUMS="${WORKDIR}/ff_checksums.txt"
SIGNATURE="${WORKDIR}/ff_checksums.txt.sig"
CERT="${WORKDIR}/ff_checksums.txt.pem"

echo "Installing ff-cli ${VERSION} for ${OS}/${ARCH}..."
fetch "$URL" -o "$ARCHIVE"

CHECKSUMS_URL="https://github.com/${REPO}/releases/download/${TAG}/checksums.txt"
SIGNATURE_URL="${CHECKSUMS_URL}.sig"
CERT_URL="${CHECKSUMS_URL}.pem"

# VERIFICATION IS MANDATORY, NOT BEST-EFFORT.
#
# The previous version of this script verified the checksum only IF the
# checksums file could be downloaded and happened to contain the archive
# name; every other path fell through to the install. That made "the
# release was tampered with" and "the release server was unreachable" and
# "the archive was renamed" indistinguishable from success — and all three
# ended with a `sudo mv` of an UNVERIFIED binary onto the user's PATH.
#
# The rules now:
#   1. checksums.txt must download.          -> else: exit 1
#   2. checksums.txt must list this archive. -> else: exit 1
#   3. a sha256 tool must exist.             -> else: exit 1
#   4. the digest must match.                -> else: exit 1
#   5. the checksum file must carry a cosign signature, and that
#      signature must verify.                 -> else: exit 1
#
# Step 5 is what makes the checksum meaningful: an unsigned checksums.txt
# only proves the file did not corrupt in transit, and anyone able to write
# a release asset could write a matching one.
if ! fetch "$CHECKSUMS_URL" -o "$CHECKSUMS"; then
  echo "Could not download checksums.txt from ${CHECKSUMS_URL} — refusing to install an unverified binary." >&2
  exit 1
fi

EXPECTED="$(awk -v f="$FILENAME" '{name=$2; sub(/^\*/, "", name); if (name == f) {print $1; exit}}' "$CHECKSUMS")"
if [ -z "$EXPECTED" ]; then
  echo "checksums.txt does not list ${FILENAME} — refusing to install an unverified binary." >&2
  exit 1
fi

ACTUAL="$(sha256_file "$ARCHIVE")"

if [ "$ACTUAL" != "$EXPECTED" ]; then
  echo "Checksum verification failed: expected $EXPECTED, got $ACTUAL" >&2
  exit 1
fi
echo "Checksum verified"

# Verify the cosign signature over checksums.txt.
#
# The signature binds the checksum list to a keyless OIDC identity issued
# to THIS repository's release workflow. A forged checksums.txt has no
# valid signature, so it fails here even though it passed the digest
# comparison above.
#
# cosign is no longer a user prerequisite. If it is not already on PATH,
# download the pinned cosign release into WORKDIR and verify it against the
# SHA-256 recorded here (from the official cosign v2.4.1 checksums). The
# hardcoded digest keeps the verification chain anchored to this script,
# and the binary is removed with WORKDIR when the install finishes.
COSIGN_VERSION="v2.4.1"
if command -v cosign >/dev/null 2>&1; then
  COSIGN_BIN="$(command -v cosign)"
else
  COSIGN_ASSET="cosign-${OS}-${ARCH}"
  case "${OS}_${ARCH}" in
    linux_amd64)   COSIGN_EXPECTED_SHA="8b24b946dd5809c6bd93de08033bcf6bc0ed7d336b7785787c080f574b89249b" ;;
    linux_arm64)   COSIGN_EXPECTED_SHA="3b2e2e3854d0356c45fe6607047526ccd04742d20bd44afb5be91fa2a6e7cb4a" ;;
    darwin_amd64)  COSIGN_EXPECTED_SHA="666032ca283da92b6f7953965688fd51200fdc891a86c19e05c98b898ea0af4e" ;;
    darwin_arm64)  COSIGN_EXPECTED_SHA="13343856b69f70388c4fe0b986a31dde5958e444b41be22d785d3dc5e1a9cc62" ;;
    windows_amd64) COSIGN_EXPECTED_SHA="8d57f8a42a981d27290c4227271fa9f0f62ca6630eb4a21d316bd6b01405b87c"; COSIGN_ASSET="${COSIGN_ASSET}.exe" ;;
    *)
      echo "cosign not found and no pinned cosign build is available for ${OS}/${ARCH} — install it from https://github.com/sigstore/cosign/releases and re-run." >&2
      exit 1
      ;;
  esac
  COSIGN_BIN="${WORKDIR}/cosign"
  if [ "$OS" = "windows" ]; then
    COSIGN_BIN="${WORKDIR}/cosign.exe"
  fi
  COSIGN_URL="https://github.com/sigstore/cosign/releases/download/${COSIGN_VERSION}/${COSIGN_ASSET}"
  echo "cosign not found; downloading pinned cosign ${COSIGN_VERSION}..."
  if ! fetch "$COSIGN_URL" -o "$COSIGN_BIN"; then
    echo "Could not download pinned cosign from ${COSIGN_URL} — cannot verify the release signature, refusing to install." >&2
    exit 1
  fi
  COSIGN_ACTUAL="$(sha256_file "$COSIGN_BIN")"
  if [ "$COSIGN_ACTUAL" != "$COSIGN_EXPECTED_SHA" ]; then
    echo "Pinned cosign checksum verification failed — refusing to install." >&2
    exit 1
  fi
  chmod +x "$COSIGN_BIN"
fi

if ! fetch "$SIGNATURE_URL" -o "$SIGNATURE"; then
  echo "Could not download the release signature — refusing to install an unverified binary." >&2
  exit 1
fi
if ! fetch "$CERT_URL" -o "$CERT"; then
  echo "Could not download the release certificate — refusing to install an unverified binary." >&2
  exit 1
fi

# --certificate-identity-regexp pins the identity to this repository's
# release workflow on a version tag, and --certificate-oidc-issuer pins the
# issuer. Both are required: without them cosign would accept ANY valid
# keyless signature. The pattern is a literal — there is deliberately no
# environment override, because FF_COSIGN_IDENTITY would let anyone widen
# the accepted identity.
COSIGN_IDENTITY_REGEXP='^https://github[.]com/functionfly/ff-cli/[.]github/workflows/release[.]yml@refs/tags/v[0-9].*$'
if ! "$COSIGN_BIN" verify-blob \
    --certificate "$CERT" \
    --signature "$SIGNATURE" \
    --certificate-identity-regexp "$COSIGN_IDENTITY_REGEXP" \
    --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
    "$CHECKSUMS" >/dev/null 2>&1; then
  echo "Release signature verification FAILED — refusing to install." >&2
  echo "  The checksums file is not signed by the FunctionFly release workflow." >&2
  exit 1
fi
echo "Release signature verified"

EXTRACT_ROOT="${WORKDIR}/extract"
mkdir -p "$EXTRACT_ROOT"
case "$EXT" in
  tar.gz) tar -xzf "$ARCHIVE" -C "$EXTRACT_ROOT" ;;
  zip)    unzip -q -o "$ARCHIVE" -d "$EXTRACT_ROOT" ;;
esac

EXTRACT_DIR="${EXTRACT_ROOT}/ff_${VERSION}_${OS}_${ARCH}"

# The binary inside the archive is 'ff' on unix and 'ff.exe' on windows.
SRC_BIN="${EXTRACT_DIR}/ff"
if [ "$OS" = "windows" ]; then
  SRC_BIN="${EXTRACT_DIR}/ff.exe"
fi
if [ ! -f "$SRC_BIN" ]; then
  echo "Expected binary not found at $SRC_BIN" >&2
  exit 1
fi

# Create the install dir up front: 'mv' into a missing directory fails, and
# INSTALL_DIR is user-overridable, so /usr/local/bin may not exist yet.
if [ ! -d "$INSTALL_DIR" ]; then
  mkdir -p "$INSTALL_DIR" 2>/dev/null || sudo mkdir -p "$INSTALL_DIR"
fi

# Replace atomically so a failed mv cannot leave a half-written binary on PATH.
STAGED_BIN="${INSTALL_DIR}/.ff.installing.$$"
if [ -w "$INSTALL_DIR" ]; then
  chmod +x "$SRC_BIN"
  mv -f "$SRC_BIN" "$STAGED_BIN"
  mv -f "$STAGED_BIN" "${INSTALL_DIR}/ff"
else
  sudo chmod +x "$SRC_BIN"
  sudo mv -f "$SRC_BIN" "$STAGED_BIN"
  sudo mv -f "$STAGED_BIN" "${INSTALL_DIR}/ff"
fi

if command -v ff >/dev/null 2>&1; then
  echo "Installed $(command -v ff)"
else
  echo "Installed ff to ${INSTALL_DIR}/ff"
  echo "Note: ${INSTALL_DIR} may not be on your PATH."
fi
