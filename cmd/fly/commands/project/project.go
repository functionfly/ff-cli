package project

import (
	"github.com/spf13/cobra"
)

func NewProjectCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "project",
		Short: "Manage FunctionFly projects",
		Long: `Manage FunctionFly projects (.ffproj).

Create, initialize, build, and package FunctionFly projects.`,
		Example: `  ff project new my-project     Create a new project
  ff project init              Initialize existing directory
  ff project build            Build the project
  ff project pack             Create .ffpkg package`,
	}

	cmd.AddCommand(
		NewProjectNewCmd(),
		NewProjectInitCmd(),
		NewProjectBuildCmd(),
		NewProjectPackCmd(),
		NewProjectMigrateCmd(),
		NewProjectKeysCmd(),
		NewProjectAgentCmd(),
		NewProjectFlowCmd(),
		NewProjectRepoCmd(),
		NewProjectExtCmd(),
	)

	return cmd
}
