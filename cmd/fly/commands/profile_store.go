package commands

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/zalando/go-keyring"
	"gopkg.in/yaml.v3"
)

// ProfileEntry is one row in ~/.ff/profiles.yaml: the credentials + endpoint
// needed to talk to a particular FunctionFly environment (e.g. prod, staging,
// a customer's tenant, a local ff-dev server).
type ProfileEntry struct {
	APIURL    string `yaml:"api_url"    json:"api_url"`
	Namespace string `yaml:"namespace"  json:"namespace"`
	// Token is NEVER written to profiles.yaml.
	//
	// The token lives in the OS keychain under the key
	// "cli-profile/<name>"; the YAML file holds only the non-secret
	// metadata. Both tags exclude it so that no serialisation path —
	// yaml.Marshal, json.Marshal, a future field addition — can leak a
	// bearer token onto disk. This is what removes the DOWNGRADE: a
	// profile can no longer shadow a keyring-protected session with a
	// plaintext one.
	Token     string `yaml:"-"          json:"-"`
	Username  string `yaml:"username"   json:"username,omitempty"`
	Provider  string `yaml:"provider"   json:"provider,omitempty"`
	ExpiresAt string `yaml:"expires_at" json:"expires_at,omitempty"`
	Name      string `yaml:"-"          json:"name,omitempty"` // populated when loaded via GetProfile
}

// ProfilesFile is the on-disk shape of ~/.ff/profiles.yaml.
// Profiles is keyed by profile name. Current is the "active" pointer; when
// set, every LoadCredentials / API client construction prefers the named
// profile over the canonical ~/.ff/credentials.json file.
type ProfilesFile struct {
	Version  string                  `yaml:"version"  json:"version"`
	Current  string                  `yaml:"current"  json:"current"`
	Profiles map[string]ProfileEntry `yaml:"profiles" json:"profiles"`
}

var (
	profileStoreMu sync.Mutex
	profilePathFn  = defaultProfilePath
)

// defaultProfilePath returns ~/.ff/profiles.yaml. Honours FF_HOME when
// set so tests and CI can redirect every ff config file via a single
// environment variable.
func defaultProfilePath() (string, error) {
	return filepath.Join(ffHomeDir(), "profiles.yaml"), nil
}

// ffHomeDir returns the directory under which all ff state files live.
// Honours $FF_HOME first; falls back to $HOME/.ff.
func ffHomeDir() string {
	if v := strings.TrimSpace(os.Getenv("FF_HOME")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		// Last resort: tmp. Better than panicking on a missing home.
		return filepath.Join(os.TempDir(), ".ff")
	}
	return filepath.Join(home, ".ff")
}

// ProfilePath returns the on-disk path to profiles.yaml. Exposed for tests
// and for `ff profile show --path` style diagnostics.
func ProfilePath() (string, error) {
	return profilePathFn()
}

// profilesFile is the package-level mutable cache used so callers can mutate
// (add/remove/set-current) and immediately read back. It's loaded lazily.
var profilesFile ProfilesFile

// loadProfiles reads profiles.yaml from disk, returning an empty (but valid)
// struct if the file doesn't exist yet. Subsequent calls return the cached
// value; use ClearProfilesCache() in tests.
func loadProfiles() (*ProfilesFile, error) {
	profileStoreMu.Lock()
	defer profileStoreMu.Unlock()
	path, err := ProfilePath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			profilesFile = ProfilesFile{
				Version:  "1.0.0",
				Profiles: map[string]ProfileEntry{},
			}
			return &profilesFile, nil
		}
		return nil, fmt.Errorf("could not read profiles: %w", err)
	}
	pf := ProfilesFile{Profiles: map[string]ProfileEntry{}}
	if err := yaml.Unmarshal(data, &pf); err != nil {
		return nil, fmt.Errorf("invalid profiles.yaml: %w", err)
	}
	if pf.Profiles == nil {
		pf.Profiles = map[string]ProfileEntry{}
	}
	// A file written by an older build may still carry tokens in the YAML.
	// ProfileEntry.Token is tagged yaml:"-" so it is never marshalled, which
	// also means the normal unmarshal above ignores the legacy key. Read the
	// legacy tokens through a separate shape and hand them to the migration.
	type legacyEntry struct {
		Token string `yaml:"token"`
	}
	var legacy struct {
		Profiles map[string]legacyEntry `yaml:"profiles"`
	}
	if err := yaml.Unmarshal(data, &legacy); err == nil {
		for name, le := range legacy.Profiles {
			if le.Token == "" {
				continue
			}
			if entry, ok := pf.Profiles[name]; ok && entry.Token == "" {
				entry.Token = le.Token
				pf.Profiles[name] = entry
			}
		}
	}
	// Move any legacy tokens into the keyring and rewrite the file without them.
	if migrateLegacyProfileTokens(&pf) {
		if err := saveProfiles(&pf); err != nil {
			// A failure to rewrite is not fatal — the tokens are already
			// in the keyring and the resolver prefers the keyring. The
			// next write will clean the file.
			_ = err
		}
	}
	profilesFile = pf
	return &profilesFile, nil
}

// ClearProfilesCache resets the in-memory profile cache. Tests use this to
// simulate fresh loads after mutating files behind the package's back.
func ClearProfilesCache() {
	profileStoreMu.Lock()
	defer profileStoreMu.Unlock()
	profilesFile = ProfilesFile{}
}

// saveProfiles atomically writes pf to disk. Always rewrites the on-disk
// version, even if the in-memory cache was loaded fresh — this protects
// against accidentally clearing other tools' writes if a profile command
// races with a login flow.
func saveProfiles(pf *ProfilesFile) error {
	path, err := ProfilePath()
	if err != nil {
		return err
	}
	if pf.Profiles == nil {
		pf.Profiles = map[string]ProfileEntry{}
	}
	data, err := yaml.Marshal(pf)
	if err != nil {
		return fmt.Errorf("could not serialize profiles: %w", err)
	}
	return writeFileAtomic(path, data, 0o600)
}

// SetProfile writes (or overwrites) a profile by name. Empty fields are kept
// as-is so partial updates (e.g. updating just the token) work.
func SetProfile(name string, entry ProfileEntry) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("profile name cannot be empty")
	}
	pf, err := loadProfiles()
	if err != nil {
		return err
	}
	profileStoreMu.Lock()
	defer profileStoreMu.Unlock()
	if existing, ok := pf.Profiles[name]; ok {
		if entry.APIURL == "" {
			entry.APIURL = existing.APIURL
		}
		if entry.Token == "" {
			entry.Token = existing.Token
		}
		if entry.Namespace == "" {
			entry.Namespace = existing.Namespace
		}
		if entry.Username == "" {
			entry.Username = existing.Username
		}
	}
	if entry.APIURL != "" {
		safe, err := sanitizeAPIBaseURL(entry.APIURL)
		if err != nil {
			return err
		}
		entry.APIURL = safe
	}
	// Persist the token in the OS keychain, never in the YAML file.
	if entry.Token != "" {
		if err := setProfileToken(name, entry.Token); err != nil {
			return fmt.Errorf("could not store the profile token in the OS keychain: %w", err)
		}
		// The token now lives in the keyring; drop it from the entry so
		// it cannot reach the YAML.
		entry.Token = ""
	}

	pf.Profiles[name] = entry
	return saveProfiles(pf)
}

// setProfileToken stores a profile's token in the OS keychain.
func setProfileToken(name, token string) error {
	return keyring.Set(keyringService, profileKeyringPrefix+name, token)
}

// profileToken reads a profile's token from the OS keychain.
func profileToken(name string) (string, error) {
	return keyring.Get(keyringService, profileKeyringPrefix+name)
}

// deleteProfileToken removes a profile's token from the OS keychain.
func deleteProfileToken(name string) {
	_ = keyring.Delete(keyringService, profileKeyringPrefix+name)
}

// migrateLegacyProfileTokens moves tokens written by an older build (which
// stored them in the YAML) into the keyring, and rewrites the file without
// them.
//
// A stale token left in the YAML would otherwise shadow the keyring
// session, which is the exact downgrade this change removes. The migration
// runs once, on read, and is a no-op for a file that never had tokens.
func migrateLegacyProfileTokens(pf *ProfilesFile) bool {
	migrated := false
	for name, entry := range pf.Profiles {
		if entry.Token == "" {
			continue
		}
		// Only migrate if the keyring does not already hold a token for
		// this profile — the keyring is the newer, authoritative store.
		if existing, err := profileToken(name); err != nil || existing == "" {
			if err := setProfileToken(name, entry.Token); err != nil {
				// The keyring is unavailable; leave the token in place
				// rather than losing the user's session. The next read
				// will try again.
				continue
			}
		}
		entry.Token = ""
		pf.Profiles[name] = entry
		migrated = true
	}
	return migrated
}

// GetProfile fetches a single profile entry. Returns (nil, nil) if missing so
// callers can distinguish "not found" from I/O errors.
func GetProfile(name string) (*ProfileEntry, error) {
	pf, err := loadProfiles()
	if err != nil {
		return nil, err
	}
	profileStoreMu.Lock()
	defer profileStoreMu.Unlock()
	e, ok := pf.Profiles[name]
	if !ok {
		return nil, nil
	}
	cp := e
	cp.Name = name
	// The token is not in the YAML; read it from the keyring.
	if tok, err := profileToken(name); err == nil {
		cp.Token = tok
	}
	return &cp, nil
}

// ListProfiles returns a stable-ordered copy of every profile in the file.
// The active profile (pf.Current) is recorded so the caller can mark it.
func ListProfiles() ([]string, map[string]ProfileEntry, string, error) {
	pf, err := loadProfiles()
	if err != nil {
		return nil, nil, "", err
	}
	profileStoreMu.Lock()
	defer profileStoreMu.Unlock()
	names := make([]string, 0, len(pf.Profiles))
	cp := map[string]ProfileEntry{}
	for k, v := range pf.Profiles {
		names = append(names, k)
		cp[k] = v
	}
	return names, cp, pf.Current, nil
}

// RemoveProfile deletes a profile by name. Returns an error if the active
// profile is removed and there is no replacement — caller should follow up
// with SetCurrentProfile if a different profile should become active.
func RemoveProfile(name string) error {
	// The token lives in the keyring; remove it with the profile.
	defer deleteProfileToken(name)
	pf, err := loadProfiles()
	if err != nil {
		return err
	}
	profileStoreMu.Lock()
	defer profileStoreMu.Unlock()
	if _, ok := pf.Profiles[name]; !ok {
		return fmt.Errorf("profile %q does not exist", name)
	}
	delete(pf.Profiles, name)
	if pf.Current == name {
		pf.Current = ""
	}
	return saveProfiles(pf)
}

// SetCurrentProfile marks name as the active profile. The profile must exist
// first; callers should call SetProfile before SetCurrentProfile.
func SetCurrentProfile(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("profile name cannot be empty")
	}
	pf, err := loadProfiles()
	if err != nil {
		return err
	}
	profileStoreMu.Lock()
	defer profileStoreMu.Unlock()
	if _, ok := pf.Profiles[name]; !ok {
		return fmt.Errorf("profile %q does not exist", name)
	}
	pf.Current = name
	return saveProfiles(pf)
}

// CurrentProfileName returns the active profile (or "" if none).
func CurrentProfileName() string {
	pf, err := loadProfiles()
	if err != nil {
		return ""
	}
	profileStoreMu.Lock()
	defer profileStoreMu.Unlock()
	return pf.Current
}

// ApplyProfileToCredentials pushes a profile's API URL into the process
// environment so the existing URL resolvers pick it up. Honours --profile,
// env FF_PROFILE, then profiles.yaml's "current" pointer.
//
// The token is deliberately NOT copied into FF_TOKEN. LoadCredentials reads
// the active profile's token from the OS keychain directly (profiles outrank
// FF_TOKEN), and putting it in the environment would hand it to every child
// process the CLI spawns — compilers, bundlers and package managers that
// run dependency build scripts.
func ApplyProfileToCredentials() {
	explicit := CLIProfileName != "" || strings.TrimSpace(os.Getenv("FF_PROFILE")) != ""
	name := activeProfileName()
	if name == "" {
		return
	}
	entry, err := GetProfile(name)
	if err != nil || entry == nil {
		return
	}
	if entry.APIURL == "" {
		return
	}
	safe, err := sanitizeAPIBaseURL(entry.APIURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "⚠️  Ignoring unsafe API URL in profile %q: %v\n", name, err)
		return
	}
	if explicit || os.Getenv("FF_API_URL") == "" {
		_ = os.Setenv("FF_API_URL", safe)
	}
}

// activeProfileName resolves the active profile using the priority list:
// --profile flag → FF_PROFILE env → profiles.yaml "current".
func activeProfileName() string {
	if CLIProfileName != "" {
		return CLIProfileName
	}
	return activeProfileNameAny()
}

// activeProfileNameAny skips the CLI flag check (which is irrelevant for
// helpers that need to consult the profile during early init, before the
// cobra root command has wired up its persistent flags).
func activeProfileNameAny() string {
	if env := strings.TrimSpace(os.Getenv("FF_PROFILE")); env != "" {
		return env
	}
	return CurrentProfileName()
}

// CLIProfileName is the value of the global --profile flag. Set by
// PersistentPreRun in root.go so ApplyProfileToCredentials() can read it
// before APIClient construction.
var CLIProfileName = ""

// LoadCredentialsWithProfile is a drop-in replacement for LoadCredentials
// that prefers the active profile. Falls back to the regular file-based
// credentials when no profile is selected or the profile lacks a token.
func LoadCredentialsWithProfile() (*Credentials, error) {
	name := activeProfileName()
	if name == "" {
		return LoadCredentials()
	}
	entry, err := GetProfile(name)
	if err != nil || entry == nil {
		return LoadCredentials()
	}
	if entry.Token == "" {
		return LoadCredentials()
	}
	username := entry.Username
	return &Credentials{
		Version: "1.0.0",
		User: UserInfo{
			Username: username,
		},
		Token:     entry.Token,
		TokenType: "Bearer",
	}, nil
}
