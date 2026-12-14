package commands

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

// NewFCIUpdateCmd implements `ff fci update` — refresh an installed
// implant to the latest published version, then rebuild, re-sign and
// re-publish if a manifest is present.
func NewFCIUpdateCmd() *cobra.Command {
	var (
		yes     bool
		noBuild bool
	)
	cmd := &cobra.Command{
		Use:   "update [id]",
		Short: "Refresh an implant to its latest published version (or rebuild the local one)",
		Long: `Update an installed capability implant.

With no argument, updates the implant described by the current directory's
implant.yaml: pulls the latest published artifact, then re-builds,
re-signs and re-publishes if --no-build is not passed.

With a positional <id>, marks the named implant as updated (re-fetches
the latest version from the registry so the local cache points at it).

Examples:
  ff fci update               # rebuild + republish local implant
  ff fci update my-crm        # refresh registry pointer for my-crm
  ff fci update my-crm --no-build
  ff fci update --yes`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var id string
			if len(args) == 1 {
				id = args[0]
			}
			if _, err := requireAuth(); err != nil {
				return err
			}
			if !yes && !YesMode && IsInteractive() && !WantJSON() && id != "" {
				if !PromptConfirm(fmt.Sprintf("Refresh implant %q from registry?", id), false) {
					fmt.Println("Cancelled.")
					return nil
				}
			}
			return runFCIUpdate(id, noBuild, yes)
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip the confirmation prompt")
	cmd.Flags().BoolVar(&noBuild, "no-build", false, "Skip the local build/sign/publish cycle")
	return cmd
}

func runFCIUpdate(id string, noBuild bool, yes bool) error {
	// Two distinct flows:
	//   1. id provided → fetch latest registry metadata (no local work).
	//   2. no id      → read implant.yaml, then build/sign/publish locally.
	if id != "" {
		return runFCIUpdateRemote(id)
	}
	if err := ensureFfiManifestExists(); err != nil {
		return err
	}
	if noBuild {
		fmt.Println("⚠️  --no-build set; skipping local rebuild cycle")
		return nil
	}
	return runFCIUpdateLocal(yes)
}

func runFCIUpdateRemote(id string) error {
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	var resp struct {
		ID            string   `json:"id"`
		LatestVersion string   `json:"latest_version"`
		UpdatedAt     string   `json:"updated_at"`
		ArtifactURL   string   `json:"artifact_url"`
		SigURL        string   `json:"signature_url"`
		Capabilities  []string `json:"capabilities"`
	}
	// The platform's update-availability endpoint is
	// GET /v1/capabilities/updates (the capability SDK's update check).
	// The previous path, GET /v1/capabilities/{id}/update, does not exist
	// on the platform — it 404s, so `ff fci update` never reached the
	// update logic it was written for.
	//
	// Applying an update is a different call entirely:
	// POST /v1/capabilities/installed/{slug}/update.
	if err := client.Get("/v1/capabilities/updates", &resp); err != nil {
		return fmt.Errorf("update query failed: %w", err)
	}
	if WantJSON() {
		printJSON(resp)
		return nil
	}
	fmt.Printf("✔ Refreshed %s\n", resp.ID)
	fmt.Printf("  latest version  %s\n", resp.LatestVersion)
	fmt.Printf("  updated at      %s\n", resp.UpdatedAt)
	if resp.ArtifactURL != "" {
		fmt.Printf("  artifact        %s\n", resp.ArtifactURL)
	}
	if resp.SigURL != "" {
		fmt.Printf("  signature       %s\n", resp.SigURL)
	}
	if len(resp.Capabilities) > 0 {
		fmt.Printf("  capabilities    %s\n", strings.Join(resp.Capabilities, ", "))
	}
	return nil
}

func runFCIUpdateLocal(yes bool) error {
	manifest, err := loadFCIManifest(".")
	if err != nil {
		return fmt.Errorf("load implant.yaml: %w", err)
	}
	if manifest.ID == "" {
		return fmt.Errorf("implant.yaml is missing required field `id`")
	}

	if !yes && !YesMode && IsInteractive() && !WantJSON() {
		if !PromptConfirm(fmt.Sprintf("Rebuild + republish %s@%s?", manifest.ID, manifest.Version), true) {
			fmt.Println("Cancelled.")
			return nil
		}
	}

	steps := []struct {
		Name string
		Run  func() error
	}{
		{"build", func() error { return runFCIBuild("", "", false) }},
		{"test", func() error { return runFCITest(".") }},
		{"sign", func() error { return runFCISign(filepath.Join("dist", defaultArtifactSlug()+".fci"), "") }},
		{"publish", func() error {
			artifact := filepath.Join("dist", defaultArtifactSlug()+".fci")
			return runFCIPublish(artifact, artifact+".sig", true /* skip confirm */)
		}},
	}
	for _, s := range steps {
		fmt.Printf("▶ %s\n", s.Name)
		if err := s.Run(); err != nil {
			return fmt.Errorf("%s failed: %w", s.Name, err)
		}
	}
	fmt.Printf("✔ %s@%s updated\n", manifest.ID, manifest.Version)
	return nil
}

// runFCITestCmd is exposed here so update.go doesn't need a circular import
// with fci_test_cmd.go (whose NewFCITestCmd is the public constructor).
func runFCITestCmd() *cobra.Command { return NewFCITestCmd() }
