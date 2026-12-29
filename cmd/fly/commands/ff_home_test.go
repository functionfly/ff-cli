package commands

import (
	"path/filepath"
	"testing"
)

// FF_HOME must redirect every ff state file, not only profiles.yaml and
// history.jsonl; otherwise a sandboxed run still reads and writes the real
// user's ~/.ff/config.yaml, aliases.yaml and credentials.json.
func TestFFHomeRedirectsStatePaths(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FF_HOME", dir)

	wantCredentials := filepath.Join(dir, "credentials.json")
	if got, err := credentialsPath(); err != nil || got != wantCredentials {
		t.Errorf("credentialsPath() = (%q, %v), want %q", got, err, wantCredentials)
	}
	if got := canonicalCredentialsPath(); got != wantCredentials {
		t.Errorf("canonicalCredentialsPath() = %q, want %q", got, wantCredentials)
	}
	if got := legacyCredentialsPath(); got != "" {
		t.Errorf("legacyCredentialsPath() = %q, want empty when FF_HOME is set", got)
	}

	wantConfig := filepath.Join(dir, "config.yaml")
	if got, err := configPath(); err != nil || got != wantConfig {
		t.Errorf("configPath() = (%q, %v), want %q", got, err, wantConfig)
	}

	wantAliases := filepath.Join(dir, "aliases.yaml")
	if got, err := AliasesPath(); err != nil || got != wantAliases {
		t.Errorf("AliasesPath() = (%q, %v), want %q", got, err, wantAliases)
	}
}
