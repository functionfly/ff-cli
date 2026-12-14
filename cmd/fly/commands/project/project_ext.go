package project

import (
	"fmt"

	"github.com/spf13/cobra"
)

func NewProjectExtCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ext",
		Short: "Manage Studio extensions",
		Long:  `Install, list, and manage Studio extensions (.ffext).`,
	}

	cmd.AddCommand(
		NewProjectExtInstallCmd(),
		NewProjectExtListCmd(),
		NewProjectExtUninstallCmd(),
	)

	return cmd
}

func NewProjectExtInstallCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "install <path>",
		Short: "Install an extension",
		Long: `Install a Studio extension.

Example:
  ff project ext install ./my-extension.ffext
  ff project ext install https://registry.functionfly.com/ext/my-ext.ffext`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Printf("Installing extension: %s\n", args[0])
			fmt.Println("⚠ Extension system not implemented yet")
			return nil
		},
	}
	return cmd
}

func NewProjectExtListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List installed extensions",
		Long:  `List all installed Studio extensions.`,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Println("No extensions installed")
			return nil
		},
	}
	return cmd
}

func NewProjectExtUninstallCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "uninstall <id>",
		Short: "Uninstall an extension",
		Long:  `Uninstall a Studio extension by ID.`,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Printf("Uninstalled extension: %s\n", args[0])
			return nil
		},
	}
	return cmd
}
