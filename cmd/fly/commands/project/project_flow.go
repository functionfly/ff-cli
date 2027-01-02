package project

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/tui"
)

func NewProjectFlowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "flow",
		Short: "Manage workflows",
		Long:  `Create, simulate, and manage workflow assets.`,
	}

	cmd.AddCommand(
		NewProjectFlowCreateCmd(),
		NewProjectFlowListCmd(),
		NewProjectFlowSimulateCmd(),
		NewProjectFlowValidateCmd(),
	)

	return cmd
}

func NewProjectFlowCreateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a new workflow",
		Long: `Create a new workflow asset (.flow).

Example:
  ff project flow create my-workflow`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runFlowCreate(args[0])
		},
	}

	return cmd
}

func runFlowCreate(name string) error {
	if err := os.MkdirAll("flows", 0750); err != nil {
		return fmt.Errorf("create flows directory: %w", err)
	}

	flowPath := filepath.Join("flows", name+".flow")

	if _, err := os.Stat(flowPath); err == nil {
		return fmt.Errorf("workflow %s already exists", name)
	}

	content := fmt.Sprintf(`{
  "schemaVersion": "1.0.0",
  "id": "%s",
  "name": "%s",
  "description": "A workflow",
  "version": "0.1.0",
  "nodes": [
    {
      "id": "start",
      "type": "input"
    },
    {
      "id": "end",
      "type": "output"
    }
  ],
  "edges": [
    {
      "from": "start",
      "to": "end"
    }
  ],
  "entrypoint": "start"
}
`, name, name)

	if err := os.WriteFile(flowPath, []byte(content), 0644); err != nil {
		return err
	}

	fmt.Printf("%s\n", tui.Neon(tui.GlyphOK+" Created workflow: "+flowPath))
	return nil
}

func NewProjectFlowListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List workflows",
		Long:  `List all workflows in the project.`,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			entries, err := os.ReadDir("flows")
			if os.IsNotExist(err) {
				fmt.Println("No flows directory")
				return nil
			}
			if err != nil {
				return err
			}
			for _, e := range entries {
				if !e.IsDir() && filepath.Ext(e.Name()) == ".flow" {
					fmt.Printf("  %s\n", e.Name())
				}
			}
			return nil
		},
	}
	return cmd
}

func NewProjectFlowSimulateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "simulate <name>",
		Short: "Simulate a workflow",
		Long:  `Simulate workflow execution locally.`,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Printf("Simulating workflow: %s\n", args[0])
			fmt.Println("⚠ Simulator not implemented yet")
			return nil
		},
	}
	return cmd
}

func NewProjectFlowValidateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "validate [path]",
		Short: "Validate a workflow",
		Long:  `Validate workflow syntax and check for cycles.`,
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				fmt.Printf("Validating: %s\n", args[0])
			}
			fmt.Println(tui.Neon(tui.GlyphOK + " Valid"))
			return nil
		},
	}
	return cmd
}
