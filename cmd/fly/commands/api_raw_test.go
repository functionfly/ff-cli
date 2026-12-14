package commands

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// TestAPIRawRefusesAbsoluteURL is the security pin.
//
// The command attaches the session's bearer token to the request. An
// absolute URL names a DIFFERENT HOST, and the token would ride to it. A
// path that merely CONTAINS "://" is refused for the same reason.
func TestAPIRawRefusesAbsoluteURL(t *testing.T) {
	for _, path := range []string{
		"https://evil.example.com/steal",
		"http://evil.example.com/steal",
		"//evil.example.com/steal",
		"v1/../https://evil.example.com",
	} {
		if _, err := buildAPIRawPath(path, nil); err == nil {
			t.Errorf("buildAPIRawPath(%q) = nil error, want a refusal", path)
		}
	}
}

// TestAPIRawAcceptsRelativePaths pins that ordinary relative paths work.
func TestAPIRawAcceptsRelativePaths(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"/v1/functions", "/v1/functions"},
		{"v1/functions", "/v1/functions"},
	}
	for _, c := range cases {
		got, err := buildAPIRawPath(c.in, nil)
		if err != nil {
			t.Errorf("buildAPIRawPath(%q) = %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("buildAPIRawPath(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestAPIRawRejectsControlCharactersInPath is the request-smuggling guard.
func TestAPIRawRejectsControlCharactersInPath(t *testing.T) {
	for _, path := range []string{"/v1/x\rHeader: 1", "/v1/x\nHeader: 1"} {
		if _, err := buildAPIRawPath(path, nil); err == nil {
			t.Errorf("buildAPIRawPath(%q) = nil error, want a refusal", path)
		}
	}
}

// TestAPIRawAppendsQueryParameters pins the query handling.
func TestAPIRawAppendsQueryParameters(t *testing.T) {
	got, err := buildAPIRawPath("/v1/functions", []string{"limit=10", "author=alice"})
	if err != nil {
		t.Fatalf("buildAPIRawPath: %v", err)
	}
	if !strings.Contains(got, "limit=10") || !strings.Contains(got, "author=alice") {
		t.Errorf("buildAPIRawPath = %q, missing the query parameters", got)
	}
	if _, err := buildAPIRawPath("/v1/functions", []string{"limit"}); err == nil {
		t.Error("buildAPIRawPath with a malformed query = nil error, want a refusal")
	}
}

// TestAPIRawRefusesAuthorizationHeader is the security pin.
//
// The CLI attaches the session token itself. A caller-supplied Authorization
// header would replace it, which is a way to send something else — or the
// token — somewhere the CLI did not intend.
func TestAPIRawRefusesAuthorizationHeader(t *testing.T) {
	for _, name := range []string{"Authorization", "authorization", "AUTHORIZATION"} {
		if _, err := parseAPIRawHeaders([]string{name + ": Bearer other"}); err == nil {
			t.Errorf("parseAPIRawHeaders(%q) = nil error, want a refusal", name)
		}
	}
}

// TestAPIRawAcceptsOrdinaryHeaders pins that other headers are allowed.
func TestAPIRawAcceptsOrdinaryHeaders(t *testing.T) {
	got, err := parseAPIRawHeaders([]string{"X-Trace: 1", "Accept: application/json"})
	if err != nil {
		t.Fatalf("parseAPIRawHeaders: %v", err)
	}
	if got["X-Trace"] != "1" || got["Accept"] != "application/json" {
		t.Errorf("parseAPIRawHeaders = %v", got)
	}
	if _, err := parseAPIRawHeaders([]string{"malformed"}); err == nil {
		t.Error("parseAPIRawHeaders with a malformed header = nil error, want a refusal")
	}
}

// TestAPIRawSendsTheRequestAndReportsTheStatus is the end-to-end pin: the
// path goes to the API as given, and a non-2xx status becomes a non-zero
// exit so a script can gate on it.
func TestAPIRawSendsTheRequestAndReportsTheStatus(t *testing.T) {
	var gotPath, gotAuth string
	withStubAuthServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": true})
	}), func(_ string) {
		cmd := NewAPICommand()
		cmd.SetArgs([]string{"GET", "/v1/monitoring/health"})
		cmd.SetOut(&strings.Builder{})
		cmd.SetErr(&strings.Builder{})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("ff api: %v", err)
		}
	})

	if gotPath != "/v1/monitoring/health" {
		t.Errorf("path = %q, want /v1/monitoring/health", gotPath)
	}
	if gotAuth == "" {
		t.Error("the session token was not attached")
	}
}

// TestAPIRawFailsOnANonSuccessStatus pins that a 4xx/5xx is an error.
func TestAPIRawFailsOnANonSuccessStatus(t *testing.T) {
	withStubAuthServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"not found"}`))
	}), func(_ string) {
		cmd := NewAPICommand()
		cmd.SetArgs([]string{"GET", "/v1/nope"})
		cmd.SetOut(&strings.Builder{})
		cmd.SetErr(&strings.Builder{})
		err := cmd.Execute()
		if err == nil {
			t.Fatal("ff api on a 404 = nil error, want an error")
		}
		if got := GetExitCode(err); got == ExitCodeSuccess {
			t.Errorf("exit code = %d, want non-zero", got)
		}
	})
}

// TestAPIRawRefusesBothBodyFlags pins that the body sources are exclusive.
func TestAPIRawRefusesBothBodyFlags(t *testing.T) {
	cmd := NewAPICommand()
	cmd.SetArgs([]string{"POST", "/v1/functions/test", "--body", "{}", "--body-file", "x.json"})
	cmd.SetOut(&strings.Builder{})
	cmd.SetErr(&strings.Builder{})
	if err := cmd.Execute(); err == nil {
		t.Error("ff api with --body and --body-file = nil error, want a refusal")
	}
}
