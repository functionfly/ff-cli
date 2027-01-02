package commands

import (
	"context"
	"fmt"
	"os"

	"github.com/Masterminds/semver/v3"
	"github.com/creativeprojects/go-selfupdate"
	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/version"
)

func NewSelfUpdateCmd() *cobra.Command {
	var checkOnly bool
	var includePrerelease bool
	cmd := &cobra.Command{
		Use:   "self-update",
		Short: "Update the ff CLI to the latest version",
		Long: `Automatically checks for a newer version of the ff CLI on GitHub and updates
the binary in place.

Use --check to only check for an available update. The command exits with
code 0 if the binary is already up-to-date, and 1 if an update is available.
Use --prerelease to include pre-release versions in the lookup.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSelfUpdate(cmd, checkOnly, includePrerelease)
		},
	}
	cmd.Flags().BoolVar(&checkOnly, "check", false, "Only check for updates; do not modify the binary")
	cmd.Flags().BoolVar(&includePrerelease, "prerelease", false, "Include pre-release versions when looking up the latest release")
	return cmd
}

func runSelfUpdate(cmd *cobra.Command, checkOnly, includePrerelease bool) error {
	currentVer, err := semver.NewVersion(version.Version)
	if err != nil {
		currentVer = semver.MustParse("0.0.0")
	}

	slug := selfupdate.ParseSlug(releaseRepo)

	ctx := context.Background()

	// The validator is the whole point: without it the library downloads
	// the asset and installs it unverified. `releaseVerifier` checks the
	// archive against the release's checksums file, and the cosign
	// signature over that file is verified separately (before the
	// download) by verifyReleaseChecksum.
	verifier := &releaseVerifier{repo: releaseRepo}
	defer verifier.Close()
	updater, err := selfupdate.NewUpdater(selfupdate.Config{
		Prerelease: includePrerelease,
		Validator:  verifier,
	})
	if err != nil {
		return fmt.Errorf("error creating self-update client: %w", err)
	}

	latest, found, err := updater.DetectLatest(ctx, slug)
	if err != nil {
		return fmt.Errorf("error detecting latest version: %w", err)
	}
	if !found {
		return fmt.Errorf("no release found for functionfly/ff-cli")
	}

	if latest.LessOrEqual(currentVer.String()) {
		if checkOnly {
			fmt.Printf("ff is up to date (version %s)\n", version.Version)
			return nil
		}
		fmt.Printf("ff is already up to date (version %s)\n", version.Version)
		return nil
	}

	fmt.Printf("Update available: %s -> %s\n", currentVer.String(), latest.Version())

	if checkOnly {
		// Exit code 1 indicates that an update is available. We use a
		// distinguished error message so callers can distinguish from real
		// failures.
		return fmt.Errorf("update available: %s -> %s (run 'ff self-update' to install)", currentVer.String(), latest.Version())
	}

	fmt.Printf("Updating ff from %s to %s...\n", currentVer.String(), latest.Version())

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("could not locate executable path: %w", err)
	}

	// VERIFY BEFORE INSTALLING.
	//
	// The previous code called the package-level selfupdate.UpdateTo, which
	// downloads the asset over http.DefaultClient and hands it straight to
	// the decompressor. There is NO validation step in that path at all —
	// the validator only exists in the method form of the library, which
	// this code never reached. Combined with an unsigned release (the
	// goreleaser `signs:` block was disabled), `ff self-update` replaced
	// the user's own binary with whatever bytes GitHub served, and that
	// binary runs with the developer's credentials.
	//
	// The fix has two parts:
	//   1. Use the METHOD form, with a validator that checks the archive
	//      against the release's checksums.txt.
	//   2. Verify the cosign signature over checksums.txt before trusting
	//      any digest in it, and pin the signing identity to this
	//      repository's release workflow.
	//
	// If cosign is not on PATH, the pinned cosign release binary is
	// downloaded and SHA-256 checked; if that fails or the signature does
	// not verify, the update is REFUSED. A release we cannot authenticate
	// is not a release we may install.
	// Authenticate the release BEFORE anything is downloaded or written.
	//
	// This checks the cosign signature over the release's checksums file,
	// pinned to this repository's release workflow. It runs first because
	// it is the link that cannot be forged by anyone who merely can write
	// a release asset.
	// The SAME verifier instance is used by the updater's Validate step, so
	// the signature and certificate loaded here are checked again against
	// the checksums bytes the updater downloads itself.
	verifier.version = latest.Version()
	if err := verifyReleaseChecksum(ctx, verifier); err != nil {
		return fmt.Errorf("release verification failed, refusing to update: %w", err)
	}

	// The method form runs the validator against the downloaded archive
	// before it replaces the running binary.
	if err := updater.UpdateTo(ctx, latest, exe); err != nil {
		return fmt.Errorf("error updating binary: %w", err)
	}

	fmt.Printf("Successfully updated to version %s\n", latest.Version())
	return nil
}
