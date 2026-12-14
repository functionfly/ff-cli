package commands

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// withStubAuthServer sets FF_HOME + FF_TOKEN and exposes handler as the
// API endpoint for the test duration.
func withStubAuthServer(t *testing.T, handler http.Handler, fn func(srvURL string)) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	t.Setenv("FF_HOME", t.TempDir())
	t.Setenv("FF_API_URL", srv.URL)
	t.Setenv("FF_TOKEN", "ff_test_token")
	fn(srv.URL)
}

// TestFCIRemoveSendsCorrectPath verifies that runFCIRemove hits the
// right URL: /v1/capabilities/{id} when no version, /v1/.../{id}/versions/{v}
// when --version is given.
func TestFCIRemoveSendsCorrectPath(t *testing.T) {
	hits := []string{}
	withStubAuthServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.Method+" "+r.URL.Path)
		_ = json.NewEncoder(w).Encode(struct {
			ID            string `json:"id"`
			Version       string `json:"version"`
			Removed       bool   `json:"removed"`
			RemovedAt     string `json:"removed_at"`
			OtherVersions int    `json:"other_versions"`
		}{
			ID:            "my-crm",
			Removed:       true,
			RemovedAt:     "2026-09-01T12:00:00Z",
			OtherVersions: 0,
		})
	}), func(_ string) {
		if err := runFCIRemove("my-crm", ""); err != nil {
			t.Fatalf("runFCIRemove: %v", err)
		}
		if err := runFCIRemove("my-crm", "1.2.0"); err != nil {
			t.Fatalf("runFCIRemove with version: %v", err)
		}
	})
	if len(hits) != 2 {
		t.Fatalf("expected 2 hits, got %d: %v", len(hits), hits)
	}
	if hits[0] != "DELETE /v1/capabilities/my-crm" {
		t.Errorf("first hit = %q, want DELETE /v1/capabilities/my-crm", hits[0])
	}
	if hits[1] != "DELETE /v1/capabilities/my-crm/versions/1.2.0" {
		t.Errorf("second hit = %q, want DELETE /v1/capabilities/my-crm/versions/1.2.0", hits[1])
	}
}

// TestFCIRemoveEmptyIDRejected makes sure the empty id short-circuits.
func TestFCIRemoveEmptyIDRejected(t *testing.T) {
	if err := runFCIRemove("", ""); err == nil {
		t.Fatal("expected error on empty id")
	}
}

// TestFCIRemoveReportsUserFacingSuccess covers the human-readable
// success path: ✔ Removed + remaining versions.
func TestFCIRemoveReportsUserFacingSuccess(t *testing.T) {
	withStubAuthServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"my-crm","removed":true,"removed_at":"2026-09-01T12:00:00Z","other_versions":3}`))
	}), func(_ string) {
		out := captureStdout(t, func() {
			if err := runFCIRemove("my-crm", ""); err != nil {
				t.Fatalf("runFCIRemove: %v", err)
			}
		})
		for _, want := range []string{"Removed", "my-crm", "3 remaining"} {
			if !strings.Contains(out, want) {
				t.Errorf("output missing %q: %s", want, out)
			}
		}
	})
}

// TestFCIRemoveReportsVersionSpecificSuccess covers the version path.
func TestFCIRemoveReportsVersionSpecificSuccess(t *testing.T) {
	withStubAuthServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"my-crm","version":"1.2.0","removed":true,"removed_at":"2026-09-01T12:00:00Z"}`))
	}), func(_ string) {
		out := captureStdout(t, func() {
			if err := runFCIRemove("my-crm", "1.2.0"); err != nil {
				t.Fatalf("runFCIRemove: %v", err)
			}
		})
		for _, want := range []string{"Removed", "my-crm", "1.2.0"} {
			if !strings.Contains(out, want) {
				t.Errorf("output missing %q: %s", want, out)
			}
		}
	})
}

// TestFCIRemovePropagatesAPIError verifies 5xx-style responses surface
// as errors.
func TestFCIRemovePropagatesAPIError(t *testing.T) {
	withStubAuthServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"not found"}`, 404)
	}), func(_ string) {
		err := runFCIRemove("nope", "")
		if err == nil {
			t.Fatal("expected error from 404")
		}
	})
}

// TestEnsureFfiManifestExists covers the manifest-existence gate used by
// fci update (and other implant commands).
func TestEnsureFfiManifestExists(t *testing.T) {
	dir := t.TempDir()
	cwd, _ := os.Getwd()
	defer func() { _ = os.Chdir(cwd) }()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	if err := ensureFfiManifestExists(); err == nil {
		t.Fatal("expected error when manifest missing")
	}
	if err := os.WriteFile("implant.yaml", []byte("id: x\nversion: 1\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := ensureFfiManifestExists(); err != nil {
		t.Errorf("expected nil, got %v", err)
	}
}
