# `ff` — FunctionFly Developer CLI

The `ff` CLI is the primary developer interface for FunctionFly.

## Install and upgrade

- **Install script (Linux/macOS):**  
  `curl -fsSL https://raw.githubusercontent.com/functionfly/ff-cli/main/scripts/install.sh | bash`
- **Homebrew:** `brew tap functionfly/tap && brew install --cask functionfly/tap/ff`
- **From source:** `make build` (binary at `bin/ff`)

Upgrade: run `ff self-update`, or `brew upgrade --cask ff`, or re-run the install script (pin with `VERSION=vX.Y.Z` or `$env:FF_VERSION` if needed). Both installers and `ff self-update` require `cosign` on `PATH` to verify the release signature.

## Quick Start

```bash
ff login                   # Authenticate
ff init my-function        # Scaffold a new function
cd my-function
ff dev                     # Run locally at http://localhost:8787
ff publish                 # Publish to the global registry
ff test                    # Test the deployed function
```

## Configuration

Precedence (highest first):

1. **Environment variables** (`FF_*`)
2. **Global config file** `~/.ff/config.yaml`
3. **Defaults**

| Variable | Description |
|----------|-------------|
| `FF_API_URL` | API base URL (e.g. `https://api.functionfly.com` or `http://localhost:8080`) |
| `FF_API_TIMEOUT` | Request timeout (e.g. `30s`) |
| `FF_TOKEN` | Bearer token (overrides stored credentials) |
| `FF_TELEMETRY` | Set to `0`, `false`, or `no` to force telemetry off (off by default; no remote sink in this release) |
| `FF_CONFIG` | Path to config file (overrides `~/.ff/config.yaml`) |
| `FF_HOME` | State dir for config, credentials, profiles, aliases and history (default `~/.ff`) |

- View current config: `ff config` or `ff config view`
- Reset to defaults: `ff config reset`

Credentials (after login) are stored in the OS keychain by default. On systems without a keychain (headless Linux, CI), `ff` falls back to `~/.ff/credentials.json` with mode `0600` and prints a warning. See the [Security section](../../README.md#security) of the main README for release verification and credential details.

## Commands

### Core

| Command | Description |
|---------|-------------|
| `ff login` | OAuth login (GitHub or Google) |
| `ff whoami` | Show current user |
| `ff logout` | Clear credentials |
| `ff config` | View or reset global config |
| `ff self-update` | Download, verify, and install the latest CLI version (`--check`, `--prerelease`) |
| `ff init <name>` | Scaffold a new function project |
| `ff dev` | Run locally with hot reload |
| `ff publish` | Publish to registry |
| `ff publish --build` | Build then publish |
| `ff test` | Test deployed function |
| `ff update patch` | Bump function version (patch/minor/major) |
| `ff rollback` | Roll back to a previous version (`--version`; previous version by default) |

### Deployment

| Command | Description |
|---------|-------------|
| `ff deploy --env production` | Publish and set the `stable` alias |
| `ff deploy --canary 10` | Publish and start canary at 10% traffic |
| `ff canary` | Manage canary deployments |
| `ff health` | Check deployed function health |
| `ff stats` | View usage statistics (fixed 24-hour window) |
| `ff analytics` | Per-function metrics (latency, retries, cost); `--series --period 24h` for latency series |
| `ff exec-history` | View past function executions (`--function`, `--status`, `--runtime`) |
| `ff logs` | View recent logs (`--tail`; filters run client-side) |
| `ff logs --follow` | Poll for new logs every 3s until Ctrl+C |
| `ff logs --level error` | Filter by log level |
| `ff logs --request-id abc` | Filter by request ID |

### Function Management

| Command | Description |
|---------|-------------|
| `ff list` | List deployed functions |
| `ff search [query]` | Search the public function registry |
| `ff run <author/name>` | Execute a deployed function |
| `ff delete <author/name>` | Delete a deployed function |
| `ff diff` | Compare local vs deployed state |
| `ff function info` | Detailed function information |
| `ff embed` | Generate SDK code snippets |
| `ff dna` | View function DNA provenance and verification (`--evolution`, `--verify`; requires Function DNA to be enabled on your account) |
| `ff trust` | View trust scores and verify integrity |
| `ff time-machine` | Replay and inspect past states |

### Configuration & Secrets

| Command | Description |
|---------|-------------|
| `ff env list/set/get/unset` | Manage environment variables |
| `ff env apply` | Set env vars from a .env file |
| `ff env import` | Import env vars from JSON/shell format |
| `ff secrets list/set/unset` | Manage secrets |
| `ff state list/create/get/set/delete/remove` | Manage tenant state containers and values (`--state` selects the container) |
| `ff schedule` | Manage scheduled executions |
| `ff vault` | Manage the encrypted secrets vault |
| `ff notifications list/unread/read/read-all/archive/delete` | Manage in-app notifications (alias `ff notify`) |

### Account & Billing

| Command | Description |
|---------|-------------|
| `ff user show/update/settings` | Manage user profile |
| `ff billing show/usage/plans/portal/cancel` | Manage billing, usage rollups, plans, Stripe portal and cancellation |
| `ff apps list/create/get/delete` | Manage applications |
| `ff api-keys list/create/rotate/revoke` | Manage API keys |

### Utilities

| Command | Description |
|---------|-------------|
| `ff completion bash/zsh/fish/powershell` | Shell completion |
| `ff doctor` | Run environment diagnostics |
| `ff changelog` | Show the CLI changelog |

## JSON Output

All commands support `--json` for CI/CD:

```bash
ff publish --json
ff stats --json
ff whoami --json
```

## Global Flags

| Flag | Description |
|------|-------------|
| `--debug` | Enable full debug output |
| `--verbose` / `-v` | Enable verbose API calls |
| `--trace` | Enable HTTP trace with request/response bodies |
| `--format` / `-o` | Output format: `table`, `json`, `csv` (default: `table`) |
| `--yes` / `-y` | Skip confirmation prompts |
| `--version` | Show CLI version |
