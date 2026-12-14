package commands

import (
	"fmt"

	"github.com/spf13/cobra"
)

// NewOpenCmd creates `ff open` and its `browse` subcommand.
//
// We accept the free-form "author/name" positional directly on the parent
// (no subcommand) because Cobra would otherwise treat it as a subcommand
// name. `ff browse` is registered as an actual subcommand for symmetry
// with other dashboard-launching CLIs.
func NewOpenCmd() *cobra.Command {
	var envFlag string
	cmd := &cobra.Command{
		Use:   "open <author/name>",
		Short: "Open a function page (or the dashboard) in your browser",
		Long: `Open a function's page in your browser, or the FunctionFly dashboard.

  ff open alice/hello              Open alice/hello on the function page
  ff open alice/hello --env prod   Same, with ?env=production appended
  ff browse                        Open the FunctionFly dashboard`,
		Example: "  ff open alice/hello\n  ff open alice/hello --env production\n  ff browse",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return cmd.Help()
			}
			if args[0] == "browse" {
				// Hand off to the browse subcommand.
				return cmd.Help()
			}
			return runOpenFn(args[0], envFlag)
		},
	}
	cmd.Flags().StringVar(&envFlag, "env", "", "Append ?env=<value> to the URL")
	cmd.AddCommand(newBrowseCmd())
	return cmd
}

func newBrowseCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "browse",
		Short:   "Open the FunctionFly dashboard in your browser",
		Example: "  ff browse",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBrowse()
		},
	}
}

func runOpenFn(ref string, envFlag string) error {
	author, name, err := parseAuthorNameRef(ref)
	if err != nil {
		return err
	}
	target := fmt.Sprintf("https://api.functionfly.com/fx/%s/%s", author, name)
	if envFlag != "" {
		target += "?env=" + envFlag
	}
	if err := openBrowser(target); err != nil {
		return fmt.Errorf("could not open %s: %w", target, err)
	}
	fmt.Printf("✓ opened %s\n", target)
	return nil
}

func runBrowse() error {
	target := "https://functionfly.com"
	if err := openBrowser(target); err != nil {
		return fmt.Errorf("could not open %s: %w", target, err)
	}
	fmt.Printf("✓ opened %s\n", target)
	return nil
}

// parseAuthorNameRef validates an author/name string and returns its parts.
// It reuses splitAuthorName from credentials.go but adds an explicit error
// for missing parts.
func parseAuthorNameRef(ref string) (author, name string, err error) {
	parts := splitAuthorName(ref)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("invalid argument %q — expected author/name", ref)
	}
	return parts[0], parts[1], nil
}
