package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withTempProfiles swaps the profiles path to a temp dir for the duration
// of a test and returns a cleanup function.
func withTempProfiles(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	prev := profilePathFn
	profilePathFn = func() (string, error) {
		return filepath.Join(dir, "profiles.yaml"), nil
	}
	ClearProfilesCache()
	t.Cleanup(func() {
		profilePathFn = prev
		ClearProfilesCache()
	})
	return dir
}

// keyringAvailable reports whether the OS keychain can be used in this
// environment.
//
// The profile store keeps tokens in the OS keychain, so a test that stores
// a token needs a working keychain. Headless Linux, CI and containers do
// not have one — there the keyring errors and the CLI refuses to persist a
// plaintext token.
//
// Tests that need the keyring SKIP rather than fail, because "the keychain
// is unavailable here" is an environment fact, not a defect.
func keyringAvailable(t *testing.T) bool {
	t.Helper()
	if err := setProfileToken("ff-keyring-probe", "probe"); err != nil {
		t.Skipf("OS keychain unavailable in this environment: %v", err)
	}
	deleteProfileToken("ff-keyring-probe")
	return true
}

func TestProfileStore_CreateAndGet(t *testing.T) {
	withTempProfiles(t)
	keyringAvailable(t)
	if err := SetProfile("prod", ProfileEntry{
		APIURL:   "https://api.functionfly.com",
		Token:    "ff_secret",
		Username: "alice",
	}); err != nil {
		t.Fatalf("SetProfile: %v", err)
	}
	entry, err := GetProfile("prod")
	if err != nil {
		t.Fatalf("GetProfile: %v", err)
	}
	if entry == nil || entry.APIURL != "https://api.functionfly.com" || entry.Token != "ff_secret" {
		t.Errorf("unexpected entry: %+v", entry)
	}
}

// A profile token must NEVER be written to profiles.yaml. The YAML file is
// a plain file in the user's home directory; a bearer token there is a
// credential-at-rest exposure and it also SHADOWS the keyring session,
// which is the downgrade the keyring-backed store removes.
func TestProfileStore_TokenIsNeverWrittenToYAML(t *testing.T) {
	withTempProfiles(t)
	keyringAvailable(t)

	const secret = "ff_super_secret_token_value"
	if err := SetProfile("prod", ProfileEntry{
		APIURL:   "https://api.functionfly.com",
		Token:    secret,
		Username: "alice",
	}); err != nil {
		t.Fatalf("SetProfile: %v", err)
	}

	path, err := ProfilePath()
	if err != nil {
		t.Fatalf("ProfilePath: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read profiles.yaml: %v", err)
	}
	if strings.Contains(string(raw), secret) {
		t.Fatalf("profiles.yaml contains the profile token in plaintext:\n%s", raw)
	}
	if !strings.Contains(string(raw), "api.functionfly.com") {
		t.Errorf("profiles.yaml should still hold the non-secret fields:\n%s", raw)
	}
}

// The token is READ back from the keyring, so a profile still resolves to
// a usable session.
func TestProfileStore_TokenRoundTripsThroughKeyring(t *testing.T) {
	withTempProfiles(t)
	keyringAvailable(t)

	if err := SetProfile("staging", ProfileEntry{
		APIURL: "https://api.staging.functionfly.com",
		Token:  "ff_staging_token",
	}); err != nil {
		t.Fatalf("SetProfile: %v", err)
	}
	entry, err := GetProfile("staging")
	if err != nil {
		t.Fatalf("GetProfile: %v", err)
	}
	if entry == nil || entry.Token != "ff_staging_token" {
		t.Errorf("token did not round-trip through the keyring: %+v", entry)
	}
}

// A profiles.yaml written by an older build may still carry tokens. On
// read they must be moved into the keyring and removed from the file —
// otherwise the stale plaintext token keeps shadowing the keyring session.
func TestProfileStore_LegacyTokenIsMigratedOutOfYAML(t *testing.T) {
	withTempProfiles(t)
	keyringAvailable(t)

	const secret = "ff_legacy_plaintext_token"
	path, err := ProfilePath()
	if err != nil {
		t.Fatalf("ProfilePath: %v", err)
	}
	legacy := "version: \"1.0.0\"\ncurrent: \"\"\nprofiles:\n  legacy:\n    api_url: https://legacy\n    token: " + secret + "\n    username: alice\n"
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatalf("write legacy profiles.yaml: %v", err)
	}
	ClearProfilesCache()

	entry, err := GetProfile("legacy")
	if err != nil {
		t.Fatalf("GetProfile: %v", err)
	}
	if entry == nil {
		t.Fatal("expected the legacy profile to be readable")
	}
	if entry.Token != secret {
		t.Errorf("legacy token was not migrated into the keyring: %+v", entry)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read profiles.yaml: %v", err)
	}
	if strings.Contains(string(raw), secret) {
		t.Errorf("the migrated token is still in profiles.yaml:\n%s", raw)
	}
}

func TestProfileStore_ListContainsProfile(t *testing.T) {
	withTempProfiles(t)
	keyringAvailable(t)
	_ = SetProfile("a", ProfileEntry{APIURL: "https://a", Token: "ta"})
	_ = SetProfile("b", ProfileEntry{APIURL: "https://b", Token: "tb"})
	names, profiles, current, err := ListProfiles()
	if err != nil {
		t.Fatalf("ListProfiles: %v", err)
	}
	if len(names) != 2 {
		t.Errorf("expected 2 profiles, got %d", len(names))
	}
	if profiles["a"].APIURL != "https://a" {
		t.Errorf("profile data wrong: %+v", profiles)
	}
	if current != "" {
		t.Errorf("current should default to empty, got %q", current)
	}
}

func TestProfileStore_RemoveAndSetCurrent(t *testing.T) {
	withTempProfiles(t)
	keyringAvailable(t)
	_ = SetProfile("prod", ProfileEntry{APIURL: "https://x", Token: "tx"})
	if err := SetCurrentProfile("prod"); err != nil {
		t.Fatalf("SetCurrentProfile: %v", err)
	}
	if got := CurrentProfileName(); got != "prod" {
		t.Errorf("expected current=prod, got %q", got)
	}
	if err := RemoveProfile("prod"); err != nil {
		t.Fatalf("RemoveProfile: %v", err)
	}
	if got := CurrentProfileName(); got != "" {
		t.Errorf("current should clear after removing active profile, got %q", got)
	}
	// Removing the profile must also revoke its token from the keyring.
	if tok, err := profileToken("prod"); err == nil && tok != "" {
		t.Errorf("the removed profile's token is still in the keyring: %q", tok)
	}
}

func TestProfileStore_ApplyProfileToCredentials(t *testing.T) {
	withTempProfiles(t)
	keyringAvailable(t)
	_ = SetProfile("staging", ProfileEntry{
		APIURL:   "https://api.staging.functionfly.com",
		Token:    "ff_staging_token",
		Username: "alice",
	})
	if err := SetCurrentProfile("staging"); err != nil {
		t.Fatalf("SetCurrentProfile: %v", err)
	}
	t.Setenv("FF_API_URL", "")
	t.Setenv("FF_TOKEN", "")
	ApplyProfileToCredentials()
	if got := os.Getenv("FF_API_URL"); got != "https://api.staging.functionfly.com" {
		t.Errorf("FF_API_URL = %q, want staging URL", got)
	}
	if got := os.Getenv("FF_TOKEN"); got != "" {
		t.Errorf("FF_TOKEN = %q, want empty (profile token must not be exported)", got)
	}
	creds, err := LoadCredentials()
	if err != nil {
		t.Fatalf("LoadCredentials: %v", err)
	}
	if creds.Token != "ff_staging_token" {
		t.Errorf("resolved token = %q, want ff_staging_token", creds.Token)
	}
}

func TestProfileStore_CLIProfileFlagOverrides(t *testing.T) {
	withTempProfiles(t)
	keyringAvailable(t)
	_ = SetProfile("dev", ProfileEntry{APIURL: "https://dev", Token: "devtok"})
	_ = SetProfile("prod", ProfileEntry{APIURL: "https://prod", Token: "prodtok"})
	_ = SetCurrentProfile("dev")
	CLIProfileName = "prod"
	t.Cleanup(func() { CLIProfileName = "" })
	t.Setenv("FF_API_URL", "")
	t.Setenv("FF_TOKEN", "")
	ApplyProfileToCredentials()
	if got := os.Getenv("FF_API_URL"); got != "https://prod" {
		t.Errorf("--profile flag should win, got %q", got)
	}
}

func TestProfileStore_RemoveMissing(t *testing.T) {
	withTempProfiles(t)
	err := RemoveProfile("ghost")
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("expected does-not-exist error, got %v", err)
	}
}

func TestProfileStore_PartialUpdatePreservesFields(t *testing.T) {
	withTempProfiles(t)
	keyringAvailable(t)
	_ = SetProfile("prod", ProfileEntry{
		APIURL:   "https://prod",
		Token:    "orig",
		Username: "alice",
	})
	_ = SetProfile("prod", ProfileEntry{Token: "rotated"})
	entry, err := GetProfile("prod")
	if err != nil {
		t.Fatalf("GetProfile: %v", err)
	}
	if entry.APIURL != "https://prod" {
		t.Errorf("partial update should keep APIURL, got %q", entry.APIURL)
	}
	if entry.Token != "rotated" {
		t.Errorf("partial update should set token, got %q", entry.Token)
	}
	if entry.Username != "alice" {
		t.Errorf("partial update should keep username, got %q", entry.Username)
	}
}
