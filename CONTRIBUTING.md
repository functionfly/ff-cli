# Contributing to FunctionFly CLI

Thanks for your interest in contributing to `ff-cli`! This guide covers everything you need to get started.

## Prerequisites

- Go 1.26 or later
- Git
- golangci-lint (for linting)

Optional (for integration tests):
- Rust toolchain with `wasm32-wasi` target
- Node.js / npm

## Getting Started

```bash
git clone https://github.com/functionfly/ff-cli.git
cd ff-cli
go mod download
go build -o ff ./cmd/fly
```

Run the binary:

```bash
./ff --help
```

## Running Tests

```bash
# Unit tests (fast, CI runs these)
go test -timeout 60s ./...

# Integration tests (slower, requires Rust/npm)
go test -v -timeout 600s -tags integration ./...
```

## Linting

```bash
golangci-lint run --timeout=5m
```

The CI runs the same lint check on every PR.

## Project Structure

```
cmd/fly/
  main.go            Entry point
  commands/          All CLI commands (single package)
    root.go          Root command + command registration
    api.go           HTTP API client
    credentials.go   Keychain + file credential storage
    config.go        Global CLI config (~/.ff/)
    errors.go        Error types + exit codes
    ...
internal/
  cli/               Shared HTTP client, config, credentials, history
  manifest/          manifest.yaml / functionfly.jsonc parsing
  version/           Build version injection
  bundler/           TypeScript/JS/Python/WASM bundling
  flypy/             FlyPy Python-to-Wasm compiler
  localbuild/        Local build pipeline and .fn artifact codec
  devserver/         Local dev server for ff dev
  testing/           Test runner and validator
  securitymanifest/  Security manifest encode/decode/sign
  telemetry/         Telemetry event types and pluggable sink
  tui/               Interactive terminal dashboard styling
  watcher/           File watcher for hot reload
  childenv/          Environment scrubbing for child processes
  implant/           Capability implant (FCI) packaging
```

## Adding a New Command

1. Create a new file in `cmd/fly/commands/` (e.g. `mycommand.go`).
2. Define a `NewMyCmd() *cobra.Command` function.
3. Register it in `root.go` inside `NewRootCmd()`.
4. Add tests in `mycommand_test.go`.
5. Run `go vet ./cmd/fly/commands/` and `go test`.

## Code Style

- Follow standard Go conventions (`gofmt`, `go vet`).
- No comments in code unless asked (per project convention).
- Use `fmt.Errorf("...: %w", err)` for error wrapping.
- User-facing errors should include a hint (e.g. "Run 'ff login' to authenticate").
- Use `printJSON()` for `--json` output and `WantJSON()` for `--format json`.

## Commit Messages

Follow [Conventional Commits](https://www.conventionalcommits.org/):

```
feat: add fly schedule trigger command
fix: correct URL encoding in log query params
docs: update README install instructions
chore: bump dependencies
```

This drives the automated changelog in GoReleaser releases.

## Pull Requests

1. Fork the repo and create a feature branch from `main`.
2. Make your changes with clear, conventional commit messages.
3. Ensure `go vet`, `go test`, and `golangci-lint` pass locally.
4. Open a PR against `main` with a description of the change.

## Releasing

Releases are cut from `main`; see the [README](README.md#release-process) for
the full checklist. In short:

1. Update `CHANGELOG.md` (`Unreleased` → `vX.Y.Z — YYYY-MM-DD`) and merge the
   PR once CI and CodeQL are green (`main` is protected).
2. Tag the merge commit and push the tag:

   ```bash
   git tag vX.Y.Z
   git push origin vX.Y.Z
   ```

Pushing the tag runs `.github/workflows/release.yml` on the self-hosted Linux
runner: `Pre-release Tests` (`go test -race`, `go vet`), then GoReleaser
builds linux/darwin/windows binaries, creates `.deb`/`.rpm`/`.apk` packages,
signs `checksums.txt` with cosign keyless OIDC, updates the Homebrew cask in
`functionfly/homebrew-tap`, and publishes the GitHub release.

Repository secrets used by the release job:

- `HOMEBREW_TAP_GITHUB_TOKEN` — required; needs push access to
  `functionfly/homebrew-tap`. The workflow checks this before building.
- `MACOS_SIGN_P12`, `MACOS_SIGN_PASSWORD`, `MACOS_NOTARY_KEY`,
  `MACOS_NOTARY_KEY_ID`, `MACOS_NOTARY_ISSUER_ID` — optional; enable macOS
  Developer ID signing and notarization. When unset, the macOS binaries are
  unsigned (the release still succeeds).
- Windows Authenticode signing is not wired yet; Windows binaries are
  unsigned until a certificate or Azure Trusted Signing account is set up.

After the workflow succeeds, verify the release assets (`checksums.txt.sig`
and `.pem` present), the Homebrew cask version, `scripts/install.sh`, and
`ff self-update`.

## License

By contributing, you agree that your contributions will be licensed under the Apache 2.0 License.
