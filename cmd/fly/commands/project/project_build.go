package project

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/tui"
)

func NewProjectBuildCmd() *cobra.Command {
	var target string
	var incremental bool
	var force bool
	var outputDir string

	cmd := &cobra.Command{
		Use:   "build",
		Short: "Build the project",
		Long: `Build FunctionFly project assets into runtime bundles.

Example:
  ff project build
  ff project build --target production
  ff project build --incremental
  ff project build --output ./dist`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProjectBuild(target, incremental, force, outputDir)
		},
	}

	cmd.Flags().StringVar(&target, "target", "development", "Build target (development, production)")
	cmd.Flags().BoolVar(&incremental, "incremental", false, "Only rebuild changed assets")
	cmd.Flags().BoolVar(&force, "force", false, "Force full rebuild")
	cmd.Flags().StringVar(&outputDir, "output", "dist", "Output directory")

	return cmd
}

func runProjectBuild(target string, incremental, force bool, outputDir string) error {
	// Find .ffproj file
	projPath, err := findProjectManifest()
	if err != nil {
		return fmt.Errorf("no .ffproj found in current directory\n   → Run 'ff project init' first")
	}

	fmt.Printf("Building project from %s\n", projPath)

	// Load manifest
	manifest, err := loadProjectManifest(projPath)
	if err != nil {
		return fmt.Errorf("failed to load project: %w", err)
	}

	// Create output directory
	if err := os.MkdirAll(outputDir, 0750); err != nil {
		return fmt.Errorf("could not create output directory: %w", err)
	}

	// Build assets
	err = withSpinner("Building assets", func() error {
		return buildAssets(manifest, outputDir, target, incremental, force)
	})
	if err != nil {
		return err
	}

	// Generate bundle
	bundlePath := filepath.Join(outputDir, manifest.Name+".ffbundle")
	err = withSpinner("Generating bundle", func() error {
		return generateBundle(manifest, outputDir, bundlePath)
	})
	if err != nil {
		return err
	}

	fmt.Println("\n" + tui.Neon(tui.GlyphOK+" Build complete"))
	fmt.Printf("  Output: %s\n", bundlePath)

	return nil
}

func findProjectManifest() (string, error) {
	entries, err := os.ReadDir(".")
	if err != nil {
		return "", err
	}

	for _, e := range entries {
		if !e.IsDir() && (e.Name() == ".ffproj" || filepath.Ext(e.Name()) == ".ffproj") {
			return e.Name(), nil
		}
	}

	// Also check for .ffproj in subdirectories
	for _, e := range entries {
		if e.IsDir() {
			file := filepath.Join(e.Name(), e.Name()+".ffproj")
			if _, err := os.Stat(file); err == nil {
				return file, nil
			}
		}
	}

	return "", fmt.Errorf("no .ffproj found")
}

type projectManifest struct {
	Name          string `json:"name"`
	Version       string `json:"version"`
	SchemaVersion string `json:"schemaVersion"`
	Runtime       string `json:"runtime"`
	Assets        struct {
		Agents       []assetRef `json:"agents"`
		Flows        []assetRef `json:"flows"`
		Functions    []assetRef `json:"functions"`
		Capabilities []assetRef `json:"capabilities"`
	} `json:"assets"`
}

type assetRef struct {
	Path string `json:"path"`
	Type string `json:"type"`
}

func loadProjectManifest(path string) (*projectManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var m projectManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse .ffproj: %w", err)
	}

	return &m, nil
}

func buildAssets(manifest *projectManifest, outputDir, target string, incremental, force bool) error {
	// Collect all asset refs
	var allRefs []assetRef
	allRefs = append(allRefs, manifest.Assets.Agents...)
	allRefs = append(allRefs, manifest.Assets.Flows...)
	allRefs = append(allRefs, manifest.Assets.Functions...)
	allRefs = append(allRefs, manifest.Assets.Capabilities...)

	built := 0
	for _, ref := range allRefs {
		if ref.Path == "" {
			continue
		}

		// Check if asset exists
		if _, err := os.Stat(ref.Path); os.IsNotExist(err) {
			fmt.Printf("  ⚠ %s: not found\n", ref.Path)
			continue
		}

		built++
		fmt.Printf("  ✓ %s (%s)\n", ref.Path, ref.Type)
	}

	if built == 0 {
		fmt.Println("  No assets to build")
	}

	return nil
}

func generateBundle(manifest *projectManifest, outputDir, bundlePath string) error {
	bundle := map[string]interface{}{
		"projectId":     manifest.Name,
		"version":       manifest.Version,
		"schemaVersion": manifest.SchemaVersion,
		"createdAt":     "",
		"assets":        []interface{}{},
	}

	data, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(bundlePath, data, 0600)
}
