package project

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/tui"
)

func NewProjectAgentCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "Manage agents",
		Long:  `Create, test, and manage agent assets.`,
	}

	cmd.AddCommand(
		NewProjectAgentCreateCmd(),
		NewProjectAgentListCmd(),
		NewProjectAgentRunCmd(),
		NewProjectAgentTestCmd(),
	)

	return cmd
}

func NewProjectAgentCreateCmd() *cobra.Command {
	var runtime string

	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a new agent",
		Long: `Create a new agent asset (.agt).

Example:
  ff project agent create my-agent
  ff project agent create chat-agent --runtime python-light`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAgentCreate(args[0], runtime)
		},
	}

	cmd.Flags().StringVarP(&runtime, "runtime", "r", "node22-typescript", "Runtime")

	return cmd
}

func runAgentCreate(name, runtime string) error {
	// Ensure agents directory exists
	if err := os.MkdirAll("agents", 0750); err != nil {
		return fmt.Errorf("create agents directory: %w", err)
	}

	agentPath := filepath.Join("agents", name+".agt")

	if _, err := os.Stat(agentPath); err == nil {
		return fmt.Errorf("agent %s already exists", name)
	}

	content := fmt.Sprintf(`{
  "schemaVersion": "1.0.0",
  "id": "%s",
  "name": "%s",
  "description": "A helpful assistant",
  "version": "0.1.0",
  "runtime": "%s",
  "prompt": {
    "system": "You are a helpful assistant. Be concise and accurate.",
    "user": "User: {{input}}"
  },
  "tools": [],
  "temperature": 0.7,
  "maxTokens": 1000
}
`, name, name, runtime)

	if err := os.WriteFile(agentPath, []byte(content), 0644); err != nil {
		return err
	}

	fmt.Printf("%s\n", tui.Neon(tui.GlyphOK+" Created agent: "+agentPath))
	return nil
}

func NewProjectAgentListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List agents",
		Long:  `List all agents in the project.`,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			entries, err := os.ReadDir("agents")
			if os.IsNotExist(err) {
				fmt.Println("No agents directory")
				return nil
			}
			if err != nil {
				return err
			}
			for _, e := range entries {
				if !e.IsDir() && filepath.Ext(e.Name()) == ".agt" {
					fmt.Printf("  %s\n", e.Name())
				}
			}
			return nil
		},
	}
	return cmd
}

func NewProjectAgentRunCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "run <name>",
		Short: "Run an agent",
		Long:  `Run an agent locally for testing.`,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Printf("Running agent: %s\n", args[0])
			fmt.Println("⚠ Agent execution not implemented yet")
			return nil
		},
	}
	return cmd
}

func NewProjectAgentTestCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "test [path]",
		Short: "Test agents",
		Long:  `Run agent tests.`,
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Println("Running agent tests...")
			fmt.Println("⚠ Test runner not implemented yet")
			return nil
		},
	}
	return cmd
}
