package commands

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// ChangelogEntry represents a single changelog entry.
type ChangelogEntry struct {
	Version string   `json:"version"`
	Date    string   `json:"date,omitempty"`
	Changes []Change `json:"changes"`
}

type Change struct {
	Category string `json:"category"` // "added", "changed", "fixed", "removed", "deprecated"
	Summary  string `json:"summary"`
}

func NewChangelogCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "changelog",
		Short: "Show the CLI changelog",
		Long: `Display the release changelog for the FunctionFly CLI.

Shows a structured list of changes grouped by version, including
new features, bug fixes, breaking changes, and deprecations.`,
		Example: "  ff changelog\n  ff changelog --json",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runChangelog(asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runChangelog(asJSON bool) error {
	entries := getChangelogEntries()

	if asJSON || WantJSON() {
		printJSON(entries)
		return nil
	}

	for _, entry := range entries {
		fmt.Printf("## %s", entry.Version)
		if entry.Date != "" {
			fmt.Printf(" (%s)", entry.Date)
		}
		fmt.Println()

		grouped := groupByCategory(entry.Changes)
		for _, cat := range []string{"added", "changed", "fixed", "removed", "deprecated"} {
			changes, ok := grouped[cat]
			if !ok {
				continue
			}
			fmt.Printf("\n### %s\n", capitalize(cat))
			for _, c := range changes {
				fmt.Printf("  - %s\n", c.Summary)
			}
		}
		fmt.Println()
	}

	return nil
}

func groupByCategory(changes []Change) map[string][]Change {
	grouped := make(map[string][]Change)
	for _, c := range changes {
		grouped[c.Category] = append(grouped[c.Category], c)
	}
	return grouped
}

func capitalize(s string) string {
	if len(s) == 0 {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func getChangelogEntries() []ChangelogEntry {
	return []ChangelogEntry{
		{
			Version: "2.0.0",
			Date:    "2026-09-07",
			Changes: []Change{
				{Category: "added", Summary: "New `ff status` command (kubectl-style list of every deployed function)"},
				{Category: "added", Summary: "New `ff alias set/list/run/unset` with `~/.ff/aliases.yaml`"},
				{Category: "added", Summary: "New `ff fmt <manifest>` — comment-preserving canonicalizer with `--check` for CI"},
				{Category: "added", Summary: "New `ff diff <a@v1> <a@v2>` and `ff diff env <a> <b>`"},
				{Category: "added", Summary: "New `ff open <author/name>` and `ff browse` (browser launcher)"},
				{Category: "added", Summary: "New `ff profile` subcommands + `ff use <name>` + global `--profile` flag"},
				{Category: "added", Summary: "New `ff compile go` alongside python and rust"},
				{Category: "added", Summary: "`ff fci remove` and `ff fci update` (refresh + rebuild cycle)"},
				{Category: "added", Summary: "`ff canary pause` / `ff canary resume`"},
				{Category: "added", Summary: "`ff schedule enable` / `ff schedule disable`"},
				{Category: "added", Summary: "`ff trust revoke` (with required `--reason`)"},
				{Category: "added", Summary: "`ff secrets get` (raw/json/redacted), `ff secrets audit`, `ff secrets export`"},
				{Category: "added", Summary: "`ff secrets create` now reads via masked terminal / `--from-stdin` / `--from-file` and posts to vault API"},
				{Category: "added", Summary: "`ff secrets inject` fetches decrypted env from vault (env/json/shell output)"},
				{Category: "added", Summary: "New `ff splash` command and richer retro-cyberpunk TUI banner"},
				{Category: "added", Summary: "Global `--no-input` flag for CI mode (skips all interactive prompts)"},
				{Category: "added", Summary: "Profile-store honours `FF_HOME` for sandboxes; history.jsonl is auto-written on every command"},
				{Category: "added", Summary: "TUI live-features: deployments, error toast, live help from cobra tree, mouse-clickable tabs, real history feed"},
				{Category: "added", Summary: "Many missing flags added: `ff health --interval --threshold`, `ff stats --period --by`, `ff logs --grep --region --from`, `ff rollback --to --message`, `ff publish/deploy --message`, `ff inspect --json`, `ff build --verbose`, `ff migrate --dry-run`, `ff unpack --list`, `ff self-update --check --prerelease`, `ff canary start --webhook`"},
				{Category: "fixed", Summary: "`ff completion` no longer panics (fixed all `-m` / `-o` / `-v` shorthand collisions)"},
				{Category: "fixed", Summary: "OAuth callback now does real CSRF: constant-time state compare with reject-on-mismatch"},
				{Category: "fixed", Summary: "Profile switching now actually affects subsequent commands (LoadCredentials is profile-aware)"},
				{Category: "fixed", Summary: "`ff alias run` uses `os.Executable()` so it works regardless of how the CLI was built"},
				{Category: "fixed", Summary: "`ff fci import` generates real working fetch() with path-param interpolation / query / JSON body, not a TODO stub"},
				{Category: "fixed", Summary: "AWS provider detection typo `akiah_` removed"},
				{Category: "fixed", Summary: "TUI Enter now actually execs the highlighted command via tea.ExecProcess (was quit-only)"},
				{Category: "changed", Summary: "`ff fmt` uses a real JSONC parser that preserves comments above keys; canonical field list narrowed to fields that exist on `Manifest`"},
				{Category: "changed", Summary: "Secret-detection regexes tightened: Discord now requires the 3-segment bot token shape; all use `\\b` word boundaries"},
				{Category: "changed", Summary: "Compile python / rust / go all use one consistent `-v` sourced from the global `VerboseMode`"},
				{Category: "changed", Summary: "`parseEnvBytes` handles multi-line quoted values and preserves `#!`-style shebangs"},
				{Category: "changed", Summary: "`dev:reset` / `dev:clean` colon-syntax commands kept as aliases of proper `dev reset` / `dev clean` subcommands"},
			},
		},
		{
			Version: "1.2.0",
			Date:    "2026-04-12",
			Changes: []Change{
				{Category: "added", Summary: "`ff config set KEY=VALUE` to set config values via CLI"},
				{Category: "added", Summary: "`ff env apply` to set environment variables from a .env file"},
				{Category: "added", Summary: "`--dry-run` flag on `ff env set`, `ff env unset`, and `ff env apply`"},
				{Category: "added", Summary: "`-y/--yes` global flag to skip all confirmation prompts (CI-safe)"},
				{Category: "added", Summary: "Persistent `--yes/-y` flag to auto-confirm deploy, publish, logout, and env operations"},
				{Category: "fixed", Summary: "Spinners now fall back gracefully in headless/non-TTY environments"},
				{Category: "fixed", Summary: "`--dry-run` for env commands no longer requires credentials"},
				{Category: "fixed", Summary: "Bash completion now works (fixed duplicate -o shorthand conflict)"},
				{Category: "changed", Summary: "Renamed `--format` shorthand from `-o` to `-m` to avoid conflicts with subcommands"},
			},
		},
		{
			Version: "1.1.0",
			Date:    "2026-04-01",
			Changes: []Change{
				{Category: "added", Summary: "`ff doctor` command for environment diagnostics"},
				{Category: "added", Summary: "Automatic retry with exponential backoff for transient API errors (429, 5xx)"},
				{Category: "added", Summary: "`--json` flag on `ff version` for machine-readable output"},
				{Category: "added", Summary: "`ff changelog` command to view release notes from the CLI"},
				{Category: "changed", Summary: "API client now retries failed requests up to 3 times with backoff"},
				{Category: "changed", Summary: "Improved error messages for server-side failures"},
			},
		},
		{
			Version: "1.0.0",
			Date:    "2026-03-15",
			Changes: []Change{
				{Category: "added", Summary: "Initial public release of the FunctionFly CLI"},
				{Category: "added", Summary: "`ff login` with OAuth and dev-mode authentication"},
				{Category: "added", Summary: "`ff init` with templates (hello-world, http-api, cron-job, webhook)"},
				{Category: "added", Summary: "`ff dev` local development server with file watching"},
				{Category: "added", Summary: "`ff publish` to publish functions to the registry"},
				{Category: "added", Summary: "`ff deploy` with environment aliasing and canary deployments"},
				{Category: "added", Summary: "`ff canary` for gradual traffic rollout management"},
				{Category: "added", Summary: "`ff schedule` for cron-based function execution"},
				{Category: "added", Summary: "`ff test`, `ff stats`, `ff logs`, `ff health`"},
				{Category: "added", Summary: "`ff rollback` to revert to a previous function version"},
				{Category: "added", Summary: "`ff env` and `ff secrets` management"},
				{Category: "added", Summary: "`ff completion` for bash, zsh, fish, and powershell"},
				{Category: "added", Summary: "OS keychain credential storage with file fallback"},
			},
		},
	}
}
