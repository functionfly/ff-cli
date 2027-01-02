package commands

import (
	"testing"
)

// mustTestAPIClient builds an API client with an explicit token, failing
// the test if the base URL does not pass the TLS guard.
func mustTestAPIClient(t *testing.T, token string) *APIClient {
	t.Helper()
	c, err := NewAPIClientWithToken(token)
	if err != nil {
		t.Fatalf("NewAPIClientWithToken: %v", err)
	}
	return c
}

func TestResolveBaseURLRejectsInsecureHTTP(t *testing.T) {
	t.Setenv("FF_HOME", t.TempDir())
	t.Setenv("FF_API_URL", "http://example.com")

	if _, err := resolveBaseURL(); err == nil {
		t.Fatal("resolveBaseURL accepted a non-loopback plain-HTTP URL")
	}
	if _, err := NewAPIClientWithToken("tok"); err == nil {
		t.Fatal("NewAPIClientWithToken accepted a non-loopback plain-HTTP URL")
	}
}

func TestResolveBaseURLAcceptsLoopbackHTTP(t *testing.T) {
	t.Setenv("FF_HOME", t.TempDir())
	t.Setenv("FF_API_URL", "http://127.0.0.1:8787/")

	got, err := resolveBaseURL()
	if err != nil {
		t.Fatalf("resolveBaseURL: %v", err)
	}
	if got != "http://127.0.0.1:8787" {
		t.Errorf("resolveBaseURL = %q, want http://127.0.0.1:8787", got)
	}
}

func TestGenerateStateIsRandomAndNotFallback(t *testing.T) {
	a, err := generateState()
	if err != nil {
		t.Fatalf("generateState: %v", err)
	}
	b, err := generateState()
	if err != nil {
		t.Fatalf("generateState: %v", err)
	}
	if a == "" || b == "" {
		t.Fatal("generateState returned an empty state")
	}
	if a == "fallback-state" || b == "fallback-state" {
		t.Fatal("generateState returned the old fixed fallback state")
	}
	if a == b {
		t.Fatal("generateState returned the same value twice")
	}
}

func TestSetConfigKeyValidatesAPIURL(t *testing.T) {
	cfg := &GlobalConfig{}
	if err := setConfigKey(cfg, "api.url", "http://example.com"); err == nil {
		t.Fatal("setConfigKey accepted a non-loopback plain-HTTP api.url")
	}
	if err := setConfigKey(cfg, "api.url", "http://127.0.0.1:8787/"); err != nil {
		t.Fatalf("setConfigKey rejected loopback HTTP: %v", err)
	}
	if cfg.API.URL != "http://127.0.0.1:8787" {
		t.Errorf("api.url = %q, want trailing slash stripped", cfg.API.URL)
	}
	if err := setConfigKey(cfg, "api.url", "https://api.example.com/"); err != nil {
		t.Fatalf("setConfigKey rejected https URL: %v", err)
	}
	if cfg.API.URL != "https://api.example.com" {
		t.Errorf("api.url = %q, want https://api.example.com", cfg.API.URL)
	}
}

func TestSetProfileRejectsInsecureAPIURL(t *testing.T) {
	withTempProfiles(t)
	if err := SetProfile("bad", ProfileEntry{APIURL: "http://example.com"}); err == nil {
		t.Fatal("SetProfile accepted a non-loopback plain-HTTP API URL")
	}
}
