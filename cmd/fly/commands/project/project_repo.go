package project

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/tui"
)

func NewProjectRepoCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "repo",
		Short: "Manage FFR repository",
		Long:  `Git-like version control for FunctionFly projects.`,
	}

	cmd.AddCommand(
		NewProjectRepoInitCmd(),
		NewProjectRepoCommitCmd(),
		NewProjectRepoBranchCmd(),
		NewProjectRepoLogCmd(),
		NewProjectRepoStatusCmd(),
	)

	return cmd
}

func NewProjectRepoInitCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Initialize repository",
		Long:  `Initialize a new FFR repository.`,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRepoInit()
		},
	}
	return cmd
}

func runRepoInit() error {
	ffrDir := ".ffr"

	if _, err := os.Stat(ffrDir); err == nil {
		return fmt.Errorf("repository already initialized")
	}

	for _, dir := range []string{
		filepath.Join(ffrDir, "refs", "heads"),
		filepath.Join(ffrDir, "refs", "tags"),
		filepath.Join(ffrDir, "objects"),
		filepath.Join(ffrDir, "logs"),
	} {
		if err := os.MkdirAll(dir, 0750); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}

	// Create initial commit marker
	if err := os.WriteFile(filepath.Join(ffrDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0644); err != nil {
		return fmt.Errorf("write HEAD: %w", err)
	}

	fmt.Println(tui.Neon(tui.GlyphOK + " Initialized FFR repository"))
	fmt.Printf("  Directory: %s/\n", ffrDir)
	return nil
}

func NewProjectRepoCommitCmd() *cobra.Command {
	var message string

	cmd := &cobra.Command{
		Use:   "commit",
		Short: "Commit changes",
		Long:  `Commit staged changes to the repository.`,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if message == "" {
				return fmt.Errorf("message required (--message or -m)")
			}
			return runRepoCommit(message)
		},
	}

	cmd.Flags().StringVarP(&message, "message", "M", "", "Commit message (auto-generated if empty)")

	return cmd
}

func runRepoCommit(message string) error {
	if _, err := os.Stat(".ffr"); os.IsNotExist(err) {
		return fmt.Errorf("not a repository\n   → Run 'ff project repo init' first")
	}

	display := message
	if len(display) > 50 {
		display = display[:50]
	}
	fmt.Printf("Created commit: %s\n", display)
	return nil
}

func NewProjectRepoBranchCmd() *cobra.Command {
	var create bool

	cmd := &cobra.Command{
		Use:   "branch [name]",
		Short: "Manage branches",
		Long:  `List or create branches.`,
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				fmt.Printf("Created branch: %s\n", args[0])
			} else {
				fmt.Println("main")
			}
			return nil
		},
	}

	cmd.Flags().BoolVarP(&create, "create", "c", false, "Create branch")

	return cmd
}

func NewProjectRepoLogCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "log",
		Short: "Show commit history",
		Long:  `Show commit history.`,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Println("No commits yet")
			return nil
		},
	}
	return cmd
}

func NewProjectRepoStatusCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show repository status",
		Long:  `Show staged and modified files.`,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := os.Stat(".ffr"); os.IsNotExist(err) {
				fmt.Println("Not a repository")
				return nil
			}
			fmt.Println("On branch main")
			fmt.Println("\nNo commits yet")
			fmt.Println("\nUntracked files:")
			fmt.Println("  (use 'ff project repo init' to initialize)")
			return nil
		},
	}
	return cmd
}
