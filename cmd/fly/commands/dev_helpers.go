package commands

import (
	"fmt"
	"os"
	"path/filepath"
	goRuntime "runtime"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/devserver"
	"github.com/functionfly/ff-cli/internal/devserver/runtime"
)

func NewDevResetCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "dev:reset",
		Aliases: []string{"dev reset", "reset"},
		Short:   "Clear local dev state (KV store and logs)",
		Long: `Reset the local development state including:
- KV store data
- Execution logs
- Secret cache

This does NOT remove the local registry. Use 'ff dev clean' for a full reset.`,
		Example: `  ff dev reset
  ff dev:reset   (deprecated alias)`,
		RunE: func(cmd *cobra.Command, args []string) error {
			dataDir := getDevDataDir("")
			if err := devserver.ResetDevState(dataDir); err != nil {
				return fmt.Errorf("failed to reset dev state: %w", err)
			}
			fmt.Println("✓ Dev state reset successfully")
			return nil
		},
	}
}

func NewDevCleanCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "dev:clean",
		Aliases: []string{"dev clean", "clean"},
		Short:   "Full reset including local registry",
		Long: `Complete reset of all local development state:
- KV store data
- Execution logs
- Secret cache
- Local registry (~/.ff/local-registry)`,
		Example: `  ff dev clean
  ff dev:clean   (deprecated alias)`,
		RunE: func(cmd *cobra.Command, args []string) error {
			dataDir := getDevDataDir("")
			if err := devserver.CleanDevState(dataDir); err != nil {
				return fmt.Errorf("failed to clean dev state: %w", err)
			}
			fmt.Println("✓ Dev state cleaned successfully")
			return nil
		},
	}
}

func NewInstallRuntimesCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "install-runtimes",
		Short: "Install missing runtimes interactively",
		Long: `Check for missing runtimes and provide installation guidance.

Supported runtimes:
- Python 3.12 (python-light)
- Node.js 22 (node22-typescript)
- Bun
- Deno
- tsx (TypeScript executor)`,
		Example: `  ff install-runtimes`,
		RunE: func(cmd *cobra.Command, args []string) error {
			checks := runtime.CheckAll()

			fmt.Println("FunctionFly Runtime Installer")
			fmt.Println()
			fmt.Printf("Detected OS: %s\n", goRuntime.GOOS)
			fmt.Println()
			fmt.Println("Checking runtimes...")
			fmt.Println()

			missing := false
			for _, c := range checks {
				if c.Found {
					fmt.Printf("  ✓ %s (installed)\n", c.Name)
				} else {
					missing = true
					fmt.Printf("  ✗ %s (not found)\n", c.Name)
					fmt.Printf("    Install: %s\n", c.Install)
				}
			}

			if !missing {
				fmt.Println()
				fmt.Println("All runtimes are already installed!")
			} else {
				fmt.Println()
				fmt.Println("Some runtimes are missing. Install them to enable full local development.")
				fmt.Println("Run the install commands above or see https://functionfly.com/docs/runtimes")
			}
			return nil
		},
	}
}

var _ = goRuntime.GOOS

func getDevDataDir(functionName string) string {
	baseDir := os.Getenv("FF_DEV_DATA_DIR")
	if baseDir == "" {
		baseDir = filepath.Join(os.Getenv("HOME"), ".ff", "devserver")
	}
	if functionName != "" {
		return filepath.Join(baseDir, functionName)
	}
	return baseDir
}
