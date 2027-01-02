# Changelog

All notable changes to `ff` (FunctionFly CLI) are documented here. Dates use
ISO format; categories match the in-process `Changelog` entries shown by
`ff changelog`.

## v1.2.1 — 2027-01-02

### Fixed

- **Fresh installs failed without a preinstalled `cosign`.** Both install
  scripts and `ff self-update` refused to continue when `cosign` was not on
  `PATH`, so the documented one-liner failed on a clean machine. They now
  download the pinned cosign `v2.4.1` release binary, verify it against a
  hardcoded SHA-256, and use it from a temporary directory. The README no
  longer lists `cosign` as a manual prerequisite.
- **The LICENSE was a truncated copy of Apache-2.0**, so GitHub could not
  identify it and the README license badge rendered "not identifiable by
  github". The canonical Apache-2.0 text is restored; the license badge and
  GitHub's license sidebar now resolve to Apache-2.0.
- **`ff health --watch` reported a cancelled poll as unhealthy.** If the
  context was cancelled while a stats request was in flight, the failed poll
  overwrote the previous healthy verdict and the watch exited non-zero. The
  watch now reports the last completed check, so Ctrl+C exits with the real
  status.

## v1.2.0 — 2027-01-02

### Security

- **Child processes inherited `FF_TOKEN`.** Compilers, bundlers and package
  managers spawned by the CLI received the full environment, including the
  session token. `ApplyProfileToCredentials` no longer copies a profile's
  token into `FF_TOKEN`, and subprocesses that run project or dependency code
  now use `internal/childenv`, which strips `FF_TOKEN` from the inherited
  environment.
- **The TLS guard had bypasses.** `NewAPIClientWithToken` silently ignored
  an unsafe base URL, profile and config `api.url` values could be saved as
  plain `http://`, and several endpoint builders skipped validation. Every
  API client and request-builder path now goes through the TLS guard, and
  config/profile writes reject non-loopback `http://` URLs.
- **`ff self-update` trusted a second download after verifying the checksum
  file.** The cosign signature is now re-verified over the exact
  `checksums.txt` bytes the updater downloads before installing, validation
  fails closed without signature material, and the `FF_COSIGN_IDENTITY`
  environment override was removed from the updater and both installers so
  the pinned workflow identity cannot be widened.
- **The dev server was reachable cross-origin.** It now rejects requests
  with a non-loopback `Host`, a mismatched `Origin`, and non-JSON `POST`
  bodies.
- **Login fell back to a fixed CSRF state.** `generateState` now fails
  closed when randomness is unavailable instead of returning a literal
  fallback state.
- **`scripts/install.sh` staged downloads in predictable `/tmp` paths.**
  It now uses a private `mktemp -d` work directory with `umask 077`,
  HTTPS-only `curl` options, and cleans up on exit.
- **CI workflows used mutable action tags and broad permissions.** Actions
  are pinned to commit SHAs, `govulncheck` and GoReleaser are pinned to
  versions, workflows default to `contents: read`, and the release job
  requests only `contents: write` and `id-token: write`.
- **The Homebrew cask stripped the macOS quarantine attribute.** The
  post-install hook has been removed; macOS releases remain unsigned and are
  not yet notarized, so Gatekeeper will block the cask until notarization is
  configured.
- **The build was permanently broken in CI.** `go.mod` carried a `replace`
  directive pointing at a private module by an absolute local path, so no
  CI runner could resolve it. The package the CLI imported is now vendored
  into `internal/securitymanifest/` with a provenance header, and
  `scripts/check-securitymanifest-parity.sh` verifies the vendored copy.
- **Releases were unsigned and installs were unverified.** The release
  pipeline now produces a cosign keyless signature over `checksums.txt`, the
  installers fail CLOSED when the checksum file is absent, and
  `ff self-update` verifies the signature before it downloads anything. The
  GoReleaser config uses the documented `${artifact}`/`${signature}`/
  `${certificate}` variables to produce `checksums.txt.sig` and
  `checksums.txt.pem`, and Homebrew publishing uses the supported
  `homebrew_casks` block instead of the deprecated `brews` formula block.
  The signature check is pinned with `--certificate-identity-regexp` so the
  accepted identity matches the release workflow tag.
- **A second, plaintext-only credential store existed** alongside the
  keyring-backed one, and `ff fci publish` sent unauthenticated requests
  when the token was empty. The stores are consolidated into one resolver
  with an explicit precedence (profile → `FF_TOKEN` → keyring → plaintext,
  the last only with `FF_ALLOW_PLAINTEXT_CREDENTIALS=1`), profile tokens live
  in the OS keychain, and `ff logout` purges every store.
- **A plain-HTTP API base URL sent the bearer token in cleartext.** Every
  request now goes through a TLS guard that refuses plain HTTP for any host
  that is not loopback.
- **`ff unpack` wrote files to disk before verifying the signature.** The
  archive is now read and verified first, and only then materialised.
- **The bearer token leaked part of its value** into debug output. Only a
  three-character prefix is kept now.
- **The dev server bound to `0.0.0.0`** while exposing its endpoints with no
  authentication. It binds `127.0.0.1` now.
- **The invocation history recorded secrets embedded in a flag's value.**
  The scrubber now finds secrets inside a value, not only arguments that
  are themselves secrets.
- **`ff secrets get` returned plaintext by default.** It now masks, and
  plaintext requires `--reveal` together with `--format raw|json`.

### Fixed

- **`ff health`, `ff stats` and `ff status` misreported the success rate by
  a factor of 100.** The API returns a percentage (0–100), and the CLI
  multiplied it by 100 again — a 99.5% function printed `9950.00%`. Worse,
  `ff health` compared that percentage against its 0–1 thresholds, so a
  function failing half its calls was reported HEALTHY. The rate is now
  normalised on read, and the `--threshold` flags keep their documented 0–1
  contract.
- **`ff stats --period 7d` answered with 24 hours of data** under a "7d"
  label, and `--by region` printed "No data for the selected period." on
  every invocation. The API serves one fixed 24-hour window and no grouped
  series, so both options are now refused with an explanation instead of
  honoured in name only.
- **`ff health --watch` could not be interrupted.** The loop slept without a
  context, so Ctrl+C during a request did nothing until the request timed
  out. It now answers SIGINT and SIGTERM, and the request itself is
  cancellable.
- **`ff health` always exited 0**, so it could not gate a deployment. It now
  exits 0 for healthy, 6 for degraded and 1 for unhealthy.
- **`ff fci update` called a route that does not exist**
  (`/v1/capabilities/{id}/update`). It now calls `/v1/capabilities/updates`.
- **The `internal/cli` package did not compile** — `resolveFunctionID`
  referenced a field the struct did not have.

### Added

- **`ff api <METHOD> <PATH>`** — a raw escape hatch onto any API route. The
  path must be relative (an absolute URL would carry the session token to
  another host) and the `Authorization` header cannot be overridden.
  Together with `scripts/check-platform-routes.py`, this is how the CLI
  covers an API surface of ~3,000 routes without a command for each one.
- **`ff doctor` names the credential store** the session token came from, and
  warns when it is the plaintext file.

### Fixed

Every item below was a command that could only fail for a user: the CLI called
an endpoint the backend never registered, so the request 404'd and the CLI
reported it as a server error rather than a client bug.

- **`FF_HOME` only redirected `profiles.yaml` and `history.jsonl`.** It now
  also redirects `config.yaml`, `aliases.yaml`, `credentials.json` (without
  importing the real `~/.functionfly` legacy file) and the registry cache, so
  sandboxed and CI runs never read or write the user's real `~/.ff`.
- **`ff build` / `ff init` could not work at all.** Three mutually incompatible
  manifest filenames existed across the codebase. `manifest.yaml` is now
  canonical everywhere (matching the backend's `ffn.ManifestFileName`);
  `functionfly.jsonc` is still read for backwards compatibility. `ff init`
  scaffolds `manifest.yaml` and emits `node22-typescript` / `python3.12`
  instead of the end-of-life `node20` / `python3.11`.
- **`ff build` produced files nothing could read.** It now emits a real FFN1
  container (`magic "FFN1"`, CBOR header + payload, optional Ed25519
  signature), decoded by the backend's own decoder. `ff inspect` and
  `ff pack` share that codec instead of re-implementing it.
- **`ff build` panicked** on every TypeScript and JavaScript build with
  `nil Context`. The context is now threaded from `BuildConfig`.
- **`ff inspect` read CBOR keys off by one**, so it reported the wrong field
  names for every artifact.
- **`ff validate` required authentication and called a `/v1/validate`
  endpoint that does not exist.** It is now fully local and offline.
- **`ff migrate` decoded artifacts with a signature-size heuristic** that
  stripped 64 bytes from every payload. It uses `PayloadLen` from the header.
- **`ff diff <a@v1> <a@v2>` always failed.** It listed the same author/name
  version path twice as "candidates", so both attempts 404'd. The backend keys
  versions by function UUID, so the CLI now resolves the UUID first.
- **`ff canary pause` / `ff canary resume` always failed.** There are no
  `/canary/pause` or `/canary/resume` routes; canary is a single PATCH
  resource. See the breaking change below for `resume`.
- **`ff schedule enable` / `disable` always failed.** There are no
  `/schedule/enable` or `/schedule/disable` sub-routes. Both now PUT
  `{"enabled": bool}` to the schedule resource, and fail closed with an
  actionable message when the function has no schedule yet.
- **`ff secrets set-rotation` always failed.** There is no
  `/vault/secrets/{id}/rotation` route and no client-settable rotation
  schedule (`RotationStrategy` is provider-owned on the Secret model). It now
  sets the TTL the caller actually controls, via
  `PUT /vault/secrets/{id}/expiration`.
- **`ff flypy deploy` always failed.** It posted an invented payload to
  `<registry>/api/v1/functions/deploy` — a double prefix on a path that does
  not exist. It now publishes through the real endpoint,
  `POST /v1/registry/publish`, with the real contract (identity fields plus
  `source.wasm_binary`).
- **The interactive dashboard showed no deployments.** It called
  `/v1/users/me/functions`, which does not exist. It now reads the
  owner-scoped `GET /v2/functions/mine` and maps the envelope correctly.
- **All 11 Cloud Agent calls used `/api/agents/...`**, which is not the
  registered prefix. Repointed to `/v1/agents/...`.

A `TestNoPhantomEndpointsInSource` guard now fails the build if any of these
paths reappear.

### Breaking

- **Commands rewritten against the platform's real request and response
  contracts.** Each of these previously called invented paths, sent invented
  payloads, or decoded the wrong response shape:
  - `ff billing` is now `show`, `usage`, `plans`, `portal`, `cancel` backed by
    `/v1/billing/*`. The non-existent `upgrade`/`downgrade` commands are gone;
    plan changes go through `ff billing portal`.
  - `ff notify` is now `ff notifications` (alias `notify`): in-app
    notifications (`list`, `unread`, `read`, `read-all`, `archive`, `delete`).
    The webhook-management subcommands had no server API and were removed.
  - `ff state` now addresses tenant state containers (`list`, `create`, `get`,
    `set`, `delete`, `remove`). Values are JSON objects (scalars are wrapped as
    `{"value": ...}`, `--raw` unwraps); container-scoped subcommands removed.
  - `ff analytics` reports the platform's per-function metrics
    (`--series --period` for the latency series); the invented
    comparison/dimension flags were removed.
  - `ff dna` exposes real DNA provenance (`--evolution`, `--verify`); the
    invented mutations/variants views were removed. The DNA routes are
    registered only when the platform enables `FUNCTION_DNA_ENABLED=true`.
  - `ff logs` decodes the `{"logs": [...]}` envelope, runs `--level`,
    `--region`, `--source`, `--since/--from` and `--grep` client-side, and
    implements `--follow` as 3-second polling (the platform has no log stream).
  - `ff exec-history` reads `/v1/dev/executions`.
  - `ff rollback` targets the versioning API by function ID; `--to <commit>`
    is rejected with an explanation because platform versions carry no git
    commit hash.
  - `ff time-machine` maps to real versioning routes (`/v1/functions/{id}/versions`,
    `compare`, `rollback`).
- `ff user update --email` now returns an error: `PATCH /v1/users/me` does not
  accept email changes. `ff user show` and `ff user settings` now decode the
  real `/v1/users/me` response (`avatar`, camelCase dates, nested `settings`
  map) instead of printing empty fields and false "off" toggles.
- `ff canary resume` now requires `--traffic <1-100>`. Resuming without
  knowing the previous percentage is ambiguous, and the old form silently
  picked one.
- `ff secrets set-rotation` sets a TTL, not a rotation schedule. `--type`
  accepts only `ttl`; pass `--interval 0` to clear expiry.
- `ff validate` is offline and local. It no longer authenticates.

### Added

- `ff runtimes` lists the publishable runtimes straight from the platform's
  canonical registry (`GET /v1/registry/runtimes`), with `--json` and
  `--include-deprecated`.
- `ff validate --format json` exits non-zero on failure so CI can gate on it.
- Merged upstream v1.1.0–v1.1.3: the `ff implant`/`ff fci` command suite,
  vault commands, and the extra function-management commands, with their
  request paths and payloads re-verified against the platform route table
  and handlers.

### Internal

- CI installs `golangci-lint` v2 (`v2.12.2`). The pinned v1.62 could not parse
  the v2 config schema, so the lint job errored out on every run before
  linting anything. `.golangci.yml` was migrated to the v2 schema.
- **`writeFileAtomic` failed every overwrite on Windows.** It returned an
  `ErrAtomicWriteReplaced` sentinel after a successful rename, breaking
  `ff fmt`, `ff alias unset`, profile selection and credential saves on
  Windows.
- **Legacy profile tokens were never migrated out of `profiles.yaml`.**
  `ProfileEntry.Token` is excluded from YAML marshalling (so it can never be
  written back), which also made the normal unmarshal skip the legacy `token:`
  key, so the migration path never saw it. The loader now reads the legacy key
  through a separate shape and moves it into the keyring.
- CI and release test timeouts raised from 120s to 600s. The suite exceeded
  120s wall under `-race`, so both workflows were panicking on timeout.
- The release workflow runs tests and vet before building.
- The release pipeline signs `checksums.txt` with cosign keyless OIDC and
  publishes the Homebrew cask via `homebrew_casks` (replacing the deprecated
  `brews` formula).
- Linux CI runs tests with `-race`; Windows runs with `CGO_ENABLED=0` (the
  release binaries are also built with `CGO_ENABLED=0`).
- `scripts/install.sh`: create `INSTALL_DIR` when missing (it is
  user-overridable), install atomically via a staging file, tolerate `INSTALL_DIR`
  being writable without `sudo`, handle `ff.exe` on Windows, and accept a
  `VERSION` with or without the leading `v`. Previously `mv` into a missing
  directory failed, and `VERSION=v1.2.3` produced a 404 that read as
  "release not found".
- `scripts/install.ps1`: removed a duplicated "Downloading" log line and fixed
  a `$_` scope bug that swallowed the checksum-failure message.

## 2.0.0 (2026-09-07)

### Added

- New `ff status` command (kubectl-style list of every deployed function)
- New `ff alias set/list/run/unset` with `~/.ff/aliases.yaml`
- New `ff fmt <manifest>` — comment-preserving canonicalizer with `--check` for CI
- New `ff diff <a@v1> <a@v2>` and `ff diff env <a> <b>`
- New `ff open <author/name>` and `ff browse` (browser launcher)
- New `ff profile` subcommands + `ff use <name>` + global `--profile` flag
- New `ff compile go` alongside python and rust
- `ff fci remove` and `ff fci update` (refresh + rebuild cycle)
- `ff canary pause` / `ff canary resume`
- `ff schedule enable` / `ff schedule disable`
- `ff trust revoke` (with required `--reason`)
- `ff secrets get` (raw/json/redacted output), `ff secrets audit`, `ff secrets export`
- `ff secrets create` now reads via masked terminal / `--from-stdin` / `--from-file` and posts to the vault API
- `ff secrets inject` fetches decrypted env from the vault (env/json/shell output)
- New `ff splash` command and richer retro-cyberpunk TUI banner
- Global `--no-input` flag for CI mode (skips all interactive prompts)
- Profile-store honours `FF_HOME` for sandboxes; history.jsonl is auto-written on every command
- TUI live-features: deployments, error toast, live help from cobra tree, mouse-clickable tabs, real history feed
- Many missing flags added: `ff health --interval --threshold`, `ff stats --period --by`, `ff logs --grep --region --from`, `ff rollback --to --message`, `ff publish/deploy --message`, `ff inspect --json`, `ff build --verbose`, `ff migrate --dry-run`, `ff unpack --list`, `ff self-update --check --prerelease`, `ff canary start --webhook`

### Fixed

- `ff completion` no longer panics (fixed all `-m` / `-o` / `-v` shorthand collisions)
- OAuth callback now does real CSRF: constant-time state compare with reject-on-mismatch
- Profile switching now actually affects subsequent commands (`LoadCredentials` is profile-aware)
- `ff alias run` uses `os.Executable()` so it works regardless of how the CLI was built
- `ff fci import` generates real working `fetch()` with path-param interpolation, query string and JSON body, not a `// TODO: call METHOD PATH` stub
- AWS provider detection typo `akiah_` removed
- TUI Enter now actually execs the highlighted command via `tea.ExecProcess` (was quit-only)

### Changed

- `ff fmt` uses a real JSONC parser that preserves comments above keys; canonical field list narrowed to fields that exist on `Manifest`
- Secret-detection regexes tightened: Discord now requires the 3-segment bot token shape; all use `\b` word boundaries
- Compile python / rust / go all use one consistent `-v` sourced from the global `VerboseMode`
- `parseEnvBytes` handles multi-line quoted values and preserves `#!`-style shebangs
- `dev:reset` / `dev:clean` colon-syntax commands kept as aliases of proper `dev reset` / `dev clean` subcommands

## v1.1.1 — 2026-07-24 (upstream)

### New Commands

- **`ff fci` (alias `ff implant`)** — capability implant suite:
  - `init` — Initialize a new implant
  - `build` — Build an implant from source
  - `sign` — Sign an implant
  - `publish` — Publish an implant
  - `validate` — Validate an implant manifest
  - `list` — List available implants
  - `diff` — Compare implant versions

### Bug Fixes

- Fixed homebrew tap URL from `functionfly/tap` to `functionfly/homebrew-tap`
- Fixed GitHub URLs from `functionfly/fly` to `functionfly/ff-cli`

---

## v1.1.0 — 2026-07-01 (upstream)

### New Commands

- **`ff list`** — List all deployed functions with `--all` flag
- **`ff search`** — Search the public function registry by keyword, runtime, or tag
- **`ff run`** — Execute a deployed function directly from the CLI (`--input`, `--file`, `--method`, `--header`)
- **`ff delete`** — Delete a deployed function with confirmation prompt
- **`ff function info`** — Show detailed function metadata and configuration
- **`ff analytics`** — Rich analytics with period comparison and dimension breakdown (`--period`, `--compare`, `--dimension`)
- **`ff exec-history`** — View past function executions with status and latency filtering
- **`ff embed`** — Generate SDK code snippets for calling a function in multiple languages (`--lang`)
- **`ff dna`** — View function DNA, mutations, and variant lineage
- **`ff trust`** — View trust scores and verify function integrity
- **`ff time-machine`** — Replay and inspect past function states (`list`, `replay`, `diff`, `inspect`)
- **`ff state`** — Function state KV store with full CRUD (`list`, `get`, `set`, `delete`, `clear`, `export`, `import`)
- **`ff user`** — Manage user profile (`show`, `update`, `settings`)
- **`ff billing`** — Manage billing and plan (`show`, `upgrade`, `downgrade`, `usage`)
- **`ff apps`** — Manage applications (`list`, `create`, `get`, `update`, `delete`)
- **`ff api-keys`** — Manage API keys for CI/CD (`list`, `create`, `rotate`, `revoke`)
- **`ff notify`** — Webhook notification management (`list`, `create`, `update`, `delete`, `test`)

### Enhanced Commands

- **`ff deploy`** — `--env-file <path>` applies env vars before publishing, `--canary <N>` starts a canary deployment, `--dry-run` validates without publishing, `--skip-type-check` skips TypeScript type checking
- **`ff env`** — New subcommands: `apply` (set env vars from a `.env` file) and `import` (JSON or shell format)
- **`ff logs`** — New filtering options: `--level`, `--request-id`, `--since`
- **`ff login`** — Simplified OAuth flow (removed invite-code requirement)

### Vault (Enterprise Secrets Management)

The encrypted secrets vault includes subcommand groups:

- **`ff vault secrets`** — Full secret lifecycle (create, rotate, bulk-delete, export)
- **`ff vault tokens`** — Access token management for secrets
- **`ff vault versions`** — Secret version history with diff and rollback
- **`ff vault audit`** — Audit log querying and export (JSON, CSV, CEF)
- **`ff vault namespaces`** — Organize secrets into hierarchical namespaces
- **`ff vault dynamic`** — On-demand database credentials with lease management
- **`ff vault shares`** — Cross-tenant secret sharing with permission controls
- **`ff vault rbac`** — Role-based access control for vault operations
- **`ff vault config`** — Security configuration (MFA, SSO, break-glass, escrow, cache)

### Global Changes

- Added `--yes` / `-y` flag to skip confirmation prompts on all commands
- All new commands support `--json` output for CI/CD integration

### Bug Fixes

- Fixed `ff login` OAuth flow — switched from POST to GET for `/auth/oauth/url`
- Fixed install script handling goreleaser-wrapped directory structure
- Replaced deprecated `wasm32-wasi` target with `wasm32-wasip1` in CI
- Fixed Windows test compatibility for permissions, timeout, and credentials
- Fixed install script URL construction for darwin/windows archives
- Updated GitHub Actions for Node 24 support

### Infrastructure

- Added native bundler for improved build performance
- Expanded dependency detection in the bundler system

---

## 1.2.0 (2026-04-12)

### Added

- `ff config set KEY=VALUE` to set config values via CLI
- `ff env apply` to set environment variables from a .env file
- `--dry-run` flag on `ff env set`, `ff env unset`, and `ff env apply`
- `-y/--yes` global flag to skip all confirmation prompts (CI-safe)
- Persistent `--yes/-y` flag to auto-confirm deploy, publish, logout, and env operations

### Changed

- Renamed `--format` shorthand from `-o` to `-m` to avoid conflicts with subcommands

### Fixed

- Spinners now fall back gracefully in headless/non-TTY environments
- `--dry-run` for env commands no longer requires credentials
- Bash completion now works (fixed duplicate -o shorthand conflict)

## 1.1.0 (2026-04-01)

### Added

- `ff doctor` command for environment diagnostics
- Automatic retry with exponential backoff for transient API errors (429, 5xx)
- `--json` flag on `ff version` for machine-readable output
- `ff changelog` command to view release notes from the CLI

### Changed

- API client now retries failed requests up to 3 times with backoff
- Improved error messages for server-side failures

## 1.0.0 (2026-03-15)

### Added

- Initial public release of the FunctionFly CLI
- `ff login` with OAuth and dev-mode authentication
- `ff init` with templates (hello-world, http-api, cron-job, webhook)
- `ff dev` local development server with file watching
- `ff publish` to publish functions to the registry
- `ff deploy` with environment aliasing and canary deployments
- `ff canary` for gradual traffic rollout management
- `ff schedule` for cron-based function execution
- `ff test`, `ff stats`, `ff logs`, `ff health`
- `ff rollback` to revert to a previous function version
- `ff env` and `ff secrets` management
- `ff completion` for bash, zsh, fish, and powershell
- OS keychain credential storage with file fallback
