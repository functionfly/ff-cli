package commands

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/spf13/cobra"
)

func NewRollbackCmd() *cobra.Command {
	var version string
	var force bool
	var asJSON bool
	var message string
	var toCommit string
	cmd := &cobra.Command{
		Use:   "rollback [author/name]",
		Short: "Roll back to a previous version",
		Long: `Roll back to a previous version of a deployed function.

Without --version the server rolls back to the version immediately preceding
the current latest version. Use --version to target a specific published
version (see 'ff time-machine list').

Rollback uses the platform versioning API:
  POST /v1/functions/{id}/rollback                    (previous version)
  POST /v1/functions/{id}/versions/{version}/rollback (specific version)

Note: the platform version API tracks version numbers and content hashes, not
git commit hashes, so --to is rejected with an explanatory error.`,
		Example: "  ff rollback\n  ff rollback alice/my-fn\n  ff rollback --version 1.0.5\n  ff rollback --version 1.0.5 --force\n  ff rollback --json",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRollback(args, version, toCommit, message, force, asJSON)
		},
	}
	cmd.Flags().StringVar(&version, "version", "", "Version to roll back to (default: previous version)")
	cmd.Flags().StringVar(&toCommit, "to", "", "Unsupported: platform versions have no commit hash (use --version)")
	cmd.Flags().StringVar(&message, "message", "", "Deprecated: not sent to the platform (kept for script compatibility)")
	cmd.Flags().BoolVar(&force, "force", false, "Skip confirmation prompt")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// VersionInfo is kept for callers that decode the trimmed public version list.
type VersionInfo struct {
	Version    string `json:"version"`
	DeployedAt string `json:"deployed_at"`
	Hash       string `json:"hash"`
	Active     bool   `json:"active"`
}

func runRollback(args []string, targetVersion, targetCommit, message string, force, asJSON bool) error {
	author, name, err := resolveAuthorName(args)
	if err != nil {
		return err
	}
	if targetCommit != "" {
		return fmt.Errorf("--to is not supported: the platform version API tracks version numbers and content hashes, not git commit hashes\n   → Use --version <version> (run 'ff time-machine list' to see versions)")
	}
	if message != "" && !asJSON && !WantJSON() {
		fmt.Println("note: --message is not part of the platform rollback API and will not be stored.")
	}

	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	functionID, err := client.GetFunctionID(author, name)
	if err != nil {
		return fmt.Errorf("function not found: %w", err)
	}

	var versions []FunctionVersion
	listPath := fmt.Sprintf("/v1/functions/%s/%s/versions", url.PathEscape(author), url.PathEscape(name))
	if err := client.Get(listPath, &versions); err != nil {
		return fmt.Errorf("could not fetch versions: %w", err)
	}
	if targetVersion == "" && len(versions) < 2 {
		return fmt.Errorf("no previous versions available to roll back to")
	}

	var target *FunctionVersion
	var current *FunctionVersion
	for i := range versions {
		if versions[i].IsActive {
			current = &versions[i]
			break
		}
	}
	if targetVersion != "" {
		for i := range versions {
			if versions[i].Version == targetVersion {
				target = &versions[i]
				break
			}
		}
		if target == nil {
			return fmt.Errorf("version %q not found\n   → Available versions: %s", targetVersion, formatVersionList(versions))
		}
		if target.VersionState == "archived" || target.ArchivedAt != nil {
			return fmt.Errorf("cannot roll back to archived version %q", targetVersion)
		}
		if target.IsActive {
			return fmt.Errorf("version %q is already the active version", targetVersion)
		}
	}

	if !asJSON && !WantJSON() {
		if current != nil {
			fmt.Printf("Current version: %s\n", current.Version)
		}
		if target != nil {
			fmt.Printf("Roll back to:    %s\n\n", target.Version)
		} else {
			fmt.Printf("Roll back to:    previous version (selected by the server)\n\n")
		}
	}
	if !force && IsInteractive() && !asJSON && !WantJSON() {
		prompt := fmt.Sprintf("Roll back %s/%s to the previous version?", author, name)
		if target != nil {
			prompt = fmt.Sprintf("Roll back %s/%s to v%s?", author, name, target.Version)
		}
		if !PromptConfirm(prompt, false) {
			fmt.Println("Rollback cancelled.")
			return nil
		}
	}

	var result RollbackResult
	if targetVersion != "" {
		rollbackPath := fmt.Sprintf("/v1/functions/%s/versions/%s/rollback", url.PathEscape(functionID), url.PathEscape(targetVersion))
		body := map[string]any{"toVersion": targetVersion, "strategy": "immediate"}
		if err := client.Post(rollbackPath, body, &result); err != nil {
			return fmt.Errorf("rollback failed: %w", err)
		}
	} else {
		rollbackPath := fmt.Sprintf("/v1/functions/%s/rollback", url.PathEscape(functionID))
		body := map[string]any{"strategy": "immediate"}
		if err := client.Post(rollbackPath, body, &result); err != nil {
			return fmt.Errorf("rollback failed: %w", err)
		}
	}

	if asJSON || WantJSON() {
		prevVersion := result.FromVersion
		if prevVersion == "" && current != nil {
			prevVersion = current.Version
		}
		payload := map[string]interface{}{
			"success":          true,
			"function":         name,
			"author":           author,
			"rolled_back_to":   result.ToVersion,
			"previous_version": prevVersion,
			"status":           result.Status,
			"rollback_id":      result.RollbackID,
		}
		printJSON(payload)
		return nil
	}
	if result.FromVersion != "" {
		fmt.Printf("✅ Rolled back %s/%s: v%s → v%s (%s)\n", author, name, result.FromVersion, result.ToVersion, result.Status)
	} else {
		fmt.Printf("✅ Rolled back %s/%s to v%s (%s)\n", author, name, result.ToVersion, result.Status)
	}
	fmt.Printf("\nRun 'ff test' to verify the rollback.\n")
	return nil
}

func shortHashMatch(full, prefix string) bool {
	if full == "" || prefix == "" {
		return false
	}
	if len(prefix) > len(full) {
		return false
	}
	return full[:len(prefix)] == prefix
}

func formatVersionList(versions []FunctionVersion) string {
	var parts []string
	for _, v := range versions {
		label := v.Version
		if v.IsActive {
			label += " (active)"
		}
		if v.VersionState != "" {
			label += " [" + v.VersionState + "]"
		}
		parts = append(parts, label)
	}
	return strings.Join(parts, ", ")
}
