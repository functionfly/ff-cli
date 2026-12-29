package commands

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

// NewFCIRemoveCmd implements `ff fci remove <id>` — uninstall an implant
// from the registry. The implant can still be re-installed later by
// re-publishing the same artifact.
func NewFCIRemoveCmd() *cobra.Command {
	var (
		yes     bool
		version string
	)
	cmd := &cobra.Command{
		Use:     "remove <id>",
		Aliases: []string{"rm", "uninstall"},
		Short:   "Remove an installed capability implant",
		Long: `Remove (uninstall) a capability implant from your FunctionFly account.

If --version is supplied, only that specific version is removed; otherwise
the entire implant (all versions) is removed. Use --yes to skip the
confirmation prompt.

Examples:
  ff fci remove my-crm
  ff fci remove my-crm --version 1.2.0
  ff fci rm my-crm --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := requireAuth(); err != nil {
				return err
			}
			if !yes && !YesMode && IsInteractive() && !WantJSON() {
				msg := fmt.Sprintf("Remove implant %q", args[0])
				if version != "" {
					msg = fmt.Sprintf("Remove implant %q version %s", args[0], version)
				}
				if !PromptConfirm(msg, false) {
					fmt.Println("Cancelled.")
					return nil
				}
			}
			return runFCIRemove(args[0], version)
		},
		SilenceUsage: true,
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip the confirmation prompt")
	cmd.Flags().StringVar(&version, "version", "", "Remove only this version (default: all versions)")
	return cmd
}

func runFCIRemove(id, version string) error {
	if id == "" {
		return fmt.Errorf("implant id is required")
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	path := "/v1/capabilities/" + id
	if version != "" {
		path += "/versions/" + version
	}

	var resp struct {
		ID            string `json:"id"`
		Version       string `json:"version,omitempty"`
		Removed       bool   `json:"removed"`
		RemovedAt     string `json:"removed_at"`
		OtherVersions int    `json:"other_versions,omitempty"`
	}
	if err := client.Delete(path, &resp); err != nil {
		return fmt.Errorf("remove failed: %w", err)
	}

	if WantJSON() {
		printJSON(resp)
		return nil
	}
	if version != "" {
		fmt.Printf("✔ Removed %s@%s at %s\n", resp.ID, resp.Version, resp.RemovedAt)
	} else {
		fmt.Printf("✔ Removed %s (%d remaining version(s))\n", resp.ID, resp.OtherVersions)
	}
	return nil
}

// ensureFfiManifestExists is a tiny helper used by build/sign/publish — it
// fails fast if implant.yaml isn't present. It lives in this file so the
// new remove/update commands don't need to import yaml.
func ensureFfiManifestExists() error {
	if _, err := os.Stat("implant.yaml"); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("implant.yaml not found in current directory — run `ff fci init` first")
		}
		return err
	}
	return nil
}
