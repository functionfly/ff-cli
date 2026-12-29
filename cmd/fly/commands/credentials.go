package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/functionfly/ff-cli/internal/version"
)

func cliVersionShort() string { return version.Short() }

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

const (
	keyringService = "functionfly"
	keyringUser    = "cli-credentials"

	// profileKeyringPrefix namespaces each profile's token inside the OS
	// keychain, so two profiles never collide and a profile token can be
	// revoked on its own.
	profileKeyringPrefix = "cli-profile/"

	// allowPlaintextEnv gates the plaintext credential store.
	//
	// WHY THIS IS OPT-IN
	// ------------------
	// The OS keychain is unavailable on a headless Linux box, in a CI
	// runner and inside a container — which is exactly where a
	// `~/.ff/credentials.json` is most likely to be captured by a backup,
	// an image layer, or a CI artefact. Silently falling back to a
	// plaintext file there turned a credential-at-rest downgrade into
	// the DEFAULT behaviour on the platforms that least want it.
	//
	// With this gate, the plaintext store is only used when the operator
	// has said so, and every read of it says so out loud.
	allowPlaintextEnv = "FF_ALLOW_PLAINTEXT_CREDENTIALS"
)

// CredentialSource names where a token came from. It is reported by
// `ff doctor` and `ff whoami` so the operator can see WHICH store is
// holding the session, and whether that store is protected.
type CredentialSource string

const (
	// SourceEnv is the FF_TOKEN environment variable — the supported
	// path for CI and headless containers.
	SourceEnv CredentialSource = "env"
	// SourceKeyring is the OS keychain — the default on a desktop.
	SourceKeyring CredentialSource = "keyring"
	// SourceFile is the plaintext file at ~/.ff/credentials.json. It is
	// only reachable when explicitly enabled, and it warns.
	SourceFile CredentialSource = "file"
	// SourceProfile is the active profile's token, read from the keyring.
	SourceProfile CredentialSource = "profile"
)

// credentialResolution is the outcome of resolving credentials: the
// credentials themselves plus the store they came from.
type credentialResolution struct {
	Credentials *Credentials
	Source      CredentialSource
}

// plaintextAllowed reports whether the operator has opted into the
// plaintext credential store.
func plaintextAllowed() bool {
	v := strings.TrimSpace(os.Getenv(allowPlaintextEnv))
	return v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
}

// warnPlaintextStore tells the operator, on stderr, that a secret is being
// read from a file that is not protected by the OS keychain.
func warnPlaintextStore(path string) {
	fmt.Fprintf(os.Stderr,
		"⚠️  Reading credentials from %s — this file is not protected by the OS keychain.\n"+
			"   Set %s=1 to allow this, or remove the file and run 'ff login'.\n",
		path, allowPlaintextEnv)
}

// Credentials stores the authenticated user's identity and token.
type Credentials struct {
	Version      string    `json:"version"`
	User         UserInfo  `json:"user"`
	Token        string    `json:"token"`
	TokenType    string    `json:"token_type"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	ExpiresAt    time.Time `json:"expires_at"`
	CreatedAt    time.Time `json:"created_at"`
}

// UserInfo holds the authenticated user's profile.
type UserInfo struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Email     string `json:"email"`
	Provider  string `json:"provider"`
	AvatarURL string `json:"avatar_url,omitempty"`
	Plan      string `json:"plan,omitempty"`
}

func credentialsPath() (string, error) {
	return filepath.Join(ffHomeDir(), "credentials.json"), nil
}

// requireAuth is a convenience wrapper that returns a CLIError-tagged
// "not logged in" error so callers can short-circuit before doing any
// manifest, network, or filesystem work. It directs the user to `ff login`.
func requireAuth() (*Credentials, error) {
	creds, err := LoadCredentials()
	if err != nil {
		return nil, NewCLIError(err, ExitCodeAuthError, "not logged in\n   → Run: ff login")
	}
	return creds, nil
}

// LoadCredentials resolves the session token.
//
// THE PRECEDENCE, AND WHY
// -----------------------
//  1. An active PROFILE's token, read from the OS keyring. A profile is
//     an explicit "use this session" instruction, so it outranks the
//     ambient session — but its token still lives in the keychain, not in
//     the YAML file.
//  2. FF_TOKEN. This is the supported path for CI, containers and other
//     headless environments, and it is explicit by construction.
//  3. The OS keychain — the default on a desktop.
//  4. The plaintext file, ONLY when FF_ALLOW_PLAINTEXT_CREDENTIALS=1.
//
// There is no implicit plaintext path. Previously the keyring error was
// treated as "use the file", which made the downgrade the default on
// exactly the machines where it is least acceptable.
func LoadCredentials() (*Credentials, error) {
	res, err := resolveCredentials()
	if err != nil {
		return nil, err
	}
	return res.Credentials, nil
}

// resolveCredentials is LoadCredentials with the source preserved.
func resolveCredentials() (credentialResolution, error) {
	// 1. An explicitly active profile.
	if name := activeProfileNameAny(); name != "" {
		entry, err := GetProfile(name)
		if err == nil && entry != nil {
			token, tokErr := profileToken(name)
			if tokErr == nil && token != "" {
				creds, err := profileCredentialsFromEntry(entry, token)
				if err != nil {
					return credentialResolution{}, err
				}
				return credentialResolution{Credentials: creds, Source: SourceProfile}, nil
			}
			// A profile with no token in the keyring must NOT silently
			// fall back to a stale token written by an older build — but
			// it MAY fall through to the ambient session below, which is
			// what happens here.
		}
	}

	// 2. FF_TOKEN — the headless / CI path.
	if tok := strings.TrimSpace(os.Getenv("FF_TOKEN")); tok != "" {
		return credentialResolution{
			Credentials: &Credentials{
				Version:   "1.0.0",
				Token:     tok,
				TokenType: "Bearer",
				User:      UserInfo{Username: "token", Provider: "env"},
			},
			Source: SourceEnv,
		}, nil
	}

	// 3. The OS keychain.
	if data, err := keyring.Get(keyringService, keyringUser); err == nil {
		var creds Credentials
		if err := json.Unmarshal([]byte(data), &creds); err == nil {
			if !creds.ExpiresAt.IsZero() && time.Now().After(creds.ExpiresAt) {
				return credentialResolution{}, fmt.Errorf("your session has expired\n   → Run: ff login")
			}
			return credentialResolution{Credentials: &creds, Source: SourceKeyring}, nil
		}
	}

	// 4. The plaintext file — only when explicitly allowed.
	return resolvePlaintextCredentials()
}

// resolvePlaintextCredentials reads the plaintext store, refusing it
// unless the operator opted in.
func resolvePlaintextCredentials() (credentialResolution, error) {
	path := canonicalCredentialsPath()
	if path == "" {
		return credentialResolution{}, fmt.Errorf("not logged in\n   → Run: ff login")
	}

	creds, loadErr := loadCredentialsFromFile()
	if loadErr != nil {
		return credentialResolution{}, loadErr
	}

	if !plaintextAllowed() {
		return credentialResolution{}, fmt.Errorf(
			"not logged in: %s holds a token but the plaintext credential store is disabled.\n"+
				"   → Run: ff login, set FF_TOKEN, or set %s=1 to allow the plaintext store at %s",
			path, allowPlaintextEnv, path)
	}
	warnPlaintextStore(path)
	return credentialResolution{Credentials: creds, Source: SourceFile}, nil
}

// ActiveCredentialSource reports which store supplied the current session
// token, or an empty string when no credentials resolve. It is used by
// `ff doctor` and `ff whoami`.
func ActiveCredentialSource() CredentialSource {
	res, err := resolveCredentials()
	if err != nil {
		return ""
	}
	return res.Source
}

// activeProfileEntry resolves the active profile (if any) via the same
// precedence chain as activeProfileName in profile_store.go. Returns nil
// when no profile is active or the profile does not exist. Safe to call
// before the cobra root command has finished initializing.
func activeProfileEntry() *ProfileEntry {
	name := activeProfileNameAny()
	if name == "" {
		return nil
	}
	entry, err := GetProfile(name)
	if err != nil || entry == nil {
		return nil
	}
	return entry
}

// profileCredentialsFromEntry adapts a profile entry into the *Credentials
// shape callers expect. The token is the profile's stored token; the user
// info is synthesized from the profile username.
func profileCredentialsFromEntry(entry *ProfileEntry, token string) (*Credentials, error) {
	username := entry.Username
	if username == "" {
		username = "unknown"
	}
	creds := &Credentials{
		Version:   "1.0.0",
		Token:     token,
		TokenType: "Bearer",
		User: UserInfo{
			Username: username,
			Provider: entry.Provider,
		},
	}
	if entry.ExpiresAt != "" {
		if t, err := time.Parse(time.RFC3339, entry.ExpiresAt); err == nil {
			creds.ExpiresAt = t
			if time.Now().After(creds.ExpiresAt) {
				return nil, fmt.Errorf("profile %q session has expired\n   → Run: ff use <name> --refresh, or ff login", entry.Name)
			}
		}
	}
	return creds, nil
}

// loadCredentialsFromFile reads credentials from disk.
// Tries the canonical path first (~/.ff/credentials.json), then falls back to
// the legacy path (~/.functionfly/credentials.json) used by earlier CLI
// versions. Migrates the legacy file to the canonical path on first read so
// subsequent lookups are fast.
func loadCredentialsFromFile() (*Credentials, error) {
	creds, err := loadFromPath(canonicalCredentialsPath())
	if err == nil {
		return creds, nil
	}
	if !errors.Is(err, errCredentialsMissing) {
		return nil, err
	}
	legacyPath := legacyCredentialsPath()
	if legacyPath == "" {
		return nil, fmt.Errorf("not logged in\n   → Run: ff login")
	}
	creds, legacyErr := loadFromPath(legacyPath)
	if legacyErr != nil {
		// Neither path had credentials — preserve the user-friendly
		// "not logged in" wording for callers (and `ff whoami`).
		return nil, fmt.Errorf("not logged in\n   → Run: ff login")
	}
	// Atomically copy the legacy file into the canonical path, then
	// remove the legacy file. If the rename fails, leave both files
	// in place rather than losing the user's credentials.
	if err := copyFileAtomic(legacyPath, canonicalCredentialsPath(), 0o600); err == nil {
		if rmErr := os.Remove(legacyPath); rmErr == nil {
			fmt.Fprintf(os.Stderr, "⚠️  Migrated credentials from ~/.functionfly/credentials.json → ~/.ff/credentials.json\n")
		}
	}
	return creds, nil
}

// errCredentialsMissing is the sentinel returned when a credentials file does not exist.
var errCredentialsMissing = fmt.Errorf("credentials file missing")

// loadFromPath reads, decodes, and validates a credentials file at the given path.
func loadFromPath(path string) (*Credentials, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errCredentialsMissing
		}
		return nil, fmt.Errorf("could not read credentials: %w", err)
	}
	var creds Credentials
	if err := json.Unmarshal(data, &creds); err != nil {
		return nil, fmt.Errorf("credentials file is corrupted\n   → Run: ff login")
	}
	if !creds.ExpiresAt.IsZero() && time.Now().After(creds.ExpiresAt) {
		return nil, fmt.Errorf("your session has expired\n   → Run: ff login")
	}
	return &creds, nil
}

func canonicalCredentialsPath() string {
	return filepath.Join(ffHomeDir(), "credentials.json")
}

func legacyCredentialsPath() string {
	// FF_HOME is an isolated state directory (tests, CI, sandboxes): never
	// import credentials from the real user's home into it.
	if strings.TrimSpace(os.Getenv("FF_HOME")) != "" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".functionfly", "credentials.json")
}

// SaveCredentials writes credentials to the OS keychain, with a file-based fallback.
func SaveCredentials(creds *Credentials) error {
	data, err := json.Marshal(creds)
	if err != nil {
		return fmt.Errorf("could not serialize credentials: %w", err)
	}

	// Try OS keychain first
	if err := keyring.Set(keyringService, keyringUser, string(data)); err != nil {
		// The keychain is unavailable — headless Linux, CI, a container.
		//
		// Writing the token to a plaintext file there is a credential-at-
		// rest DOWNGRADE, and those are exactly the environments where
		// such a file is most likely to be captured by a backup, an
		// image layer, or a CI artefact. So the fallback is opt-in: the
		// operator has to say so.
		if !plaintextAllowed() {
			return fmt.Errorf(
				"the OS keychain is unavailable (%v), so the session token cannot be stored securely.\n"+
					"   → Set %s=1 to store it in %s instead (plaintext, mode 0600), or use FF_TOKEN in CI",
				err, allowPlaintextEnv, "~/.ff/credentials.json")
		}
		if err := saveCredentialsToFile(creds); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr,
			"⚠️  OS keychain unavailable — credentials saved to ~/.ff/credentials.json (chmod 600, not protected by the keychain)\n")
		return nil
	}

	// Keychain write succeeded — remove any legacy file to avoid confusion
	_ = deleteCredentialsFile()
	return nil
}

// saveCredentialsToFile writes credentials to disk (legacy fallback).
func saveCredentialsToFile(creds *Credentials) error {
	path, err := credentialsPath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return fmt.Errorf("could not serialize credentials: %w", err)
	}
	return writeFileAtomic(path, data, 0o600)
}

// DeleteCredentials removes credentials from both the OS keychain and disk.
func DeleteCredentials() error {
	// Remove from keychain (ignore if not found)
	_ = keyring.Delete(keyringService, keyringUser)
	// Remove legacy file
	return deleteCredentialsFile()
}

// deleteCredentialsFile removes the credentials file from disk.
func deleteCredentialsFile() error {
	path, err := credentialsPath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("could not remove credentials: %w", err)
	}
	return nil
}

// IsLoggedIn returns true if valid credentials exist.
func IsLoggedIn() bool {
	_, err := LoadCredentials()
	return err == nil
}

// RefreshCredentials attempts to refresh an expired or expiring credential's token.
// If the stored credentials have a refresh_token, it calls POST /auth/refresh with
// the refresh_token and updates the stored credentials. Returns the new Credentials
// or an error if refresh fails.
func RefreshCredentials(ctx context.Context) (*Credentials, error) {
	creds, err := LoadCredentials()
	if err != nil {
		return nil, err
	}
	if creds.RefreshToken == "" {
		return nil, fmt.Errorf("no refresh token available\n   → Run: ff login")
	}

	baseURL := resolveBaseURL()
	payload, err := json.Marshal(map[string]string{"refresh_token": creds.RefreshToken})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", baseURL+"/v1/auth/refresh", strings.NewReader(string(payload)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "ff-cli/"+cliVersionShort())

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("refresh request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("token refresh failed (HTTP %d): %s", resp.StatusCode, string(body))
	}

	var out struct {
		Token        string `json:"token"`
		RefreshToken string `json:"refresh_token,omitempty"`
		ExpiresAt    string `json:"expires_at"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("invalid refresh response: %w", err)
	}
	if out.Token == "" {
		return nil, fmt.Errorf("refresh response missing token")
	}

	creds.Token = out.Token
	if out.RefreshToken != "" {
		creds.RefreshToken = out.RefreshToken
	}
	creds.ExpiresAt = resolveTokenExpiry(out.Token, out.ExpiresAt)

	if err := SaveCredentials(creds); err != nil {
		return nil, fmt.Errorf("could not save refreshed credentials: %w", err)
	}
	return creds, nil
}

// SessionExpiresIn returns a human-readable string describing when the session expires,
// or an empty string if there are no credentials or the expiry is unset.
func SessionExpiresIn() string {
	creds, err := LoadCredentials()
	if err != nil || creds.ExpiresAt.IsZero() {
		return ""
	}
	remaining := time.Until(creds.ExpiresAt)
	if remaining <= 0 {
		return "expired"
	}
	if remaining < 24*time.Hour {
		return fmt.Sprintf("%.0f hours", remaining.Hours())
	}
	days := int(remaining.Hours() / 24)
	return fmt.Sprintf("%d days", days)
}

// resolveAuthorName returns (author, name) either from an optional positional
// "author/name" argument or by reading functionfly.jsonc + stored credentials.
// When the manifest must be loaded, auth is checked first so the user gets
// the correct next-step hint (`ff login` vs `ff init`).
func resolveAuthorName(args []string) (author, name string, err error) {
	if len(args) > 0 {
		parts := splitAuthorName(args[0])
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return "", "", fmt.Errorf("invalid argument %q — expected author/name", args[0])
		}
		return parts[0], parts[1], nil
	}
	creds, cerr := requireAuth()
	if cerr != nil {
		return "", "", cerr
	}
	manifest, merr := LoadManifest("")
	if merr != nil {
		return "", "", fmt.Errorf("no functionfly.jsonc found — run 'ff init' or pass author/name as argument")
	}
	return creds.User.Username, manifest.Name, nil
}

func splitAuthorName(s string) []string {
	for i, c := range s {
		if c == '/' {
			return []string{s[:i], s[i+1:]}
		}
	}
	return []string{s}
}
