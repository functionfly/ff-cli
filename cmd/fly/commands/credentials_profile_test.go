package commands

import (
	"os"
	"testing"
)

func TestLoadCredentialsProfilePreference(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FF_HOME", dir)
	// Clear any inherited env.
	t.Setenv("FF_TOKEN", "")
	t.Setenv("FF_API_URL", "")
	// Reset caches.
	profileStoreMu.Lock()
	profilesFile = ProfilesFile{}
	profileStoreMu.Unlock()
	ClearProfilesCache()

	// Write a profile. The token goes to the OS keychain, NOT into
	// profiles.yaml — a profile token in a plain file would shadow the
	// keyring session, which is the downgrade this design removes.
	keyringAvailable(t)
	pf := ProfilesFile{Version: "1", Profiles: map[string]ProfileEntry{
		"prod": {APIURL: "https://api.prod.example.com", Username: "alice"},
	}}
	if err := saveProfiles(&pf); err != nil {
		t.Fatalf("saveProfiles: %v", err)
	}
	if err := setProfileToken("prod", "ff_prod_token"); err != nil {
		t.Fatalf("setProfileToken: %v", err)
	}
	t.Cleanup(func() { deleteProfileToken("prod") })
	CurrentProfileName() // ensure cached
	SetCurrentProfile("prod")

	creds, err := LoadCredentials()
	if err != nil {
		t.Fatalf("LoadCredentials: %v", err)
	}
	if creds.Token != "ff_prod_token" {
		t.Errorf("token = %q, want ff_prod_token", creds.Token)
	}
	if creds.User.Username != "alice" {
		t.Errorf("username = %q, want alice", creds.User.Username)
	}
}

// TestApplyProfileOverwritesEnv verifies that explicit profile selection
// (via --profile flag or FF_PROFILE) wins over already-exported FF_TOKEN,
// so users in CI can override a default-exported token with `ff --profile
// prod <cmd>`.
func TestApplyProfileOverwritesEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FF_HOME", dir)
	t.Setenv("FF_PROFILE", "prod")
	t.Setenv("FF_TOKEN", "ff_default_token")
	t.Setenv("FF_API_URL", "https://default.example.com")
	profileStoreMu.Lock()
	profilesFile = ProfilesFile{}
	profileStoreMu.Unlock()
	ClearProfilesCache()

	keyringAvailable(t)
	pf := ProfilesFile{Version: "1", Profiles: map[string]ProfileEntry{
		"prod": {APIURL: "https://api.prod.example.com"},
	}}
	if err := saveProfiles(&pf); err != nil {
		t.Fatalf("saveProfiles: %v", err)
	}
	if err := setProfileToken("prod", "ff_prod_token"); err != nil {
		t.Fatalf("setProfileToken: %v", err)
	}
	t.Cleanup(func() { deleteProfileToken("prod") })

	ApplyProfileToCredentials()

	// The profile token must NOT be exported into FF_TOKEN (child processes
	// inherit the environment). It is still the resolved credential because
	// LoadCredentials reads the active profile's token from the keyring.
	if got := os.Getenv("FF_TOKEN"); got != "ff_default_token" {
		t.Errorf("FF_TOKEN = %q, want ff_default_token (profile token must not be exported)", got)
	}
	if got := os.Getenv("FF_API_URL"); got != "https://api.prod.example.com" {
		t.Errorf("FF_API_URL = %q, want https://api.prod.example.com", got)
	}
	creds, err := LoadCredentials()
	if err != nil {
		t.Fatalf("LoadCredentials: %v", err)
	}
	if creds.Token != "ff_prod_token" {
		t.Errorf("resolved token = %q, want ff_prod_token", creds.Token)
	}
}

func TestParseEnvBytesMultilineAndShebang(t *testing.T) {
	in := []byte(`# a real comment
export FOO="line one
line two"
BAR='single
quoted
multiline'
PRIVATE_KEY="-----BEGIN PRIVATE KEY-----
abcdefghijklmnop
-----END PRIVATE KEY-----"
EMPTY=""
PLAIN=hello
SHEBANG=#! /bin/sh
`)
	got := parseEnvBytes(in)
	want := map[string]string{
		"FOO":         "line one\nline two",
		"BAR":         "single\nquoted\nmultiline",
		"PRIVATE_KEY": "-----BEGIN PRIVATE KEY-----\nabcdefghijklmnop\n-----END PRIVATE KEY-----",
		"PLAIN":       "hello",
		"SHEBANG":     "#! /bin/sh",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d: %+v", len(got), len(want), got)
	}
	for _, kv := range got {
		if w, ok := want[kv.Key]; !ok {
			t.Errorf("unexpected key %q", kv.Key)
		} else if kv.Value != w {
			t.Errorf("%s = %q, want %q", kv.Key, kv.Value, w)
		}
	}
}
