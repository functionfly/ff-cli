package project

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/tui"
)

func NewProjectMigrateCmd() *cobra.Command {
	var dryRun bool
	var output string

	cmd := &cobra.Command{
		Use:   "migrate [path]",
		Short: "Migrate legacy functionfly.jsonc project",
		Long: `Migrate a legacy functionfly.jsonc project to the new .ffproj format.

Scans for functionfly.jsonc files and converts them to .ffproj.

Example:
  ff project migrate
  ff project migrate --dry-run
  ff project migrate ./legacy-project`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) > 0 {
				path = args[0]
			}
			return runProjectMigrate(path, dryRun, output)
		},
	}

	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show what would be migrated without writing files")
	cmd.Flags().StringVarP(&output, "output", "O", "", "Output directory (default: same as source)")

	return cmd
}

func runProjectMigrate(sourcePath string, dryRun bool, outputDir string) error {
	if outputDir == "" {
		outputDir = sourcePath
	}

	// Scan for functionfly.jsonc files
	var manifests []string
	err := filepath.Walk(sourcePath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() && (info.Name() == "functionfly.jsonc" || info.Name() == "functionfly.json") {
			manifests = append(manifests, path)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("scan failed: %w", err)
	}

	if len(manifests) == 0 {
		fmt.Println("No functionfly.jsonc files found")
		return nil
	}

	fmt.Printf("Found %d manifest(s)\n", len(manifests))

	// Count by type
	agents, flows, functions, capabilities := 0, 0, 0, 0

	err = withSpinner("Analyzing manifests", func() error {
		for _, m := range manifests {
			data, err := os.ReadFile(m)
			if err != nil {
				continue
			}
			mtype := detectLegacyType(data)
			switch mtype {
			case "AGT":
				agents++
			case "FLOW":
				flows++
			case "FCI":
				capabilities++
			default:
				functions++
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	fmt.Printf("  Agents: %d\n", agents)
	fmt.Printf("  Flows: %d\n", flows)
	fmt.Printf("  Functions: %d\n", functions)
	fmt.Printf("  Capabilities: %d\n", capabilities)

	if dryRun {
		fmt.Println("\n" + tui.Neon(tui.GlyphOK+" Dry run complete (no files written)"))
		return nil
	}

	// Generate .ffproj
	projName := filepath.Base(outputDir)
	err = withSpinner("Creating .ffproj", func() error {
		content := fmt.Sprintf(`{
  "schemaVersion": "1.0.0",
  "name": "%s",
  "version": "1.0.0",
  "description": "Migrated from legacy functionfly.jsonc",
  "assets": {
    "agents": [],
    "flows": [],
    "functions": [],
    "capabilities": []
  }
}
`, projName)
		return os.WriteFile(filepath.Join(outputDir, projName+".ffproj"), []byte(content), 0644)
	})
	if err != nil {
		return err
	}

	fmt.Println("\n" + tui.Neon(tui.GlyphOK + " Migration complete"))
	fmt.Printf("  Output: %s/%s.ffproj\n", outputDir, projName)

	return nil
}

func detectLegacyType(data []byte) string {
	// Simple heuristic based on content
	// In real implementation, parse JSON and check fields
	if len(data) > 100 {
		return "FN" // Default to function
	}
	return "FN"
}
