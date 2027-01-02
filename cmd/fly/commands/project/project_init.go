package project

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/tui"
)

func NewProjectInitCmd() *cobra.Command {
	var force bool
	var name string
	var runtime string

	cmd := &cobra.Command{
		Use:   "init",
		Short: "Initialize existing directory as a project",
		Long: `Initialize an existing directory as a FunctionFly project.

Creates a .ffproj file in the current directory.

Example:
  ff project init
  ff project init --name my-project
  ff project init --force`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProjectInit(force, name, runtime)
		},
	}

	cmd.Flags().BoolVarP(&force, "force", "f", false, "Overwrite existing .ffproj")
	cmd.Flags().StringVar(&name, "name", "", "Project name (default: directory name)")
	cmd.Flags().StringVarP(&runtime, "runtime", "r", "node22-typescript", "Default runtime")

	return cmd
}

func runProjectInit(force bool, projectName, runtime string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get current directory: %w", err)
	}

	if projectName == "" {
		projectName = filepath.Base(cwd)
	}

	projPath := projectName + ".ffproj"

	if _, err := os.Stat(projPath); err == nil && !force {
		return fmt.Errorf(".ffproj already exists\n   → Use --force to overwrite")
	}

	// Check if directory has any assets
	entries, err := os.ReadDir(".")
	if err != nil {
		return fmt.Errorf("read directory: %w", err)
	}

	var agents, flows, functions, capabilities int
	for _, e := range entries {
		if e.IsDir() {
			switch e.Name() {
			case "agents":
				agents = countFiles(e.Name(), ".agt")
			case "flows":
				flows = countFiles(e.Name(), ".flow")
			case "functions":
				functions = countFiles(e.Name(), ".fn")
			case "capabilities":
				capabilities = countFiles(e.Name(), ".fci")
			}
		}
	}

	err = withSpinner("Initializing project", func() error {
		content := fmt.Sprintf(`{
  "schemaVersion": "1.0.0",
  "name": "%s",
  "version": "0.1.0",
  "description": "A FunctionFly project",
  "runtime": "%s",
  "assets": {
    "agents": %s,
    "flows": %s,
    "functions": %s,
    "capabilities": %s
  },
  "build": {
    "outputDir": "dist",
    "target": "development"
  }
}
`, projectName, runtime, formatAssetRefs("agents", agents),
			formatAssetRefs("flows", flows),
			formatAssetRefs("functions", functions),
			formatAssetRefs("capabilities", capabilities))

		return os.WriteFile(projPath, []byte(content), 0600)
	})
	if err != nil {
		return err
	}

	fmt.Println("\n" + tui.Neon(tui.GlyphOK+" Initialized "+projectName+"/"))
	fmt.Printf("  Project: %s\n", projPath)

	return nil
}

func countFiles(dir, ext string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ext {
			count++
		}
	}
	return count
}

func formatAssetRefs(typeName string, count int) string {
	if count == 0 {
		return "[]"
	}
	refs := []string{}
	for i := 0; i < count; i++ {
		refs = append(refs, fmt.Sprintf(`{"path": "%s/file%d.%s", "type": "%s"}`,
			typeName, i+1, extForType(typeName), typeForExt(extForType(typeName))))
	}
	return "[" + join(refs, ", ") + "]"
}

func extForType(t string) string {
	switch t {
	case "agents":
		return "agt"
	case "flows":
		return "flow"
	case "functions":
		return "fn"
	case "capabilities":
		return "fci"
	default:
		return "txt"
	}
}

func typeForExt(ext string) string {
	switch ext {
	case "agt":
		return "AGT"
	case "flow":
		return "FLOW"
	case "fn":
		return "FN"
	case "fci":
		return "FCI"
	default:
		return "UNKNOWN"
	}
}

func join(strs []string, sep string) string {
	if len(strs) == 0 {
		return ""
	}
	result := strs[0]
	for i := 1; i < len(strs); i++ {
		result += sep + strs[i]
	}
	return result
}
