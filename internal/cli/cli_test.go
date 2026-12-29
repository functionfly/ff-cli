package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestJoinURIRoot(t *testing.T) {
	cases := []struct {
		name    string
		base    string
		path    string
		want    string
		wantErr bool
	}{
		{"empty base", "", "/v1/x", "", true},
		{"empty path", "https://api.example.com", "", "https://api.example.com", false},
		{"leading slash", "https://api.example.com", "/v1/fns", "https://api.example.com/v1/fns", false},
		{"no leading slash gets one", "https://api.example.com", "v1/fns", "https://api.example.com/v1/fns", false},
		{"base with path prefix", "https://api.example.com/api", "/health", "https://api.example.com/api/health", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := joinURIRoot(tc.base, tc.path)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("want error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}

	for _, evil := range []string{"/x\rHeader: 1", "/x\nHeader: 1"} {
		if _, err := joinURIRoot("https://api.example.com", evil); err == nil {
			t.Errorf("control-character path %q must be rejected (request smuggling guard)", evil)
		}
	}
}

func TestRedactBearer(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", "(none)"},
		{"short", "REDACTED"},
		{"12345678", "REDACTED"},
		// Only a PREFIX is kept. The suffix used to be kept too, which leaked
		// the last four characters of the token — for a JWT, the signature,
		// which is enough to recognise and correlate a token seen elsewhere.
		{"sk-abcdefghij1234567890", "sk-****"},
	}
	for _, tc := range cases {
		if got := redactBearer(tc.in); got != tc.want {
			t.Errorf("redactBearer(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestRedactBearerDoesNotLeakTheSuffix is the regression pin for the leak:
// the redacted form must not contain the tail of the token.
func TestRedactBearerDoesNotLeakTheSuffix(t *testing.T) {
	const token = "sk-abcdefghij1234567890"
	got := redactBearer(token)
	if strings.Contains(got, "7890") {
		t.Errorf("redactBearer(%q) = %q, which leaks the token's suffix", token, got)
	}
	if len(got) >= len(token) {
		t.Errorf("redactBearer(%q) = %q, which is not shorter than the token", token, got)
	}
}

func TestTruncatePreview(t *testing.T) {
	long := strings.Repeat("a", 300)
	got := truncatePreview(long)
	if len(got) != 203 || !strings.HasSuffix(got, "...") {
		t.Errorf("truncatePreview should cap at 200 + ellipsis, got len %d", len(got))
	}
	if got := truncatePreview("short"); got != "short" {
		t.Errorf("short strings must pass through, got %q", got)
	}
}

// newTestServer wires a Client at a temporary httptest backend.
func newTestServer(t *testing.T, handler http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return NewClient(srv.URL, "test-token-1234"), srv
}

func TestLoginSuccessSendsCredentialsAndReturnsToken(t *testing.T) {
	var gotAuth, gotCT string
	var gotBody map[string]string

	c, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/auth/login" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		gotCT = r.Header.Get("Content-Type")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"token":"jwt_abc"}`))
	})
	token, err := c.Login("neo@matrix.io", "redpill")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if token != "jwt_abc" {
		t.Errorf("token = %q, want jwt_abc", token)
	}
	if gotCT != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", gotCT)
	}
	if gotAuth != "Bearer test-token-1234" {
		t.Errorf("Authorization = %q, want configured bearer forwarded", gotAuth)
	}
	if gotBody["email"] != "neo@matrix.io" || gotBody["password"] != "redpill" {
		t.Errorf("credentials not forwarded: %+v", gotBody)
	}
}

func TestLoginFailureIncludesStatusAndBody(t *testing.T) {
	c, _ := newTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `bad password`, http.StatusUnauthorized)
	})
	_, err := c.Login("x@y.z", "wrong")
	if err == nil {
		t.Fatal("expected error for 401")
	}
	if !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "bad password") {
		t.Errorf("error should include status and body, got: %v", err)
	}
}

func TestRequestsCarryBearerToken(t *testing.T) {
	c, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if auth := r.Header.Get("Authorization"); auth != "Bearer test-token-1234" {
			t.Errorf("Authorization = %q", auth)
		}
		_, _ = w.Write([]byte(`{"app":{"id":"app1","name":"n","slug":"s"}}`))
	})
	app, err := c.GetApp("app1")
	if err != nil {
		t.Fatalf("GetApp: %v", err)
	}
	if app.ID != "app1" {
		t.Errorf("app id = %q", app.ID)
	}
}

func TestPublishFunctionAccepts200And201(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusCreated} {
		c, _ := newTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"ok":true,"function":"neo/slugify","version":"1.0.0"}`))
		})
		resp, err := c.PublishFunction(&PublishRequest{Name: "slugify"})
		if err != nil {
			t.Fatalf("status %d: PublishFunction: %v", status, err)
		}
		if !resp.OK || resp.Function != "neo/slugify" || resp.Version != "1.0.0" {
			t.Errorf("status %d: unexpected response %+v", status, resp)
		}
	}
}

func TestGetFunctionNotFoundErrors(t *testing.T) {
	c, _ := newTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `not found`, http.StatusNotFound)
	})
	if _, err := c.GetFunction("neo", "ghost"); err == nil {
		t.Fatal("expected error for missing function")
	}
}

func TestHealthOKAndFailure(t *testing.T) {
	okClient, _ := newTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	if err := okClient.Health(); err != nil {
		t.Errorf("healthy server should pass, got %v", err)
	}

	badClient, _ := newTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	if err := badClient.Health(); err == nil {
		t.Error("503 health should fail")
	}
}

func TestConfigSaveLoadRoundTripWithFFConfigOverride(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "config.json")

	cfg := &Config{APIURL: "https://api.example.com", Token: "tok"}
	if err := SaveConfig(cfg, path); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("config file missing: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := fi.Mode().Perm(); perm != 0600 {
			t.Errorf("config perms = %o, want 600 (contains token)", perm)
		}
	}

	// FF_CONFIG overrides the explicit path.
	override := filepath.Join(dir, "override.json")
	t.Setenv("FF_CONFIG", override)
	loaded, err := LoadConfig(path)
	if err == nil {
		t.Fatalf("LoadConfig should have used FF_CONFIG override, loaded %v from %s", loaded.APIURL, path)
	}

	if err := SaveConfig(cfg, ""); err != nil { // empty path → FF_CONFIG used
		t.Fatalf("SaveConfig with override: %v", err)
	}
	got, err := LoadConfig("")
	if err != nil {
		t.Fatalf("LoadConfig via override: %v", err)
	}
	if got.APIURL != cfg.APIURL || got.Token != cfg.Token {
		t.Errorf("round trip mismatch: got %+v", got)
	}
	if got.SavedAt.IsZero() {
		t.Error("SavedAt should be stamped on save")
	}
}

func TestLoadConfigMissingFileErrors(t *testing.T) {
	t.Setenv("FF_CONFIG", "")
	if _, err := LoadConfig(filepath.Join(t.TempDir(), "absent.json")); err == nil {
		t.Fatal("LoadConfig on missing file should error")
	}
}

func TestLoadConfigCorruptJSONErrors(t *testing.T) {
	t.Setenv("FF_CONFIG", "")
	path := filepath.Join(t.TempDir(), "broken.json")
	if err := os.WriteFile(path, []byte("{oops"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("LoadConfig of corrupt JSON should error")
	}
}
