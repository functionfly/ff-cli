package project

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/tui"
)

func NewProjectNewCmd() *cobra.Command {
	var template string
	var runtime string
	var force bool

	cmd := &cobra.Command{
		Use:   "new <name>",
		Short: "Create a new FunctionFly project",
		Long: `Create a new FunctionFly project with .ffproj manifest and directory structure.

Example:
  ff project new my-agent
  ff project new my-workflow --template workflow
  ff project new my-project --runtime node22-typescript`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			return runProjectNew(name, template, runtime, force)
		},
	}

	cmd.Flags().StringVarP(&template, "template", "t", "agent", "Template (agent, workflow, minimal)")
	cmd.Flags().StringVarP(&runtime, "runtime", "r", "node22-typescript", "Default runtime")
	cmd.Flags().BoolVarP(&force, "force", "f", false, "Overwrite existing files")

	return cmd
}

func runProjectNew(name, template, runtime string, force bool) error {
	projectDir := name

	if !isValidProjectName(name) {
		return fmt.Errorf("invalid project name: %q", name)
	}

	if _, err := os.Stat(projectDir); err == nil && !force {
		return fmt.Errorf("directory %q already exists\n   → Use --force to overwrite", projectDir)
	}

	if err := os.MkdirAll(projectDir, 0750); err != nil {
		return fmt.Errorf("could not create directory: %w", err)
	}

	err := withSpinner("Generating project files", func() error {
		files, err := generateProjectFiles(name, template, runtime)
		if err != nil {
			return err
		}
		for filename, content := range files {
			path := filepath.Join(projectDir, filename)
			if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
				return err
			}
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				return fmt.Errorf("could not write %s: %w", filename, err)
			}
			fmt.Printf("  ✓ %s\n", filepath.Join(name, filename))
		}
		return nil
	})
	if err != nil {
		return err
	}

	fmt.Println("\n" + tui.Neon(tui.GlyphOK+" Created "+name+"/") + "\n")
	fmt.Println("Next steps:")
	fmt.Printf("  cd %s\n", name)
	fmt.Println("  ff project build      # Build the project")
	fmt.Println("  ff project pack      # Create .ffpkg package")
	fmt.Println("  ff project agent create my-agent  # Add an agent")

	return nil
}

func isValidProjectName(name string) bool {
	if len(name) == 0 || len(name) > 63 {
		return false
	}
	if name[0] == '-' || name[len(name)-1] == '-' {
		return false
	}
	for _, c := range name {
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
			return false
		}
	}
	return true
}

func generateProjectFiles(name, template, runtime string) (map[string]string, error) {
	files := map[string]string{}

	files[name+".ffproj"] = fmt.Sprintf(`{
  "schemaVersion": "1.0.0",
  "name": "%s",
  "version": "0.1.0",
  "description": "A FunctionFly project",
  "runtime": "%s",
  "assets": {
    "agents": [],
    "flows": [],
    "functions": [],
    "capabilities": []
  },
  "build": {
    "outputDir": "dist",
    "target": "development"
  }
}
`, name, runtime)

	switch template {
	case "workflow":
		files["flows/example.flow"] = getWorkflowTemplate(name)
		files["agents/example.agt"] = getAgentTemplate(name)
	case "minimal":
		files["agents/example.agt"] = getAgentTemplate(name)
	default: // agent
		files["agents/example.agt"] = getAgentTemplate(name)
	}

	// Create test directory
	files["tests/agent_test.yaml"] = getAgentTestTemplate(name)

	return files, nil
}

func getAgentTemplate(name string) string {
	return fmt.Sprintf(`{
  "schemaVersion": "1.0.0",
  "id": "%s-agent",
  "name": "%s Agent",
  "description": "An agent that responds to user requests",
  "version": "0.1.0",
  "runtime": "node22-typescript",
  "prompt": {
    "system": "You are a helpful assistant. Respond concisely and accurately.",
    "user": "The user says: {{input}}"
  },
  "tools": [],
  "temperature": 0.7,
  "maxTokens": 1000,
  "timeoutMs": 30000
}
`, name, name)
}

func getWorkflowTemplate(name string) string {
	return fmt.Sprintf(`{
  "schemaVersion": "1.0.0",
  "id": "%s-workflow",
  "name": "%s Workflow",
  "description": "A workflow that orchestrates multiple agents",
  "version": "0.1.0",
  "nodes": [
    {
      "id": "input",
      "type": "input"
    },
    {
      "id": "agent",
      "type": "agent",
      "ref": "agents/example.agt"
    },
    {
      "id": "output",
      "type": "output"
    }
  ],
  "edges": [
    {
      "from": "input",
      "to": "agent"
    },
    {
      "from": "agent",
      "to": "output"
    }
  ],
  "entrypoint": "input"
}
`, name, name)
}

func getAgentTestTemplate(name string) string {
	return fmt.Sprintf(`name: Test %s Agent
agents:
  - name: %s
    path: ../agents/example.agt
tests:
  - name: should respond to greeting
    input:
      message: "Hello"
    expected:
      contains: "Hello"
    timeout: 5s
`, name, name)
}
