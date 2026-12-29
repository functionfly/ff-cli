#!/usr/bin/env python3
"""Compare the endpoints the ff CLI calls against the platform's route table.

The FunctionFly orchestrator registers its HTTP surface across ~190 files named
``internal/api/routes*.go``. The CLI builds request paths as Go string literals
(``"/v1/functions/%s/%s/env"``). A path the CLI calls but the platform never
registers is a BROKEN call: it 404s at runtime and the CLI reports it as a
server error.

This script answers one question -- "does every endpoint the CLI calls exist?" --
and deliberately does NOT fail on the reverse direction. The platform registers
far more surface than any one CLI consumes, and most of it is behind server-side
feature flags that are DEFAULT OFF (CLOUD_AGENTS_ENABLED, FSMP_ENABLED,
INBOX_ENABLED, CAPABILITY_IMPLANTS_ENABLED, EVENT_SYSTEM_ENABLED,
TOKENFABRIC_ENABLED, AUTHZ_V2_ENABLED, CONNECTORS_ENABLED, LIVING_HUB_ENABLED,
FUNCTION_DNA_ENABLED, AGENT_WORKGRAPH_ENABLED, VERIFICATION_ENABLED,
TRUST_ENGINE_MODE), so an uncalled platform route is information, not a defect.

Usage
-----
    python3 scripts/check-platform-routes.py [--platform-dir DIR] [--json]

``--platform-dir`` (or the ``PLATFORM_DIR`` environment variable) points at a
checkout of the platform repo -- the directory that CONTAINS ``internal/api``.
The platform repo is private and is therefore not present in the ff-cli CI
checkout, so:

* ``--platform-dir`` given but the directory does not hold ``internal/api``:
  the run SKIPS (exit 0) with a clear message, so CI can prove the script
  executes without needing a credential to the private repo.
* No ``--platform-dir`` and no env var: the checked-in snapshot at
  ``scripts/platform-routes.txt`` is used instead, so the gate still has a
  baseline.

Exit codes
----------
    0  no broken calls (or the run was skipped)
    1  at least one CLI path is absent from the platform route table
    2  usage / unexpected error
"""

from __future__ import annotations

import argparse
import json
import os
import re
import sys
from collections import Counter

HERE = os.path.dirname(os.path.abspath(__file__))
REPO_ROOT = os.path.dirname(HERE)

SNAPSHOT = os.path.join(HERE, "platform-routes.txt")

# Directories under the repo root whose .go sources are scanned for CLI paths.
CLI_DIRS = ("internal/cli", "cmd/fly/commands")

# The orchestrator's routers and the prefix each one is mounted at. Anything
# else is resolved from a `PathPrefix(...).Subrouter()` assignment in the same
# file; anything that still cannot be resolved is dropped (and reported) rather
# than guessed, so the platform set never contains a fabricated path.
BASE_PREFIXES = {
    "api": "/v1",
    "protected": "/v1",
    "apiV2": "/v2",
    "v2": "/v2",
    "internal": "/internal",
    "router": "",
    "root": "",
    "rootRouter": "",
    "s.router": "",
    "public": "",
}

FUNC_RE = re.compile(r"^func\s+(\w+)\s*\(([^)]*)\)\s*\{", re.M)
ROUTER_PARAM_RE = re.compile(r"(\w+)\s+\*mux\.Router")

ROUTE_RE = re.compile(
    r'(?P<recv>[A-Za-z_][A-Za-z0-9_.]*)\s*\.\s*(?:HandleFunc|Handle)\s*\(\s*"(?P<path>[^"]*)"'
)
SUBROUTER_RE = re.compile(
    r'(?P<lhs>[A-Za-z_][A-Za-z0-9_]*)\s*:?=\s*(?P<rhs>[A-Za-z_][A-Za-z0-9_.]*)\s*\.\s*'
    r'PathPrefix\s*\(\s*"(?P<prefix>[^"]*)"\s*\)\s*\.\s*Subrouter\s*\(\s*\)'
)
# `adminRoutes := NewAdminRouter(api, "/admin", audit)` mounts a subrouter at
# parent + prefix (see internal/api/adminrouter.go).
ADMIN_ROUTER_RE = re.compile(
    r'(?P<lhs>[A-Za-z_][A-Za-z0-9_]*)\s*:?=\s*NewAdminRouter\s*\(\s*'
    r'(?P<rhs>[A-Za-z_][A-Za-z0-9_.]*)\s*,\s*"(?P<prefix>[^"]*)"'
)
PLAIN_SUBROUTER_RE = re.compile(
    r'(?P<lhs>[A-Za-z_][A-Za-z0-9_]*)\s*:?=\s*(?P<rhs>[A-Za-z_][A-Za-z0-9_.]*)\s*\.\s*'
    r'Subrouter\s*\(\s*\)'
)

# A CLI path literal: starts with /v1/ or /api/ and runs to the closing quote.
CLI_LITERAL_RE = re.compile(r'"(/(?:v1|api)/[^"\s]*)"')
# The next operand of a `+` concatenation, when it is a string literal or a
# bare identifier (a variable interpolated into the path).
CHAIN_RE = re.compile(r'\s*\+\s*(?:"((?:[^"\\]|\\.)*)"|([A-Za-z_][A-Za-z0-9_.]*))')
# A Go format verb other than %s -- the path is then not a fixed shape.
OTHER_VERB_RE = re.compile(r"%[-+# 0-9.]*[a-zA-Z]")

# Prefixes served by a DIFFERENT process than the orchestrator, so absence from
# the orchestrator's route table is expected and is not a broken call.
EXTERNAL_PREFIXES = (
    # FlyMind (the Python AI service on :18081) -- `ff fci generate` posts
    # straight at it with a full URL built from FF_AI_URL, not via APIClient.
    "/api/ml/",
)

# Feature-flag-gated clusters worth naming in the informational report.
FLAG_NOTES = {
    "fsmp": "FSMP_ENABLED",
    "inbox": "INBOX_ENABLED",
    "agents": "CLOUD_AGENTS_ENABLED",
    "marketplace": "CLOUD_AGENTS_ENABLED",
    "workgraph": "AGENT_WORKGRAPH_ENABLED",
    "app-fabric": "default off",
    "connectors": "CONNECTORS_ENABLED",
    "tokenfabric": "TOKENFABRIC_ENABLED",
    "aegis": "operator surface",
    "admin": "admin surface",
}


# --------------------------------------------------------------------------
# normalisation
# --------------------------------------------------------------------------

def normalise(path):
    """Collapse a route path to a comparable shape.

    ``%s``, ``{author}`` and ``{name:.+}`` all become the single placeholder
    ``{}``, so ``/v1/functions/%s/%s/env`` and ``/v1/functions/{a}/{b}/env``
    compare equal. Query strings are dropped, duplicate and trailing slashes
    are removed.

    A placeholder appended straight onto a literal segment (no ``/`` before
    it) is not a new path segment -- it is the CLI interpolating a query
    string or trailing value (``"/v1/vault/secrets" + id + q``) -- so it is
    dropped from the end of the path.
    """
    path = path.replace("%s", "{}")
    path = re.sub(r"\{[^}]*\}", "{}", path)
    path = path.split("?")[0]
    path = re.sub(r"/+", "/", path)
    if len(path) > 1:
        path = path.rstrip("/")
    # Drop placeholders glued to the end of a literal segment (query suffix).
    path = re.sub(r"(?<!/)\{\}(?:\{\})*$", "", path)
    return path


def path_matches(cli_path, platform_path):
    """Does a normalised CLI path match a normalised platform route?

    The CLI always emits a fixed segment or ``{}`` for a dynamic value. The
    platform route has literal segments and ``{}`` parameters. A platform
    parameter matches any single CLI segment (literal or dynamic). A platform
    literal requires the same literal on the CLI side: a CLI ``{}`` is a
    dynamically-built segment that cannot be proven to equal a specific
    literal, so it is treated as unmatched rather than silently accepted.
    """
    c = cli_path.split("/")
    p = platform_path.split("/")
    if len(c) != len(p):
        return False
    for cs, ps in zip(c, p):
        if ps == "{}":
            continue
        if cs == "{}":
            return False
        if cs != ps:
            return False
    return True


def cluster_of(path):
    """The name used to group platform paths in the informational report."""
    parts = [p for p in path.split("/") if p]
    if len(parts) >= 2 and parts[0] in ("v1", "v2", "api"):
        parts = parts[1:]
    if not parts:
        return "(root)"
    head = parts[0]
    if head == "{}":
        return "(wildcard)"
    if head == "admin" and len(parts) > 1:
        return "admin/" + parts[1]
    return head


# --------------------------------------------------------------------------
# platform extraction
# --------------------------------------------------------------------------

def routes_files(platform_dir):
    api_dir = os.path.join(platform_dir, "internal", "api")
    if not os.path.isdir(api_dir):
        return None
    names = sorted(
        f
        for f in os.listdir(api_dir)
        if f.startswith("routes") and f.endswith(".go") and not f.endswith("_test.go")
    )
    if not names:
        return None
    return [(os.path.join(api_dir, f), f) for f in names]


def resolve_local_prefixes(text):
    """Prefixes for routers created by ``PathPrefix(...).Subrouter()``."""
    prefixes = {}
    pending = []
    for m in SUBROUTER_RE.finditer(text):
        pending.append((m.group("lhs"), m.group("rhs"), m.group("prefix")))
    for m in PLAIN_SUBROUTER_RE.finditer(text):
        pending.append((m.group("lhs"), m.group("rhs"), ""))
    for m in ADMIN_ROUTER_RE.finditer(text):
        pending.append((m.group("lhs"), m.group("rhs"), m.group("prefix")))

    def base(recv):
        if recv in prefixes:
            return prefixes[recv]
        return BASE_PREFIXES.get(recv)

    progress = True
    while progress:
        progress = False
        for lhs, rhs, pfx in pending:
            if lhs in prefixes:
                continue
            resolved = base(rhs)
            if resolved is not None:
                prefixes[lhs] = resolved + pfx
                progress = True
    return prefixes


def split_args(s):
    """Split a Go argument list on top-level commas."""
    parts, cur, depth = [], [], 0
    for ch in s:
        if ch in "([{":
            depth += 1
        elif ch in ")]}":
            depth -= 1
        if ch == "," and depth == 0:
            parts.append("".join(cur))
            cur = []
        else:
            cur.append(ch)
    parts.append("".join(cur))
    return parts


def resolve_param_bases(texts):
    """Map ``(func, router-param)`` to a base prefix via its call sites.

    ``RegisterEmbedRoutes(r *mux.Router, rootRouter *mux.Router, ...)`` is
    called as ``RegisterEmbedRoutes(api, s.router, ...)``; the parameter `r`
    is therefore the ``/v1`` router. Without this the embed and gateway routes
    would be dropped from the platform set.
    """
    wanted = {}
    for text in texts:
        for m in FUNC_RE.finditer(text):
            params = [p.group(1) for p in ROUTER_PARAM_RE.finditer(m.group(2))]
            if params:
                wanted[m.group(1)] = params

    resolved = {}
    for text in texts:
        for name, params in wanted.items():
            for cm in re.finditer(r"(?<![\w.])" + re.escape(name) + r"\s*\(([^()]*)", text):
                parts = split_args(cm.group(1))
                for i, param in enumerate(params):
                    if i >= len(parts):
                        break
                    arg = parts[i].strip()
                    if arg in BASE_PREFIXES:
                        resolved.setdefault((name, param), BASE_PREFIXES[arg])
    return resolved


def extract_platform_paths(platform_dir):
    """Return ``(paths, dropped_receivers, file_count)`` for a live checkout."""
    files = routes_files(platform_dir)
    if files is None:
        return None, None, 0

    texts = []
    for path, _name in files:
        with open(path, encoding="utf-8", errors="replace") as fh:
            texts.append(fh.read())

    param_bases = resolve_param_bases(texts)

    paths = set()
    dropped = Counter()
    for (path, _name), text in zip(files, texts):
        local = resolve_local_prefixes(text)
        for line in text.split("\n"):
            if line.strip().startswith("//"):
                continue
            for m in ROUTE_RE.finditer(line):
                recv = m.group("recv")
                base = local.get(recv, BASE_PREFIXES.get(recv))
                if base is None:
                    base = param_bases.get(recv)
                if base is None:
                    # A router we cannot attribute to a mount point. Guessing
                    # would put a fabricated path in the baseline, so it is
                    # counted and reported instead.
                    dropped[recv] += 1
                    continue
                paths.add(normalise(base + m.group("path")))
    return paths, dropped, len(files)


def load_snapshot():
    if not os.path.isfile(SNAPSHOT):
        return None
    paths = set()
    with open(SNAPSHOT, encoding="utf-8", errors="replace") as fh:
        for line in fh:
            line = line.strip()
            if line and not line.startswith("#"):
                paths.add(line)
    return paths or None


# --------------------------------------------------------------------------
# CLI extraction
# --------------------------------------------------------------------------

def extract_line(line):
    """Yield every request path assembled on one Go source line."""
    out = []
    for m in CLI_LITERAL_RE.finditer(line):
        parts = [m.group(1)]
        pos = m.end()
        while True:
            cm = CHAIN_RE.match(line, pos)
            if not cm:
                break
            literal, ident = cm.group(1), cm.group(2)
            parts.append(literal if literal is not None else "{}")
            pos = cm.end()
            if not re.match(r"\s*\+", line[pos:]):
                break
        joined = "".join(parts)
        if OTHER_VERB_RE.search(joined.replace("%s", "")):
            continue
        out.append(joined)
    return out


def cli_paths():
    """Map every normalised CLI request path to the first source location."""
    found = {}
    for rel in CLI_DIRS:
        root = os.path.join(REPO_ROOT, rel)
        if not os.path.isdir(root):
            continue
        for name in sorted(os.listdir(root)):
            if not name.endswith(".go") or name.endswith("_test.go"):
                continue
            with open(os.path.join(root, name), encoding="utf-8", errors="replace") as fh:
                for lineno, line in enumerate(fh, 1):
                    if line.strip().startswith("//"):
                        continue
                    for raw in extract_line(line):
                        found.setdefault(normalise(raw), "%s/%s:%d" % (rel, name, lineno))
    return found


# --------------------------------------------------------------------------
# reporting
# --------------------------------------------------------------------------

def build_report(cli, platform, source, dropped, file_count):
    platform_list = sorted(platform)

    def has_platform_match(cp):
        return any(path_matches(cp, pp) for pp in platform_list)

    def is_called(pp):
        return any(path_matches(cp, pp) for cp in cli)

    broken = sorted(p for p in cli if not has_platform_match(p))
    external = sorted(
        p for p in broken if any(p.startswith(pref) for pref in EXTERNAL_PREFIXES)
    )
    broken_real = [p for p in broken if p not in external]
    matched = sorted(p for p in cli if has_platform_match(p))
    uncalled = sorted(p for p in platform_list if not is_called(p))

    clusters = Counter(cluster_of(p) for p in uncalled)
    top = clusters.most_common(15)

    return {
        "source": source,
        "platform_files_scanned": file_count,
        "platform_routes": len(platform),
        "cli_paths": len(cli),
        "matched": matched,
        "broken": broken_real,
        "external_service": external,
        "uncalled_platform": uncalled,
        "uncalled_clusters": [{"cluster": k, "count": v} for k, v in top],
        "unresolved_routers": dict(dropped or {}),
    }


def print_report(report, cli):
    print("=" * 78)
    print("ff CLI <-> platform route coverage")
    print("=" * 78)
    print("platform route source : %s" % report["source"])
    print("platform routes       : %d" % report["platform_routes"])
    print("CLI paths checked     : %d" % report["cli_paths"])
    print("present in both       : %d" % len(report["matched"]))
    print("")

    if report["unresolved_routers"]:
        detail = ", ".join(
            "%s (%d)" % (k, v) for k, v in sorted(report["unresolved_routers"].items())
        )
        total = sum(report["unresolved_routers"].values())
        print("note: dropped %d registration(s) on unattributable routers: %s"
              % (total, detail))
        print("")

    print("-" * 78)
    print("1) BROKEN -- CLI paths absent from the platform route table (%d)"
          % len(report["broken"]))
    print("-" * 78)
    if not report["broken"]:
        print("   none -- every CLI path is registered by the platform")
    else:
        for p in report["broken"]:
            print("   %s" % p)
            print("       %s" % cli[p])
        print("")
        print("   Each of these 404s at runtime. Either the CLI path is wrong or")
        print("   the platform route was renamed/removed.")

    if report["external_service"]:
        print("")
        print("-" * 78)
        print("1b) NOT counted -- served by a different process (%d)"
              % len(report["external_service"]))
        print("-" * 78)
        for p in report["external_service"]:
            print("   %s" % p)
            print("       %s" % cli[p])

    print("")
    print("-" * 78)
    print("2) INFO -- platform routes the CLI does not call (%d)"
          % len(report["uncalled_platform"]))
    print("-" * 78)
    print("   Not a failure. Most of this surface is behind server-side feature")
    print("   flags that are DEFAULT OFF, so it 404s for every caller anyway.")
    if report["uncalled_clusters"]:
        summary = ", ".join(
            "%s: %d" % (c["cluster"], c["count"]) for c in report["uncalled_clusters"]
        )
        print("   top clusters: %s" % summary)
    flagged = sorted(
        {
            "%s (%s)" % (c["cluster"], FLAG_NOTES[c["cluster"]])
            for c in report["uncalled_clusters"]
            if c["cluster"] in FLAG_NOTES
        }
    )
    if flagged:
        print("   flag-gated examples: %s" % "; ".join(flagged))

    print("")
    print("-" * 78)
    print("3) INFO -- paths present in both (%d)" % len(report["matched"]))
    print("-" * 78)
    for p in report["matched"]:
        print("   %s" % p)
    print("")


def write_snapshot(platform_dir):
    """Regenerate ``scripts/platform-routes.txt`` from a live platform checkout.

    The snapshot is the baseline the gate falls back to when the private
    platform repo is unavailable, so it must be machine-generated: a
    hand-written one would drift from the route table it claims to mirror.
    """
    paths, dropped, file_count = extract_platform_paths(platform_dir)
    if paths is None:
        print("error: no platform route table at %r (expected <dir>/internal/api/routes*.go)"
              % platform_dir, file=sys.stderr)
        return 2

    header = [
        "# FunctionFly platform route table - snapshot for scripts/check-platform-routes.py",
        "#",
        "# GENERATED - do not hand-edit. Regenerate with:",
        "#   python3 scripts/check-platform-routes.py \\",
        "#     --platform-dir <path to the functionfly checkout> --write-snapshot",
        "#",
        "# Source: %s/internal/api/routes*.go (%d non-test files)" % (platform_dir, file_count),
        "# Every path is normalised: {name} and %s both become {}, query strings and",
        "# trailing slashes are stripped. One path per line, sorted.",
        "#",
        "# Routes: %d" % len(paths),
        "",
    ]
    with open(SNAPSHOT, "w", encoding="utf-8", newline="\n") as fh:
        fh.write("\n".join(header))
        fh.write("\n".join(sorted(paths)))
        fh.write("\n")

    print("wrote %s" % os.path.relpath(SNAPSHOT, REPO_ROOT))
    print("  platform files scanned : %d" % file_count)
    print("  routes written         : %d" % len(paths))
    if dropped:
        detail = ", ".join("%s (%d)" % (k, v) for k, v in sorted(dropped.items()))
        print("  dropped (unattributable router): %s" % detail)
    return 0


def main(argv=None):
    parser = argparse.ArgumentParser(
        description="Check that every endpoint the ff CLI calls exists in the platform route table.",
    )
    parser.add_argument(
        "--platform-dir",
        default=os.environ.get("PLATFORM_DIR", ""),
        help="Path to a checkout of the platform repo (the directory containing internal/api). "
        "When given but unavailable the run SKIPS. When omitted, scripts/platform-routes.txt is used.",
    )
    parser.add_argument("--json", action="store_true", help="Emit a machine-readable report")
    parser.add_argument(
        "--write-snapshot",
        action="store_true",
        help="With --platform-dir: regenerate scripts/platform-routes.txt from the live "
        "route table instead of comparing. Requires the platform checkout.",
    )
    args = parser.parse_args(argv)

    if args.write_snapshot:
        if not args.platform_dir:
            print("error: --write-snapshot requires --platform-dir", file=sys.stderr)
            return 2
        return write_snapshot(args.platform_dir)

    platform = None
    dropped = {}
    file_count = 0
    source = ""

    if args.platform_dir:
        platform, dropped, file_count = extract_platform_paths(args.platform_dir)
        if platform is None:
            msg = (
                "skipped: no platform route table at %r "
                "(expected <dir>/internal/api/routes*.go). The platform repo is "
                "private and is not checked out here; this run asserts nothing."
                % args.platform_dir
            )
            if args.json:
                print(json.dumps({"status": "skipped", "reason": msg}, indent=2))
            else:
                print(msg)
            return 0
        source = "live platform repo (%s)" % args.platform_dir
    else:
        platform = load_snapshot()
        if platform is None:
            msg = (
                "skipped: no --platform-dir / PLATFORM_DIR given and %s is missing. "
                "Nothing to compare against." % os.path.relpath(SNAPSHOT, REPO_ROOT)
            )
            if args.json:
                print(json.dumps({"status": "skipped", "reason": msg}, indent=2))
            else:
                print(msg)
            return 0
        source = "snapshot (%s)" % os.path.relpath(SNAPSHOT, REPO_ROOT)

    cli = cli_paths()
    if not cli:
        msg = "error: no CLI paths found -- the scan would pass vacuously"
        if args.json:
            print(json.dumps({"status": "error", "reason": msg}, indent=2))
        else:
            print(msg, file=sys.stderr)
        return 2

    report = build_report(cli, platform, source, dropped, file_count)

    if args.json:
        payload = {
            "status": "failed" if report["broken"] else "ok",
            "source": report["source"],
            "platform_files_scanned": report["platform_files_scanned"],
            "platform_routes": report["platform_routes"],
            "cli_paths": report["cli_paths"],
            "matched_count": len(report["matched"]),
            "broken": report["broken"],
            "broken_detail": dict((p, cli[p]) for p in report["broken"]),
            "external_service": report["external_service"],
            "uncalled_platform_count": len(report["uncalled_platform"]),
            "uncalled_clusters": report["uncalled_clusters"],
            "unresolved_routers": report["unresolved_routers"],
        }
        print(json.dumps(payload, indent=2, sort_keys=False))
    else:
        print_report(report, cli)

    if report["broken"]:
        print("FAIL: %d CLI path(s) are not registered by the platform."
              % len(report["broken"]))
        return 1
    print("PASS: every CLI path is registered by the platform.")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as exc:  # noqa: BLE001 - report rather than traceback
        print("error: %s" % exc, file=sys.stderr)
        sys.exit(2)
