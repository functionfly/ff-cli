package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	project "github.com/functionfly/ff-cli/cmd/fly/commands/project"
	"github.com/functionfly/ff-cli/internal/version"
)

func NewRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "ff",
		Short: "FunctionFly CLI — publish functions to the global edge",
		Long: `ff is the FunctionFly developer CLI.

Go from idea → global API in under 60 seconds.

  ff login              Authenticate with FunctionFly
  ff init <name>        Scaffold a new function project (.fn/ directory)
  ff dev                Run function locally
  ff build              Build .fn/ directory to .ffn binary
  ff validate           Validate manifest.yaml
  ff inspect            Inspect compiled .ffn header
  ff migrate            Convert legacy .fn binary to .fn/ directory
  ff pack               Package .ffn artifacts into .ffpkg
  ff unpack             Unpack .ffpkg distribution
  ff publish            Publish function to the registry
  ff deploy --env       Publish and promote to staging or production
  ff deploy --canary N  Publish and start a canary at N% traffic
  ff canary             Manage canary deployments
  ff test               Test your deployed function
  ff health             Check deployed function health
  ff update <bump>      Bump function version
  ff stats              View usage statistics
  ff registry           Discover, install, and deploy registry packages
  ff logs               Stream live execution logs
  ff rollback           Roll back to a previous version
  ff env                Manage environment variables
  ff secrets            Manage secrets
  ff trust              Manage trust, attestations, and verification
  ff vault              Manage the encrypted secrets vault
  ff sec                Security manifest commands (.ffsec, .ffbin, .ffpolicy)
  ff project            Manage FunctionFly projects (.ffproj)
  ff tui                Launch the interactive neon dashboard
  ff status             List every deployed function for the current user
  ff function info      Detailed function information
  ff diff               Compare function versions or environments
  ff exec-history       View past function executions
  ff analytics          Rich analytics beyond basic stats
  ff notify             Webhook and notification management
  ff dna                View function DNA, mutations, variants
  ff time-machine       Replay and inspect past function states
  ff embed              Generate SDK snippets for a function
  ff state              Manage function state fabric
  ff billing            Manage billing and plan
  ff user               Manage user profile
  ff api-keys           Manage API keys for CI/CD
  ff apps               Manage applications
  ff run                Execute a deployed function
  ff search             Search the public function registry
  ff list               List deployed functions
  ff delete             Delete a deployed function
  ff fci                Manage capability implants (alias: implant)
  ff api <METHOD> <PATH>
                       Call any FunctionFly API route (raw escape hatch)
  ff whoami             Show current logged-in user
   ff logout             Clear stored credentials
   ff completion         Generate shell completion scripts

See https://github.com/functionfly/functionfly/blob/main/docs/FFN_FORMAT.md
for the full .fn → .ffn → .ffpkg format specification.`,
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	// Add --version flag (Cobra's built-in version support)
	root.Version = version.Short()

	// Add persistent flags for debug/verbose/trace modes
	// These are available to all subcommands
	root.PersistentFlags().BoolVar(&DebugMode, "debug", false, "Enable full debug output")
	root.PersistentFlags().BoolVarP(&VerboseMode, "verbose", "v", false, "Enable verbose API calls")
	root.PersistentFlags().BoolVar(&TraceMode, "trace", false, "Enable HTTP trace with request/response bodies")
	root.PersistentFlags().StringVarP(&OutputFormat, "format", "o", "table", "Output format: table, json, csv")
	root.PersistentFlags().BoolVarP(&YesMode, "yes", "y", false, "Skip all confirmation prompts and answer yes automatically")
	root.PersistentFlags().BoolVar(&NoInputMode, "no-input", false, "Disable all interactive prompts (CI mode)")
	root.PersistentFlags().StringVar(&CLIProfileName, "profile", "", "Use the named profile for this invocation (overrides the active profile)")

	// Set up persistent pre-run to handle debug mode
	root.PersistentPreRun = func(cmd *cobra.Command, args []string) {
		if DebugMode {
			Debug("Debug mode enabled")
			Debug("Version: %s", version.Info())
		}
		// Apply any active profile's API URL so every downstream command
		// (status, deploy, etc.) sees the right endpoint. The token is
		// resolved from the keychain by LoadCredentials and is never copied
		// into the process environment.
		ApplyProfileToCredentials()
	}

	// Add version command
	root.AddCommand(NewVersionCmd())

	// ff project lives in its own subpackage
	projectCmd := project.NewProjectCmd()

	root.AddCommand(
		NewLoginCmd(),
		NewWhoamiCmd(), NewLogoutCmd(),
		NewAuthRefreshCmd(),
		NewConfigCmd(),
		NewSelfUpdateCmd(),
		NewInitCmd(),
		NewDevCmd(),
		NewDevResetCmd(),
		NewDevCleanCmd(),
		NewPublishCmd(),
		NewDeployCmd(),
		NewRegistryCmd(),
		NewPublishBatchCmd(),
		NewManifestCmd(),
		NewTestCmd(),
		NewUpdateCmd(),
		NewListCmd(),
		NewDeleteCmd(),
		NewSearchCmd(),
		NewRunCmd(),
		NewEmbedCmd(),
		NewDNACmd(),
		NewTimeMachineCmd(),
		NewExecHistoryCmd(),
		NewDiffCmd(),
		NewTrustCmd(),
		NewStatsCmd(),
		NewAnalyticsCmd(),
		NewLogsCmd(),
		NewRollbackCmd(),
		NewHealthCmd(),
		NewCanaryCmd(),
		NewEnvCmd(),
		NewSecretsCmd(),
		NewVaultCmd(),
		NewScheduleCmd(),
		NotifyCmd(),
		NewDreCmd(),
		NewCompletionCmd(root),
		NewCompletionsAliasCmd(root),
		NewDoctorCmd(),
		NewChangelogCmd(),
		BackendCmd(),
		AppsCmd(),
		APIKeysCmd(),
		FunctionCmd(),
		StateCmd(),
		BillingCmd(),
		UserCmd(),
		FlypyCmd(),
		CompileCmd(),
		NewFCICmd(),
		NewAgentCmd(),
		NewSecCmd(),
		projectCmd,
		NewTuiCmd(),
		NewSplashCmd(),
		NewBuildCmd(),
		NewValidateCmd(),
		NewInspectCmd(),
		NewMigrateCmd(),
		NewPackCmd(),
		NewUnpackCmd(),
		NewInstallRuntimesCmd(),
		NewRuntimesCmd(),
		NewProfileCmd(),
		NewUseCmd(),
		NewAliasCmd(),
		NewStatusCmd(),
		NewFmtCmd(),
		NewOpenCmd(),
		NewAPICommand(),
	)

	return root
}

// NewVersionCmd creates the version command.
func NewVersionCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Show the ff CLI version",
		Long: `Show version information for the ff CLI.

This displays the semantic version, git commit hash, and build date.
Use this to verify which version of ff you have installed.`,
		Example: `  ff version
  ff version --short  # Show only version number
  ff version --json   # Output as JSON
  ff --format json version  # Honors global --format`,
		Run: func(cmd *cobra.Command, args []string) {
			short, _ := cmd.Flags().GetBool("short")
			asJSON, _ := cmd.Flags().GetBool("json")
			// Honor the global --format flag too: `ff --format json version` should print JSON.
			if !asJSON {
				asJSON = WantJSON()
			}
			if short {
				fmt.Println(version.Short())
			} else if asJSON {
				printJSON(map[string]interface{}{
					"version": version.Version,
					"commit":  version.Commit,
					"date":    version.Date,
				})
			} else {
				PrintVersion()
			}
		},
	}
	cmd.Flags().Bool("short", false, "Show only version number")
	cmd.Flags().Bool("json", false, "Output as JSON")

	return cmd
}

// GetVersion returns the current CLI version string.
