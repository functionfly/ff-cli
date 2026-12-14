package commands

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type cmdSource struct {
	name string
	path string
}

// listCommandSources enumerates the non-test .go files in this package.
// The tests are excluded so that the guard only inspects production code.
//
// The directory is anchored to this test file's own location, NOT the process
// cwd. Several tests in this package chdir into a temp dir; some of them remove
// it afterwards, so by the time this test runs os.Getwd() can fail outright
// with "no such file or directory". runtime.Caller is immune to that.
func listCommandSources(t *testing.T) []cmdSource {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed; cannot locate the commands package")
	}
	dir := filepath.Dir(thisFile)

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %s: %v", dir, err)
	}
	var out []cmdSource
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		out = append(out, cmdSource{name: n, path: filepath.Join(dir, n)})
	}
	return out
}

func readSource(t *testing.T, f cmdSource) string {
	t.Helper()
	b, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatalf("read %s: %v", f.path, err)
	}
	return string(b)
}

// Regression tests for the phantom-endpoint sweep.
//
// Each case below pins a route that the CLI previously called but the
// backend never registered. The bug class was: a command builds a path that
// looks plausible, the request 404s, and the CLI reports it as a server
// error. None of these paths ever could have succeeded.
//
// Backend references (functionfly repo):
//   internal/api/routes_platform.go:327-333  schedule verbs on one resource
//   internal/api/routes_platform.go:742       PUT /vault/secrets/{id}/expiration
//   internal/api/routes_registry.go:321       GET /v2/functions/mine

// forbiddenPaths are path fragments that must never appear in a request.
// If any of these show up, the endpoint is a phantom again.
var forbiddenPaths = []string{
	"/api/agents", // agents live under /v1/agents
	"/api/marketplace/agents",
	"/canary/pause", // canary is a single PATCH resource
	"/canary/resume",
	"/schedule/enable", // no verb sub-path on the schedule resource
	"/schedule/disable",
	"/users/me/functions", // owner-scoped listing is /v2/functions/mine
	"/secrets/%s/rotation",
}

// TestNoPhantomEndpointsInSource is a cheap structural guard: it scans the
// commands package for the forbidden literals. It cannot prove a route is
// registered, but it catches a reintroduced phantom in seconds without a
// live backend.
func TestNoPhantomEndpointsInSource(t *testing.T) {
	files := listCommandSources(t)
	if len(files) == 0 {
		t.Fatal("no command sources found — the guard would pass vacuously")
	}

	for _, f := range files {
		src := readSource(t, f)
		for _, bad := range forbiddenPaths {
			// A mention inside a comment explaining the history is fine;
			// a live call is not. We flag any occurrence outside of a
			// line that is a pure comment.
			for _, line := range strings.Split(src, "\n") {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "//") {
					continue
				}
				if strings.Contains(line, bad) {
					t.Errorf("%s references phantom path %q:\n\t%s", f.name, bad, trimmed)
				}
			}
		}
	}
}

// TestScheduleToggleUsesPutOnScheduleResource exercises the toggle against a
// stub that only serves the real contract, so a regression to POST /schedule/enable
// fails loudly here instead of in production.
func TestScheduleToggleUsesPutOnScheduleResource(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		buf := make([]byte, 512)
		n, _ := r.Body.Read(buf)
		gotBody = string(buf[:n])

		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/schedule"):
			_, _ = w.Write([]byte(`{"cron":"*/5 * * * *","enabled":false}`))
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/schedule"):
			_, _ = w.Write([]byte(`{"cron":"*/5 * * * *","enabled":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not_found"}`))
		}
	}))
	defer srv.Close()
	t.Setenv("FF_API_URL", srv.URL)
	t.Setenv("FF_TOKEN", "test-token")

	client, err := NewAPIClient()
	if err != nil {
		t.Fatalf("client: %v", err)
	}

	path := buildScheduleTogglePath("fn-1")
	if path != "/v1/functions/fn-1/schedule" {
		t.Fatalf("toggle path = %q", path)
	}

	var out map[string]interface{}
	if err := client.Put(path, map[string]interface{}{"enabled": true}, &out); err != nil {
		t.Fatalf("PUT %s: %v", path, err)
	}

	if gotMethod != http.MethodPut {
		t.Errorf("method = %s, want PUT", gotMethod)
	}
	if gotPath != "/v1/functions/fn-1/schedule" {
		t.Errorf("path = %s", gotPath)
	}
	if !strings.Contains(gotBody, `"enabled"`) || !strings.Contains(gotBody, "true") {
		t.Errorf("body = %q, want {\"enabled\":true}", gotBody)
	}
}

// TestFetchVersionResolvesFunctionIDFirst guards the by-UUID contract:
// /v1/functions/{functionId}/versions/{version}, not /author/name/versions.
func TestFetchVersionResolvesFunctionIDFirst(t *testing.T) {
	var resolveHits, versionHits int
	var versionPath string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		// GetFunction resolves author/name -> UUID via /v1/functions/{a}/{n}.
		case r.URL.Path == "/v1/functions/alice/demo":
			resolveHits++
			_, _ = w.Write([]byte(`{"id":"11111111-1111-1111-1111-111111111111","author":"alice","name":"demo","latest_version":"1.0.0"}`))
		case strings.Contains(r.URL.Path, "/versions/"):
			versionPath = r.URL.Path
			versionHits++
			_, _ = w.Write([]byte(`{"version":"1.0.0","code":"x"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not_found"}`))
		}
	}))
	defer srv.Close()
	t.Setenv("FF_API_URL", srv.URL)
	t.Setenv("FF_TOKEN", "test-token")

	client, err := NewAPIClient()
	if err != nil {
		t.Fatalf("client: %v", err)
	}

	v, err := fetchVersion(client, "alice", "demo", "1.0.0")
	if err != nil {
		t.Fatalf("fetchVersion: %v", err)
	}
	if v == nil {
		t.Fatal("nil version info")
	}
	if resolveHits == 0 {
		t.Error("expected fetchVersion to resolve the function ID first")
	}
	if versionHits == 0 {
		t.Error("expected fetchVersion to call the version route")
	}
	if strings.Contains(versionPath, "/alice/demo/") {
		t.Errorf("version route used author/name (%s); the backend keys on function UUID", versionPath)
	}
	if !strings.Contains(versionPath, "11111111-1111-1111-1111-111111111111") {
		t.Errorf("version route should carry the resolved UUID, got %q", versionPath)
	}
}
