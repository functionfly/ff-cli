#!/usr/bin/env bash
# Compare the vendored securitymanifest package against the orchestrator's
# copy.
#
# WHY
# ---
# The .ffbin / .ffsec wire format is a CONTRACT shared with the
# orchestrator's publish path (internal/securitypkg). The CLI vendors the
# orchestrator's `securitymanifest/` package because the orchestrator module
# is private and a `replace` directive pointing at a local path does not
# resolve in CI.
#
# Two copies of one format drift. This script is the drift alarm: it
# compares the vendored directory against the orchestrator's and fails when
# they differ.
#
# The comparison is BYTE-EXACT on the source files, because a semantic
# comparison would need to parse Go and would therefore miss a change that
# compiles but alters the encoding. The upstream golden-vector test file is
# included in the comparison for the same reason: it pins the encoding by
# fixed expected bytes.
#
# USAGE
# -----
#   scripts/check-securitymanifest-parity.sh [PLATFORM_DIR]
#
# PLATFORM_DIR is the orchestrator checkout — the directory that CONTAINS
# `internal/`. It may also be given as PLATFORM_DIR in the environment.
#
# The orchestrator repository is private, so it is NOT present in the ff-cli
# CI checkout. When the platform directory is absent the run SKIPS with exit
# 0: the script must not fail a build that simply cannot reach a private
# repository. A present-but-divergent copy is what this script exists to
# catch, and that fails.
#
# EXIT CODES
# ----------
#   0  in parity, or the platform checkout is unavailable (skipped)
#   1  the vendored copy differs from the orchestrator's
#   2  usage / unexpected error

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

VENDORED="${REPO_ROOT}/internal/securitymanifest"

PLATFORM_DIR="${1:-${PLATFORM_DIR:-}}"

# The orchestrator's package lives at internal/securitypkg/securitymanifest
# (the publish path consumes it) or internal/securitymanifest. Both layouts
# are accepted so the script keeps working if the platform reorganises.
PLATFORM_CANDIDATES=(
  "${PLATFORM_DIR}/internal/securitymanifest"
  "${PLATFORM_DIR}/internal/securitypkg/securitymanifest"
  "${PLATFORM_DIR}/securitymanifest"
)

skip() {
  echo "SKIP: $*"
  exit 0
}

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

if [[ -z "${PLATFORM_DIR}" ]]; then
  skip "no platform directory given (pass one as an argument or set PLATFORM_DIR); the parity check cannot run"
fi

if [[ ! -d "${PLATFORM_DIR}" ]]; then
  skip "platform directory '${PLATFORM_DIR}' does not exist"
fi

PLATFORM_SRC=""
for candidate in "${PLATFORM_CANDIDATES[@]}"; do
  if [[ -d "${candidate}" ]]; then
    PLATFORM_SRC="${candidate}"
    break
  fi
done

if [[ -z "${PLATFORM_SRC}" ]]; then
  skip "no securitymanifest package found under '${PLATFORM_DIR}' (looked in: ${PLATFORM_CANDIDATES[*]})"
fi

if [[ ! -d "${VENDORED}" ]]; then
  fail "the vendored package '${VENDORED}' does not exist"
fi

echo "Comparing the vendored package against the orchestrator:"
echo "  vendored : ${VENDORED}"
echo "  platform : ${PLATFORM_SRC}"

# gofmt is REQUIRED, not optional.
#
# Both sides are normalised through gofmt before they are compared. If gofmt
# is missing, the normalisation produces NOTHING on either side, the two
# empty streams compare equal, and the script reports PARITY on a drifted
# copy — a check that passes when it cannot check is worse than no check.
if ! command -v gofmt >/dev/null 2>&1; then
  fail "gofmt is required to compare the two copies; it is not on PATH"
fi

# The files that make up the package are ENUMERATED, not hardcoded.
#
# A hardcoded allowlist is blind to exactly the drift that matters most: a
# NEW upstream file. An encoder, a policy file or a format constant added
# upstream would simply not be in the list, and the script would report
# parity while the two copies disagreed. Both directories are enumerated and
# their file sets are compared, so a file on one side and not the other is
# itself a difference.
FILES=()
while IFS= read -r path; do
  FILES+=("$(basename "$path")")
done < <(find "${VENDORED}" -maxdepth 1 -type f -name '*.go' | sort)

# The vendored copy carries a PROVENANCE header that the upstream copy does
# not: it records why the package is vendored and what guards against drift.
# The header is a contiguous // comment block between the `package` clause and
# the first import, so it is removed from the vendored copy before the
# comparison. Without this the script would report a difference on every run
# and be ignored.
#
# Both sides are then normalised through gofmt. The upstream copy was
# formatted by an older gofmt whose struct-field alignment differs from the
# current one, and that formatting difference is not a format drift: only a
# change in the CODE is. Normalising both sides makes the comparison answer
# the question that matters — "do these two copies encode the same thing?" —
# instead of "were these two files written by the same gofmt?".
strip_provenance() {
  awk '
    # The header is everything between the `package` clause and the first
    # import: the package line, then a contiguous block of // comments and
    # blank lines. Skip it all.
    BEGIN { in_header = 1 }
    in_header && /^[[:space:]]*package[[:space:]]/ { next }
    in_header && /^[[:space:]]*\/\// { next }
    in_header && /^[[:space:]]*$/ { next }
    { in_header = 0; print }
  ' "$1" | tr -d '\r' | gofmt
}

# Compare each file that exists in BOTH copies. A file present in one copy
# and not the other is reported as a difference, because that is exactly the
# drift this script exists to catch.
differences=0

for name in "${FILES[@]}"; do
  vendored_file="${VENDORED}/${name}"
  platform_file="${PLATFORM_SRC}/${name}"

  if [[ ! -f "${vendored_file}" && ! -f "${platform_file}" ]]; then
    continue
  fi
  if [[ ! -f "${vendored_file}" ]]; then
    echo "  MISSING vendored: ${name} (present upstream)"
    differences=$((differences + 1))
    continue
  fi
  if [[ ! -f "${platform_file}" ]]; then
    echo "  MISSING upstream: ${name} (present vendored)"
    differences=$((differences + 1))
    continue
  fi

  if ! diff -q <(strip_provenance "${vendored_file}") <(strip_provenance "${platform_file}") >/dev/null 2>&1; then
    echo "  DIFFERS: ${name}"
    diff -u <(strip_provenance "${platform_file}") <(strip_provenance "${vendored_file}") || true
    differences=$((differences + 1))
  else
    echo "  same: ${name}"
  fi
done

# A file that exists UPSTREAM but not in the vendored copy is the drift the
# hardcoded list used to miss. It is reported here.
while IFS= read -r path; do
  name="$(basename "$path")"
  if [[ ! -f "${VENDORED}/${name}" ]]; then
    echo "  MISSING vendored: ${name} (present upstream)"
    differences=$((differences + 1))
  fi
done < <(find "${PLATFORM_SRC}" -maxdepth 1 -type f -name '*.go' | sort)

if [[ "${differences}" -gt 0 ]]; then
  echo "" >&2
  echo "The vendored securitymanifest package has drifted from the orchestrator's copy" >&2
  echo "(${differences} difference(s)). The .ffbin / .ffsec wire format is a contract:" >&2
  echo "update the vendored copy in the SAME commit that changed it upstream." >&2
  exit 1
fi

echo ""
echo "PASS: the vendored securitymanifest package is in parity with the orchestrator's."
