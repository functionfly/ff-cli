# ff-cli — FunctionFly CLI

<p>
  <a href="https://github.com/functionfly/ff-cli/actions/workflows/ci.yml"><img src="https://github.com/functionfly/ff-cli/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI" height="20"></a>
  <a href="https://github.com/functionfly/ff-cli/actions/workflows/codeql.yml"><img src="https://github.com/functionfly/ff-cli/actions/workflows/codeql.yml/badge.svg?branch=main" alt="CodeQL" height="20"></a>
  <a href="https://github.com/functionfly/ff-cli/releases/latest"><img src="https://img.shields.io/github/v/release/functionfly/ff-cli?display_name=tag&sort=semver" alt="Release" height="20"></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/functionfly/ff-cli" alt="Go" height="20"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-blue" alt="License" height="20"></a>
</p>

> Go from idea to global API in under 60 seconds.

`ff` is the official command-line tool for [FunctionFly](https://functionfly.com). Scaffold a function, run it locally with hot reload, publish it to the registry, deploy it with canary rollouts, and follow its logs — without touching a dashboard or provisioning any infrastructure.

## Contents

- [Why ff](#why-ff)
- [Install](#install)
- [Quick start](#quick-start)
- [Commands](#commands)
- [Configuration](#configuration)
- [Security](#security)
- [Troubleshooting](#troubleshooting)
- [Development](#development)
- [Release process](#release-process)
- [Contributing](#contributing)
- [License](#license)

## Why ff

- **Local-first dev loop** — `ff init` scaffolds a project, `ff dev` serves it at `http://localhost:8787` with hot reload, and `ff test` runs it against the local runtime.
- **One-command deploy** — `ff publish` pushes to the registry; `ff deploy --env production` promotes it; `ff deploy --canary 10` starts a canary rollout managed with `ff canary`, and `ff rollback` undoes a bad release.
- **Production visibility** — `ff logs --follow`, `ff stats`, `ff analytics`, `ff health --watch`, and `ff exec-history` keep you in the terminal.
- **Secrets and state built in** — manage environment variables, encrypted vault secrets, tenant state containers, and scheduled executions without a separate tool.
- **Multiple runtimes** — TypeScript/JavaScript, Python 3.12, and FlyPy (a deterministic Python-to-Wasm compiler), built locally into `.fn` artifacts.
- **Automation ready** — JSON output, `--no-input` for CI, named auth profiles, and API keys for pipelines.
- **Verifiable installs** — releases are checksummed and signed with cosign keyless OIDC; both installers and `ff self-update` refuse to install anything they cannot verify.

## Install

> **Verification:** both installers verify the release checksum and its cosign signature before installing anything. If `cosign` is not already on your `PATH`, the installer downloads the pinned cosign `v2.4.1` binary, verifies its SHA-256, and uses it from a temporary directory — no manual prerequisite. `ff self-update` bootstraps the same pinned verifier on first use.

**macOS / Linux (one-liner)**

```bash
curl -fsSL https://raw.githubusercontent.com/functionfly/ff-cli/main/scripts/install.sh | bash
```

Pin a version with `VERSION`:

```bash
curl -fsSL https://raw.githubusercontent.com/functionfly/ff-cli/main/scripts/install.sh | VERSION=v1.2.1 bash
```

The script installs `ff` to `/usr/local/bin` (override with `INSTALL_DIR`) and also needs `curl`, `tar` or `unzip`, and `sha256sum` or `shasum`.

**Windows (PowerShell)**

```powershell
iwr -useb https://raw.githubusercontent.com/functionfly/ff-cli/main/scripts/install.ps1 | iex
```

Pin a version by setting `$env:FF_VERSION = "v1.2.1"` first. Installs to `%LOCALAPPDATA%\ff\bin` (override with `FF_INSTALL_DIR`) and adds it to your user `PATH`.

**Homebrew (macOS)**

```bash
brew tap functionfly/tap
brew install --cask functionfly/tap/ff
```

> **macOS note:** released macOS binaries are not yet Apple-notarized or
> code-signed. The Homebrew cask no longer strips the quarantine attribute,
> so Gatekeeper will block the cask until notarization secrets are
> configured. Use the install script above (or build from source) for now.

**Download directly** — grab an archive (`ff_<version>_<os>_<arch>.tar.gz` or `.zip`) or a `.deb` / `.rpm` / `.apk` package from [Releases](https://github.com/functionfly/ff-cli/releases).

### Verify a download

Every release publishes `checksums.txt` alongside its cosign keyless signature (`checksums.txt.sig`) and certificate (`checksums.txt.pem`). To verify a downloaded release:

```bash
cosign verify-blob \
  --certificate checksums.txt.pem \
  --signature checksums.txt.sig \
  --certificate-identity-regexp '^https://github[.]com/functionfly/ff-cli/[.]github/workflows/release[.]yml@refs/tags/v[0-9].*$' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt
```

Then confirm the archive's SHA-256 matches its entry in `checksums.txt` with `sha256sum` or `shasum -a 256`.

### Updating

- `ff self-update` — download, verify, and replace the current binary in place.
- `ff self-update --check` — exit `0` if up to date, `1` if an update is available.
- `ff self-update --prerelease` — include pre-releases.
- Homebrew: `brew upgrade --cask ff`.
- Or re-run the install script (pin with `VERSION=vX.Y.Z` if needed).

---

## Quick start

```bash
# Log in
ff login

# Scaffold a new function
ff init slugify

# Run it locally
cd slugify && ff dev

# Test it
ff test

# Publish to the registry
ff publish

# Deploy to production
ff deploy --env production
```

Your function is now live at `https://api.functionfly.com/fx/<you>/slugify`.

---

## Commands

### Core

| Command            | Description                              |
| ------------------ | ---------------------------------------- |
| `ff login`         | Authenticate with FunctionFly (OAuth)    |
| `ff logout`        | Clear stored credentials                 |
| `ff whoami`        | Show the current authenticated user      |
| `ff init <name>`   | Scaffold a new function project          |
| `ff dev`           | Run the function locally with hot reload |
| `ff test`          | Run tests against the local runtime      |
| `ff publish`       | Publish the function to the registry     |
| `ff publish-batch` | Batch publish multiple functions         |
| `ff update`        | Bump the function version                |
| `ff rollback`      | Roll back to a previous version (`--version`; previous by default) |

### Deployment

| Command       | Description                                                                                                  |
| ------------- | ------------------------------------------------------------------------------------------------------------ |
| `ff deploy`   | Publish and promote: `--env production` sets the `stable` alias, `--canary N` starts a canary rollout        |
| `ff canary`   | Manage canary deployments (`start`, `status`, `promote`, `rollback`, `cancel`, `history`, `pause`, `resume`) |
| `ff health`   | Check deployed function health (`--watch`, `--interval`, `--threshold`); exit code gates a deploy            |
| `ff logs`     | Fetch execution logs (`--tail`, `--since`, `--level`, `--source`, `--region`, `--request-id`, `--grep`, `--follow`; filters run client-side and `--follow` polls) |
| `ff stats`    | View invocation stats (the API serves a fixed 24-hour window)                                                |
| `ff analytics` | Per-function metrics (latency, retries, cost) and latency series (`--series`, `--period`)                   |
| `ff exec-history` | View past function executions (`--function`, `--status`, `--runtime`; detail by ID)                       |
| `ff open`     | Open a deployed function or the dashboard in your browser                                                    |
| `ff api`      | Call any API route (`ff api <METHOD> <PATH>`) — the raw escape hatch for routes without a command            |

### Function Management

| Command                  | Description                                                                          |
| ------------------------ | ------------------------------------------------------------------------------------ |
| `ff list`                | List deployed functions (`--all`)                                                    |
| `ff search [query]`      | Search the public function registry (`--runtime`, `--limit`)                         |
| `ff run <author/name>`   | Execute a deployed function (`--input`, `--file`, `--method`, `--header`)            |
| `ff delete <author/name>`| Delete a deployed function                                                           |
| `ff function info`       | Detailed function information                                                        |
| `ff diff`                | Compare function versions (`fn@v1 fn@v2`) or environments (`env staging production`) |
| `ff embed`               | Generate SDK code snippets (`--lang`, `--method`)                                    |
| `ff dna`                 | View function DNA provenance and verification (`--evolution`, `--verify`; requires Function DNA to be enabled on your account) |
| `ff trust`               | Manage trust, attestations, and verification (`verify`, `attestations`, `merkle`, …) |
| `ff time-machine`        | Replay and inspect past function states (`list`, `replay`, `diff`, `inspect`)        |

### Configuration & Secrets

| Command       | Description                                                                                 |
| ------------- | ------------------------------------------------------------------------------------------- |
| `ff config`   | Show/edit CLI configuration                                                                 |
| `ff env`      | Manage environment variables (`list`, `set`, `get`, `unset`)                                |
| `ff secrets`  | Manage secrets (`list`, `set`, `unset`)                                                     |
| `ff state`    | Manage tenant state containers and values (`list`, `create`, `get`, `set`, `delete`, `remove`) |
| `ff schedule` | Manage scheduled function executions (`set`, `list`, `get`, `remove`, `presets`, `trigger`) |
| `ff vault`    | Manage the encrypted secrets vault (`secrets`, `tokens`, `versions`, `audit`, …)            |
| `ff notifications` | List and manage in-app notifications (`list`, `unread`, `read`, `read-all`, `archive`, `delete`; alias `ff notify`) |

### Account & Billing

| Command      | Description                                                              |
| ------------ | ------------------------------------------------------------------------ |
| `ff user`    | Manage user profile (`show`, `update`, `settings`)                       |
| `ff billing` | Manage billing (`show`, `usage`, `plans`, `portal`, `cancel`)            |
| `ff apps`    | Manage applications (`list`, `create`, `get`, `update`, `delete`)        |
| `ff api-keys`| Manage API keys for CI/CD (`list`, `create`, `rotate`, `revoke`)         |

### Advanced

| Command                                                     | Description                                                                    |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------ |
| `ff compile`                                                | Compile functions to various formats (`python`, `rust`, `go`)                  |
| `ff flypy`                                                  | FlyPy — Deterministic Python Compiler (`build`, `deploy`, `local`)             |
| `ff dre`                                                    | DRE (Deterministic Reliable Execution) and FXCERT operations                   |
| `ff backend`                                                | Manage execution backends (`add`, `list`, `remove`)                            |
| `ff manifest ensure-descriptions`                           | Add descriptions to functionfly.jsonc files                                    |
| `ff fci`                                                    | Manage capability implants (`init`, `build`, `sign`, `publish`, `list`, …)     |
| `ff trust set-tier`                                         | Inspect a trust tier (read-only; tiers are set at publish time)                |
| `ff trust revoke --reason <enum>`                           | Invalidate a trust tier / attestation                                          |
| `ff canary pause` / `ff canary resume --traffic <n>`        | Pause a rollout (sets traffic to 0) or resume it at a given percentage (1–100) |

### Utilities

| Command             | Description                                                                          |
| ------------------- | ------------------------------------------------------------------------------------ |
| `ff alias`          | Manage user-defined command aliases (`set`, `list`, `run`, `unset`)                  |
| `ff completion`     | Generate shell completions (`bash`, `zsh`, `fish`, `powershell`)                     |
| `ff doctor`         | Run environment diagnostics                                                          |
| `ff fmt <manifest>` | Canonicalize a `functionfly.jsonc` (in place by default; `--check` for CI)           |
| `ff profile`        | Manage auth profiles (`list`, `show`, `create`, `rm`); `ff use <name>` to switch     |
| `ff self-update`    | Update the CLI itself (`--check` to dry-run, `--prerelease` to include pre-releases) |
| `ff status`         | kubectl-style list of every deployed function for the current user                   |
| `ff tui`            | Launch the interactive neon dashboard                                                |
| `ff splash`         | Print the cyberpunk splash banner                                                    |
| `ff changelog`      | Show the CLI changelog                                                               |

### Global flags

All commands support:

- `--debug` — Enable full debug output
- `--verbose` / `-v` — Enable verbose API calls
- `--trace` — Enable HTTP trace with request/response bodies
- `--format` / `-o` — Output format: `table`, `json`, `csv` (default: `table`)
- `--no-input` — Disable all interactive prompts (CI mode)
- `--profile <name>` — Use the named profile for this invocation (overrides active profile)
- `--yes` / `-y` — Skip confirmation prompts
- `--version` — Show CLI version

---

## Configuration

The CLI reads config from (in order of precedence):

1. Environment variables (prefix `FF_`)
2. `manifest.yaml` in the current directory (`functionfly.jsonc` is still read for backwards compatibility)
3. `~/.ff/config.yaml`

### Environment variables

| Variable            | Default                       | Description                                        |
| ------------------- | ----------------------------- | -------------------------------------------------- |
| `FF_API_URL`        | `https://api.functionfly.com` | API endpoint                                       |
| `FF_API_TIMEOUT`    | `30s`                         | Request timeout                                    |
| `FF_TOKEN`          | —                             | Auth token (skips `ff login`; overrides stored credentials) |
| `FF_CONFIG`         | `~/.ff/config.yaml`           | Config file path                                   |
| `FF_HOME`           | `~/.ff`                       | State dir for config, credentials, profiles, aliases and history |
| `FF_TELEMETRY`      | off                           | Set to `0`, `false`, or `no` to disable telemetry  |

Service credentials are stored in your OS keychain by default — see [Security](#security).

### manifest.yaml

`manifest.yaml` is the canonical function manifest. It is what `ff init` writes
and what `ff validate` / `ff build` read. (`functionfly.jsonc` is still read for
backwards compatibility, but new code should not depend on it.)

```yaml
name: my-function          # required, lowercase + hyphens
version: 1.0.0             # required, semver
runtime: node22-typescript # must be a publishable runtime; see `ff validate`
entry: index.ts            # optional, auto-detected
description: My function   # max 500 chars
public: true               # default: true
deterministic: false       # default: false
input:                     # JSON Schema for the handler input
  type: object
  properties:
    name:
      type: string
```

Runtime notes:

- Use `node22-typescript` for TypeScript and `python3.12` for Python. Earlier
  strings such as `node20` and `python3.11` are end-of-life and are rejected
  by `ff validate`.
- `ff init --template` supports `hello-world`, `http-api`, `cron-job`,
  `webhook`, `python`, `typescript`, and `javascript`.
- Not every publishable runtime is locally buildable. `ff build` reports
  `runtime_not_locally_buildable` as an advisory for those rather than failing.
- Run `ff install-runtimes` to check which local toolchains are installed.

### Local build pipeline

```bash
ff init my-function        # scaffold manifest.yaml + an entry file
ff validate                # local, offline: manifest + runtime + path checks
ff build                   # emits <name>.fn (FFN1 container)
ff inspect <name>.fn       # decode the artifact
ff migrate <name>.fn       # expand the artifact back into source
```

`ff build` and `ff inspect` share one codec, so anything `build` writes
`inspect` can read. Artifacts are validated against the backend's own decoder
in `internal/localbuild/fnenc` tests.

---

## Security

### Release verification

- Every release's `checksums.txt` is signed with cosign keyless OIDC from the GitHub Actions release workflow. Verification pins the certificate identity to `functionfly/ff-cli/.github/workflows/release.yml@refs/tags/v…` and the OIDC issuer to `https://token.actions.githubusercontent.com`.
- `scripts/install.sh`, `scripts/install.ps1`, and `ff self-update` check the archive's SHA-256 against `checksums.txt` and verify the cosign signature over the exact `checksums.txt` bytes. If `cosign` is not on `PATH`, they download the pinned cosign `v2.4.1` binary and verify it against a SHA-256 baked into the script/binary. A failed bootstrap, missing signature, missing checksum entry, or failed verification aborts the install.
- `ff self-update` verifies the signature twice: once before downloading the archive and again over the exact checksum bytes the updater uses for the digest check.

### Credentials and local data

- `ff login` completes OAuth in your browser (or accepts a CLI access token) and receives the callback on a loopback `127.0.0.1` address, guarded by a CSRF `state` value. Tokens are stored in the OS keychain by default (macOS Keychain, Windows Credential Manager, Secret Service on Linux).
- On systems without an OS keychain (headless Linux, CI), the CLI falls back to `~/.ff/credentials.json` with `0600` permissions and prints a warning. Prefer `ff login`, a named profile, or `FF_TOKEN` — and avoid copying that file.
- `FF_TOKEN` supplies a bearer token for a single invocation without writing it to disk. Keep it out of shell history and CI logs.
- Subprocesses started by `ff` (bundlers, compilers, runtimes) run with `FF_TOKEN` removed from their environment.
- The command history written to `~/.ff/history.jsonl` (mode `0600`) is scrubbed for secret flags and token-shaped values before it is written.
- Telemetry is disabled by default and this release has no remote telemetry sink.

### Reporting a vulnerability

Please report security issues privately through GitHub's [private vulnerability reporting](https://github.com/functionfly/ff-cli/security/advisories/new) instead of opening a public issue. Include the affected version (`ff --version`) and reproduction steps.

---

## Troubleshooting

| Symptom | Fix |
| ------- | --- |
| `Could not download pinned cosign` / `Pinned cosign checksum verification failed` | The installer or updater could not bootstrap the pinned cosign verifier. Install [cosign](https://github.com/sigstore/cosign/releases) on your `PATH` (or fix network access) and re-run. |
| macOS blocks the Homebrew cask ("cannot be opened") | Expected until macOS notarization secrets are configured — use the install script or build from source. |
| `ff: command not found` after installing | Add the install directory (`/usr/local/bin` on macOS/Linux, `%LOCALAPPDATA%\ff\bin` on Windows) to your `PATH`, or install elsewhere with `INSTALL_DIR` / `FF_INSTALL_DIR`. |
| `brew install functionfly/tap/ff` installs an old version | Install the cask explicitly: `brew install --cask functionfly/tap/ff`. |
| `ff self-update` refuses to run | It verifies the release signature and bootstraps pinned cosign if needed; install cosign on `PATH` or fix network access, then retry. |

---

## Development

**Requirements:** Go 1.26 or later

```bash
# Clone
git clone https://github.com/functionfly/ff-cli.git
cd ff-cli

# Build
go build -o ff ./cmd/fly

# Test
go test ./...

# Test with race detector (requires cgo; Linux/macOS)
go test -race ./...

# Integration tests (requires Rust toolchain with wasm32-wasi target)
go test -tags integration ./...

# Lint
golangci-lint run

# Run locally (no install)
./ff --help
```

On Windows without a C toolchain, run the unit tests with `CGO_ENABLED=0 go test ./...`.

### Project structure

```
cmd/fly/             # CLI entry point and commands
internal/
├── bundler/         # TypeScript/JS/Python/WASM bundling
├── childenv/        # Environment scrubbing for child processes
├── cli/             # HTTP client, config, credentials, history
├── devserver/       # Local dev server for ff dev
├── flypy/           # FlyPy Python-to-Wasm compiler
├── implant/         # Capability implant (FCI) packaging
├── localbuild/      # Local build pipeline and .fn artifact codec
├── manifest/        # manifest.yaml / functionfly.jsonc parsing
├── securitymanifest/# Security manifest encode/decode/sign
├── telemetry/       # Telemetry event types and pluggable sink
├── testing/         # Test runner and validator
├── tui/             # Interactive terminal dashboard styling
├── version/         # Build version injection
└── watcher/         # File watcher for hot reload
scripts/             # Install scripts (bash, PowerShell)
```

### Release process

Releases are cut from `main` after the pull request's required checks pass:

1. Update `CHANGELOG.md` (`Unreleased` → `vX.Y.Z — YYYY-MM-DD`) in a PR and
   merge it once CI and CodeQL are green (`main` is protected).
2. Tag the merge commit and push the tag:

   ```bash
   git tag vX.Y.Z
   git push origin vX.Y.Z
   ```

3. The Release workflow runs the tests and vet, then GoReleaser publishes:
   - Linux/macOS/Windows binaries (amd64 + arm64)
   - `.deb`, `.rpm`, `.apk` packages
   - `checksums.txt` plus the cosign keyless signature `checksums.txt.sig`
     and certificate `checksums.txt.pem`
   - Homebrew cask update (`Casks/ff.rb` in `functionfly/homebrew-tap`)
   - GitHub Release with generated notes

4. Verify the release: the assets above exist, `cosign verify-blob` accepts
   `checksums.txt`, `brew tap functionfly/tap && brew install --cask functionfly/tap/ff`
   resolves the new version, and `scripts/install.sh` plus `ff self-update`
   work end to end.

`ff self-update` and both installers verify the cosign signature over the
exact `checksums.txt` bytes and fail closed when it is missing. If `cosign`
is not on `PATH`, all three bootstrap the pinned `v2.4.1` binary and verify
its hardcoded SHA-256 before use.

#### Code signing

- **macOS** signing and notarization are configured in `.goreleaser.yml`
  (cross-platform via quill, so they run on the Linux release runner) and
  activate automatically once these repository secrets are set:
  `MACOS_SIGN_P12` (base64 Developer ID Application `.p12`),
  `MACOS_SIGN_PASSWORD`, `MACOS_NOTARY_KEY` (base64 App Store Connect `.p8`
  API key), `MACOS_NOTARY_KEY_ID`, and `MACOS_NOTARY_ISSUER_ID`. These
  require an Apple Developer Program account.
- **Windows Authenticode** is not configured yet; Windows binaries remain
  unsigned until a code-signing certificate or Azure Trusted Signing account
  is available.
- Without the macOS secrets, macOS binaries are unsigned and the Homebrew
  cask is blocked by Gatekeeper; use the install script instead.

---

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for guidelines.

---

## License

[Apache 2.0](LICENSE)
