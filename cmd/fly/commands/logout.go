package commands

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/zalando/go-keyring"
)

func NewLogoutCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:     "logout",
		Short:   "Clear stored credentials and log out",
		Example: "  ff logout\n  ff logout --force",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runLogout(force)
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "Skip confirmation prompt")
	return cmd
}

func runLogout(force bool) error {
	// Purge EVERY store first, before deciding what to report. A logout
	// that only removes the keyring entry leaves the plaintext file and
	// every profile token on disk — and the resolver PREFERS an active
	// profile, so the session survives the logout that was supposed to
	// end it.
	purged, purgeErr := PurgeAllCredentials()

	creds, err := LoadCredentials()
	if err != nil {
		// No credentials resolve any more — which is the expected
		// outcome of a successful purge.
		if purgeErr != nil {
			return fmt.Errorf("could not remove all stored credentials: %w", purgeErr)
		}
		if purged > 0 {
			fmt.Println("✅ Logged out")
			return nil
		}
		fmt.Println("You're already logged out.")
		return nil
	}
	// Skip prompt in non-interactive (CI) or when --force is set.
	if !force && !YesMode && IsInteractive() {
		confirmed := PromptConfirm(fmt.Sprintf("Log out %s?", creds.User.Username), false)
		if !confirmed {
			fmt.Println("Logout cancelled.")
			return nil
		}
	}
	if purgeErr != nil {
		return fmt.Errorf("could not remove all stored credentials: %w", purgeErr)
	}
	fmt.Printf("✅ Logged out %s\n", creds.User.Username)
	fmt.Println("   Run 'ff login' to authenticate again.")
	return nil
}

// PurgeAllCredentials removes every credential store the CLI can write to:
// the OS keychain entry for the default session, the plaintext file, and
// the keyring token of every profile. It clears the active-profile pointer
// as well, so a profile cannot keep supplying a token after a logout.
//
// It is IDEMPOTENT: purging an already-empty installation succeeds and
// reports zero stores removed.
func PurgeAllCredentials() (int, error) {
	removed := 0

	// 1. The default session in the OS keychain.
	if err := keyring.Delete(keyringService, keyringUser); err == nil {
		removed++
	} else if !isKeyringNotFound(err) {
		// A real keyring failure (locked, unavailable) is worth
		// reporting; a missing entry is not.
		return removed, fmt.Errorf("could not clear the OS keychain entry: %w", err)
	}

	// 2. The plaintext file.
	if err := deleteCredentialsFile(); err == nil {
		removed++
	} else if !errors.Is(err, os.ErrNotExist) {
		return removed, fmt.Errorf("could not remove the credentials file: %w", err)
	}

	// 3. Every profile's token, and the active-profile pointer.
	if names, entries, current, err := ListProfiles(); err == nil {
		for _, name := range names {
			_ = entries
			if err := keyring.Delete(keyringService, profileKeyringPrefix+name); err == nil {
				removed++
			}
		}
		if current != "" {
			pf, err := loadProfiles()
			if err == nil {
				pf.Current = ""
				if err := saveProfiles(pf); err != nil {
					return removed, fmt.Errorf("could not clear the active profile: %w", err)
				}
			}
		}
	}

	return removed, nil
}

// isKeyringNotFound reports whether a keyring error means "no such
// entry" rather than a real failure.
func isKeyringNotFound(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "not found") ||
		strings.Contains(strings.ToLower(err.Error()), "no such")
}
