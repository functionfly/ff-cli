#!/usr/bin/env bash
set -e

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

if [ -n "$VERSION" ]; then
  # Accept both "1.2.3" and "v1.2.3". The tag always carries the v; the
  # archive name never does. Getting this wrong yields a 404 that reads like
  # "release not found" rather than "you passed the wrong form".
  case "$VERSION" in
    v*) TAG="$VERSION"; VERSION="${TAG#v}" ;;
    *)  TAG="v${VERSION}" ;;
  esac
else
  TAG="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" | grep '"tag_name"' | sed -E 's/.*"tag_name":\s*"([^"]+)".*/\1/')"
  VERSION="${TAG#v}"
fi

if [ -z "$TAG" ] || [ -z "$VERSION" ]; then
  echo "Could not determine the release version. Set VERSION explicitly, e.g. VERSION=1.2.3" >&2
  exit 1
fi

FILENAME="ff_${VERSION}_${OS}_${ARCH}.${EXT}"
URL="https://github.com/${REPO}/releases/download/${TAG}/${FILENAME}"

INSTALL_DIR="${INSTALL_DIR:-/usr/local/bin}"

echo "Installing ff-cli ${VERSION} for ${OS}/${ARCH}..."
curl -fsSL "$URL" -o "/tmp/${FILENAME}"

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
if ! curl -fsSL "$CHECKSUMS_URL" -o "/tmp/ff_checksums.txt"; then
  echo "Could not download checksums.txt from ${CHECKSUMS_URL} — refusing to install an unverified binary." >&2
  rm -f "/tmp/${FILENAME}"
  exit 1
fi

EXPECTED="$(grep -F "$FILENAME" "/tmp/ff_checksums.txt" | awk '{print $1}' | head -1)"
if [ -z "$EXPECTED" ]; then
  echo "checksums.txt does not list ${FILENAME} — refusing to install an unverified binary." >&2
  rm -f "/tmp/${FILENAME}" "/tmp/ff_checksums.txt"
  exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "/tmp/${FILENAME}" | awk '{print $1}')"
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL="$(shasum -a 256 "/tmp/${FILENAME}" | awk '{print $1}')"
else
  echo "No sha256sum or shasum found — cannot verify the download, refusing to install." >&2
  rm -f "/tmp/${FILENAME}" "/tmp/ff_checksums.txt"
  exit 1
fi

if [ "$ACTUAL" != "$EXPECTED" ]; then
  echo "Checksum verification failed: expected $EXPECTED, got $ACTUAL" >&2
  rm -f "/tmp/${FILENAME}" "/tmp/ff_checksums.txt"
  exit 1
fi
echo "Checksum verified"

# Verify the cosign signature over checksums.txt.
#
# The signature binds the checksum list to a keyless OIDC identity issued
# to THIS repository's release workflow. A forged checksums.txt has no
# valid signature, so it fails here even though it passed the digest
# comparison above.
if ! command -v cosign >/dev/null 2>&1; then
  echo "cosign not found — cannot verify the release signature, refusing to install." >&2
  echo "  Install it from https://github.com/sigstore/cosign/releases" >&2
  rm -f "/tmp/${FILENAME}" "/tmp/ff_checksums.txt"
  exit 1
fi

curl -fsSL "$SIGNATURE_URL" -o "/tmp/ff_checksums.txt.sig" || {
  echo "Could not download the release signature — refusing to install an unverified binary." >&2
  rm -f "/tmp/${FILENAME}" "/tmp/ff_checksums.txt"
  exit 1
}
curl -fsSL "$CERT_URL" -o "/tmp/ff_checksums.txt.pem" || {
  echo "Could not download the release certificate — refusing to install an unverified binary." >&2
  rm -f "/tmp/${FILENAME}" "/tmp/ff_checksums.txt" "/tmp/ff_checksums.txt.sig"
  exit 1
}

# --certificate-identity-regexp pins the identity to this repository's
# release workflow on a version tag, and --certificate-oidc-issuer pins the
# issuer. Both are required: without them cosign would accept ANY valid
# keyless signature. (--certificate-identity is an exact match, so the tag
# must be matched as a regexp.)
COSIGN_IDENTITY_REGEXP="${FF_COSIGN_IDENTITY:-^https://github[.]com/${REPO}/[.]github/workflows/release[.]yml@refs/tags/v[0-9].*$}"
if ! cosign verify-blob \
    --certificate "/tmp/ff_checksums.txt.pem" \
    --signature "/tmp/ff_checksums.txt.sig" \
    --certificate-identity-regexp "$COSIGN_IDENTITY_REGEXP" \
    --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
    "/tmp/ff_checksums.txt" >/dev/null 2>&1; then
  echo "Release signature verification FAILED — refusing to install." >&2
  echo "  The checksums file is not signed by the FunctionFly release workflow." >&2
  rm -f "/tmp/${FILENAME}" "/tmp/ff_checksums.txt" "/tmp/ff_checksums.txt.sig" "/tmp/ff_checksums.txt.pem"
  exit 1
fi
echo "Release signature verified"
rm -f "/tmp/ff_checksums.txt" "/tmp/ff_checksums.txt.sig" "/tmp/ff_checksums.txt.pem"

EXTRACT_DIR="/tmp/ff_${VERSION}_${OS}_${ARCH}"
case "$EXT" in
  tar.gz) tar -xzf "/tmp/${FILENAME}" -C /tmp ;;
  zip)    unzip -o "/tmp/${FILENAME}" -d /tmp ;;
esac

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
  mv -f "$SRC_BIN" "$STAGED_BIN"
else
  sudo mv -f "$SRC_BIN" "$STAGED_BIN"
fi
sudo chmod +x "$STAGED_BIN" 2>/dev/null || chmod +x "$STAGED_BIN"
mv -f "$STAGED_BIN" "${INSTALL_DIR}/ff" 2>/dev/null || sudo mv -f "$STAGED_BIN" "${INSTALL_DIR}/ff"

rm -f "/tmp/${FILENAME}"
rm -rf "${EXTRACT_DIR}"

if command -v ff >/dev/null 2>&1; then
  echo "Installed $(command -v ff)"
else
  echo "Installed ff to ${INSTALL_DIR}/ff"
  echo "Note: ${INSTALL_DIR} may not be on your PATH."
fi
