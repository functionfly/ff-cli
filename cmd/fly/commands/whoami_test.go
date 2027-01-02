package commands

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeStubCredentials writes a minimal credentials.json under $HOME/.ff/
// so the in-process credential loader can find it for whoami and friends.
func writeStubCredentials(t *testing.T, home string, token, username, email, provider string) {
	t.Helper()
	// The plaintext credential store is OPT-IN: the CLI refuses to read it
	// unless FF_ALLOW_PLAINTEXT_CREDENTIALS is set. A test that uses this
	// helper must opt in — that is exactly what the gate is for.
	t.Setenv("FF_ALLOW_PLAINTEXT_CREDENTIALS", "1")
	// os.UserHomeDir reads %USERPROFILE% on Windows and $HOME elsewhere.
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".ff")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir creds: %v", err)
	}
	body := `{
		"version":"1.0.0",
		"token":"` + token + `",
		"token_type":"Bearer",
		"user":{"id":"u-` + username + `","username":"` + username + `","email":"` + email + `","provider":"` + provider + `","avatar_url":""},
		"expires_at":"2099-01-01T00:00:00Z",
		"created_at":"2026-01-01T00:00:00Z"
	}`
	if err := os.WriteFile(filepath.Join(dir, "credentials.json"), []byte(body), 0o600); err != nil {
		t.Fatalf("write creds: %v", err)
	}
}

func TestWhoamiRequiresAuth(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("FF_TOKEN", "")
	t.Setenv("FF_API_URL", "")
	if err := runWhoami(false, false); err == nil {
		t.Fatal("expected error without credentials")
	}
}

func TestWhoamiHumanReadable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"alice","username":"alice","email":"alice@example.com","provider":"github","avatar_url":"","expires_at":""}`))
	}))
	defer srv.Close()
	t.Setenv("FF_API_URL", srv.URL)
	writeStubCredentials(t, home, "ff_test_token", "alice", "alice@example.com", "github")
	out := captureStdout(t, func() {
		if err := runWhoami(false, false); err != nil {
			t.Fatalf("runWhoami: %v", err)
		}
	})
	for _, want := range []string{"alice", "alice@example.com", "github", "fx://alice/*"} {
		if !strings.Contains(out, want) {
			t.Errorf("whoami output missing %q: %s", want, out)
		}
	}
}

func TestWhoamiJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"alice"}`))
	}))
	defer srv.Close()
	t.Setenv("FF_API_URL", srv.URL)
	writeStubCredentials(t, home, "ff_test_token", "alice", "alice@example.com", "github")

	OutputFormat = "json"
	defer func() { OutputFormat = "table" }()
	out := captureStdout(t, func() {
		if err := runWhoami(true, false); err != nil {
			t.Fatalf("runWhoami: %v", err)
		}
	})
	var got map[string]interface{}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if got["username"] != "alice" || got["email"] != "alice@example.com" {
		t.Errorf("unexpected whoami JSON: %v", got)
	}
	if got["namespace"] != "fx://alice/*" {
		t.Errorf("namespace = %v", got["namespace"])
	}
}

func TestWhoamiVerifyHappyPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/users/me" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"alice","username":"alice","email":"alice@example.com","provider":"github","avatar_url":"","expires_at":""}`))
	}))
	defer srv.Close()
	t.Setenv("FF_API_URL", srv.URL)
	writeStubCredentials(t, home, "ff_test_token", "alice", "alice@example.com", "github")

	out := captureStdout(t, func() {
		if err := runWhoami(false, true); err != nil {
			t.Fatalf("runWhoami verify: %v", err)
		}
	})
	if !containsAny(out, "Verified", "succeeded") {
		t.Errorf("expected 'Verified ... succeeded', got: %s", out)
	}
}

func TestWhoamiVerifyFailure(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer srv.Close()
	t.Setenv("FF_API_URL", srv.URL)
	writeStubCredentials(t, home, "ff_test_token", "alice", "alice@example.com", "github")

	err := runWhoami(false, true)
	if err == nil {
		t.Fatal("expected error on 403")
	}
}
