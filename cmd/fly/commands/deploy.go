package commands

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

// NewDeployCmd creates the `ff deploy` command.
//
// The platform has one live version pointer per function (`latest_version`):
// publishing through POST /v1/registry/publish moves it to the new version.
// `deploy` is publish plus an optional promotion step:
//   - --env production sets the `stable` alias on the published version
//   - --canary N starts a canary at N% traffic (POST /functions/{author}/{name}/canary)
//   - --env-file applies env vars before publishing (PUT /functions/{author}/{name}/env)
//
// There are no per-environment deployments on the platform: `--env staging` (or
// any name other than `production`) is rejected rather than silently sent to the
// version-alias endpoint, which only accepts `latest` and `stable`.
func NewDeployCmd() *cobra.Command {
	var env string
	var canaryPercent int
	var access string
	var force bool
	var dryRun bool
	var asJSON bool
	var skipTypeCheck bool
	var message string
	var envFile string

	cmd := &cobra.Command{
		Use:   "deploy",
		Short: "Publish and promote a function",
		Long: `Publish your function and optionally promote it.

  ff publish already moves the function's live version pointer (latest) to the
  new version. 'ff deploy' adds promotion on top of publishing:

  ff deploy --env production          Publish and set the 'stable' alias
  ff deploy --canary 10               Publish and start a canary at 10% traffic
  ff deploy --env-file .env.prod      Apply env vars before publishing
  ff deploy --dry-run                 Validate and bundle without publishing

  The platform has no staging environment: every published version goes live.
  Use --canary N for a gradual rollout and 'ff canary promote' to finish it.`,
		Example: "  ff deploy --env production\n  ff deploy --env production --message 'Retry fix'\n  ff deploy --canary 10\n  ff deploy --env-file .env.production\n  ff deploy --env production --dry-run",
		RunE: func(cmd *cobra.Command, args []string) error {
			if env == "" && canaryPercent == 0 {
				return fmt.Errorf("specify --env production or --canary <percent>")
			}
			if env != "" && env != "production" {
				return fmt.Errorf("--env %q is not supported: the platform has one live version per function (--env production sets the stable alias). Use --canary N for a staged rollout", env)
			}
			if env != "" && canaryPercent != 0 {
				return fmt.Errorf("--env and --canary cannot be combined in one command")
			}
			if canaryPercent != 0 && (canaryPercent < 1 || canaryPercent > 99) {
				return fmt.Errorf("--canary must be between 1 and 99")
			}
			return runDeploy(env, canaryPercent, access, force, dryRun, asJSON, skipTypeCheck, message, envFile)
		},
	}

	cmd.Flags().StringVar(&env, "env", "", "Target environment: production (publish and set the stable alias)")
	cmd.Flags().IntVar(&canaryPercent, "canary", 0, "Publish and start a canary at this traffic percentage (1–99)")
	cmd.Flags().StringVar(&access, "access", "", "Access level: public or private")
	cmd.Flags().BoolVar(&force, "force", false, "Skip confirmation prompts")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Validate and bundle without publishing")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().BoolVar(&skipTypeCheck, "skip-type-check", false, "Skip TypeScript type checking")
	cmd.Flags().StringVar(&message, "message", "", "Attach a deploy/publish note (visible in registry history)")
	cmd.Flags().StringVar(&envFile, "env-file", "", "Apply env vars from file before publishing (e.g. .env.production)")

	cmd.AddCommand(newDeployStatusCmd())

	return cmd
}

func runDeploy(env string, canaryPercent int, access string, force, dryRun, asJSON, skipTypeCheck bool, message, envFile string) error {
	creds, err := requireAuth()
	if err != nil {
		return err
	}
	manifest, err := LoadManifest("")
	if err != nil {
		return err
	}

	displayLabel := env
	if canaryPercent > 0 {
		displayLabel = fmt.Sprintf("canary@%d%%", canaryPercent)
	}

	if envFile != "" {
		if !dryRun {
			if err := injectEnvFile(envFile, asJSON); err != nil {
				return err
			}
		}
	}

	if !force && !YesMode && IsInteractive() && !asJSON && !WantJSON() {
		confirmed := PromptConfirm(
			fmt.Sprintf("Deploy %s v%s → %s?", manifest.Name, manifest.Version, displayLabel),
			true,
		)
		if !confirmed {
			fmt.Println("Deploy cancelled.")
			return nil
		}
	}

	// Step 1: publish
	if !asJSON && !WantJSON() {
		fmt.Printf("🚀 Publishing %s v%s...\n", manifest.Name, manifest.Version)
	}
	if err := runPublish(access, force, false, dryRun, asJSON, skipTypeCheck, message); err != nil {
		return err
	}
	if dryRun {
		return nil
	}

	author := creds.User.Username
	name := manifest.Name
	version := manifest.Version

	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	// Step 2a: production promotion — set the `stable` alias.
	if env == "production" {
		if !asJSON && !WantJSON() {
			fmt.Printf("\n🏷️  Marking v%s as stable...\n", version)
		}
		var fn struct {
			ID string `json:"id"`
		}
		if err := client.Get(fmt.Sprintf("/v1/functions/%s/%s", author, name), &fn); err != nil {
			return fmt.Errorf("could not look up function: %w", err)
		}
		aliasPath := fmt.Sprintf("/v1/functions/%s/versions/%s/alias/stable", fn.ID, version)
		var aliasResult map[string]interface{}
		if err := client.Post(aliasPath, map[string]interface{}{}, &aliasResult); err != nil {
			return fmt.Errorf("published, but could not mark v%s as stable: %w", version, err)
		}
		if asJSON || WantJSON() {
			payload := map[string]interface{}{
				"function": name, "author": author,
				"version": version, "env": env, "alias": "stable",
			}
			if message != "" {
				payload["message"] = message
			}
			printJSON(payload)
			return nil
		}
		fmt.Printf("✅ %s/%s v%s deployed to production (stable)\n", author, name, version)
		if message != "" {
			fmt.Printf("   note: %s\n", message)
		}
		return nil
	}

	// Step 2b: start canary
	if canaryPercent > 0 {
		if !asJSON && !WantJSON() {
			fmt.Printf("\n🐤 Starting canary at %d%%...\n", canaryPercent)
		}
		req := map[string]interface{}{
			"version":         version,
			"traffic_percent": canaryPercent,
		}
		var canary CanaryConfig
		canaryPath := fmt.Sprintf("/v1/functions/%s/%s/canary", author, name)
		if err := client.Post(canaryPath, req, &canary); err != nil {
			return fmt.Errorf("published but could not start canary: %w\n   → Run: ff canary start --version %s --percent %d", err, version, canaryPercent)
		}
		if asJSON || WantJSON() {
			printJSON(canary)
			return nil
		}
		fmt.Printf("✅ %s/%s v%s deployed as canary (%d%% traffic)\n\n", author, name, version, canaryPercent)
		if message != "" {
			fmt.Printf("note: %s\n\n", message)
		}
		fmt.Printf("Next steps:\n")
		fmt.Printf("  ff canary status               — check metrics\n")
		fmt.Printf("  ff canary promote --percent 50  — increase traffic\n")
		fmt.Printf("  ff canary promote --full         — complete rollout\n")
		fmt.Printf("  ff canary rollback               — revert if issues\n")
	}
	return nil
}

// injectEnvFile reads a .env-style file and merges its variables into the
// function's environment variables via PUT /v1/functions/{author}/{name}/env.
//
// Platform contract (internal/api/handlers/registry/settings.go):
//   - GET returns {"environmentVariables": {"KEY": "value", ...}}
//   - PUT accepts the flat {"KEY": "value", ...} map
func injectEnvFile(envFile string, asJSON bool) error {
	absPath, err := filepath.Abs(envFile)
	if err != nil {
		return fmt.Errorf("could not resolve env file %q: %w", envFile, err)
	}
	f, err := os.Open(absPath)
	if err != nil {
		return fmt.Errorf("could not open env file %s: %w", absPath, err)
	}
	defer f.Close()

	pairs := map[string]string{}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		v = strings.TrimSpace(v)
		if (strings.HasPrefix(v, "\"") && strings.HasSuffix(v, "\"")) ||
			(strings.HasPrefix(v, "'") && strings.HasSuffix(v, "'")) {
			v = v[1 : len(v)-1]
		}
		pairs[key] = v
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("error reading %s: %w", envFile, err)
	}

	if len(pairs) == 0 {
		if !asJSON {
			fmt.Printf("  ⚠️  No variables found in %s\n", envFile)
		}
		return nil
	}

	creds, err := requireAuth()
	if err != nil {
		return err
	}
	manifest, err := LoadManifest("")
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	envPath := fmt.Sprintf("/v1/functions/%s/%s/env", creds.User.Username, manifest.Name)
	var existing struct {
		EnvironmentVariables map[string]string `json:"environmentVariables"`
	}
	if err := client.Get(envPath, &existing); err != nil {
		existing.EnvironmentVariables = map[string]string{}
	}
	if existing.EnvironmentVariables == nil {
		existing.EnvironmentVariables = map[string]string{}
	}
	for k, v := range pairs {
		existing.EnvironmentVariables[k] = v
	}
	if err := client.Put(envPath, existing.EnvironmentVariables, nil); err != nil {
		return fmt.Errorf("could not apply env-file variables: %w", err)
	}

	if !asJSON && !WantJSON() {
		fmt.Printf("  📄 Applied %d variable(s) from %s\n", len(pairs), filepath.Base(envFile))
	}
	return nil
}

// --- deploy status subcommand ---

func newDeployStatusCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "status [author/name]",
		Short: "Show the live version of a deployed function",
		Long: `Display the function's live version as served by the platform.

The platform serves GET /v1/functions/{author}/{name} from the function's
latest (live) version pointer; --json prints the full response.`,
		Example: `  ff deploy status
  ff deploy status alice/my-fn
  ff deploy status --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDeployStatus(args, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runDeployStatus(args []string, asJSON bool) error {
	author, name, err := resolveAuthorName(args)
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	var fn struct {
		ID          string `json:"id"`
		Author      string `json:"author"`
		Name        string `json:"name"`
		Version     string `json:"version"`
		Runtime     string `json:"runtime"`
		Visibility  string `json:"visibility"`
		Description string `json:"description"`
		UpdatedAt   string `json:"updated_at"`
	}
	if err := client.Get(fmt.Sprintf("/v1/functions/%s/%s", author, name), &fn); err != nil {
		return fmt.Errorf("could not fetch function: %w", err)
	}

	if asJSON || WantJSON() {
		printJSON(fn)
		return nil
	}

	fmt.Printf("\n📦 %s/%s — live version\n", author, name)
	fmt.Println(strings.Repeat("─", 55))
	fmt.Printf("  Version:     v%s\n", fn.Version)
	if fn.Runtime != "" {
		fmt.Printf("  Runtime:     %s\n", fn.Runtime)
	}
	if fn.Visibility != "" {
		fmt.Printf("  Visibility:  %s\n", fn.Visibility)
	}
	if fn.UpdatedAt != "" {
		fmt.Printf("  Updated:     %s\n", fn.UpdatedAt)
	}
	fmt.Println()
	return nil
}
