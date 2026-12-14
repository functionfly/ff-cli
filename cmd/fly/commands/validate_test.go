package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/functionfly/ff-cli/internal/localbuild/manifest"
)

func writeFnManifest(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, manifest.ManifestFileName), []byte(body), 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
}

// validManifest is a manifest that passes every rule in the shared parser.
const validManifest = "name: my-function\nversion: 1.0.0\nruntime: python3.12\n"

func TestValidate_RejectsNonFnDir(t *testing.T) {
	dir := t.TempDir()
	if err := runValidate(dir, false); err == nil {
		t.Fatal("expected error when manifest.yaml is missing")
	}
}

func TestValidate_RejectsTooLargeManifest(t *testing.T) {
	dir := t.TempDir()
	big := make([]byte, 70*1024)
	for i := range big {
		big[i] = 'a'
	}
	writeFnManifest(t, dir, string(big))

	// The specific error code is reported on stdout alongside the summary
	// error, so capture the output rather than asserting on err.Error().
	var runErr error
	out := captureStdout(t, func() { runErr = runValidate(dir, false) })
	if runErr == nil {
		t.Fatal("expected error for oversized manifest")
	}
	if !strings.Contains(out, "manifest_too_large") {
		t.Errorf("output should carry the manifest_too_large code, got:\n%s", out)
	}
}

// TestValidate_RunsOfflineWithoutCredentials is the regression guard for the
// phantom /v1/validate endpoint.
//
// The command used to POST the manifest to the orchestrator and call
// requireAuth() first. No such endpoint exists (the backend's ffn handler is
// never registered on a router), so `ff validate` failed with "not logged in"
// on a perfectly valid project. Validation now runs entirely locally.
func TestValidate_RunsOfflineWithoutCredentials(t *testing.T) {
	// Point at a base URL that cannot resolve and supply no credentials.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("FF_API_URL", "http://127.0.0.1:1")

	dir := t.TempDir()
	writeFnManifest(t, dir, validManifest)

	if err := runValidate(dir, false); err != nil {
		t.Fatalf("validate must work offline and without credentials, got: %v", err)
	}
}

func TestValidate_RejectsInvalidManifest(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"missing name", "version: 1.0.0\nruntime: python3.12\n", "manifest_invalid"},
		{"missing version", "name: a\nruntime: python3.12\n", "manifest_invalid"},
		{"missing runtime", "name: a\nversion: 1.0.0\n", "manifest_invalid"},
		{"bad semver", "name: a\nversion: 1.0\nruntime: python3.12\n", "invalid_semver"},
		{"bad name", "name: Bad_Name\nversion: 1.0.0\nruntime: python3.12\n", "manifest_invalid"},
		{"EOL runtime", "name: a\nversion: 1.0.0\nruntime: node20\n", "manifest_invalid"},
		{"unpublishable runtime", "name: a\nversion: 1.0.0\nruntime: cobol\n", "manifest_invalid"},
		{"path traversal", "name: a\nversion: 1.0.0\nruntime: python3.12\nentry: ../../etc/passwd\n", "manifest_invalid"},
		{"malformed yaml", "name: [unclosed\n", "manifest_parse_failed"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFnManifest(t, dir, tc.body)

			err := runValidate(dir, false)
			if err == nil {
				t.Fatalf("expected validation failure for %s", tc.name)
			}
			out := captureStdout(t, func() {
				if err := runValidate(dir, false); err == nil {
					t.Fatalf("expected error for %s", tc.name)
				}
			})
			if !strings.Contains(out, tc.want) {
				t.Errorf("output should contain %q, got:\n%s", tc.want, out)
			}
		})
	}
}

func TestValidate_JSONOutput(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dir := t.TempDir()
	writeFnManifest(t, dir, validManifest)

	OutputFormat = "json"
	defer func() { OutputFormat = "table" }()

	out := captureStdout(t, func() {
		if err := runValidate(dir, true); err != nil {
			t.Fatalf("runValidate: %v", err)
		}
	})

	var res ValidationResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, out)
	}
	if !res.OK {
		t.Errorf("want ok=true, got %+v", res)
	}
	if res.Name != "my-function" {
		t.Errorf("name = %q, want my-function", res.Name)
	}
}

// TestValidate_JSONFailureSetsExitCode pins that a --json validation failure
// still returns an error, so CI scripts checking $? see it.
func TestValidate_JSONFailureSetsExitCode(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dir := t.TempDir()
	writeFnManifest(t, dir, "name: Bad_Name\nversion: 1.0.0\nruntime: python3.12\n")

	OutputFormat = "json"
	defer func() { OutputFormat = "table" }()

	var runErr error
	out := captureStdout(t, func() { runErr = runValidate(dir, true) })
	if runErr == nil {
		t.Fatal("expected an error so the exit code signals failure")
	}

	var res ValidationResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, out)
	}
	if res.OK {
		t.Error("want ok=false in JSON output")
	}
	if len(res.Errors) == 0 {
		t.Error("want at least one error entry")
	}
}

// TestValidate_WarnsOnNonLocallyBuildableRuntime documents that a publishable
// runtime the CLI cannot compile locally is a warning, not a failure.
func TestValidate_WarnsOnNonLocallyBuildableRuntime(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dir := t.TempDir()
	writeFnManifest(t, dir, "name: a\nversion: 1.0.0\nruntime: rust\n")

	if err := runValidate(dir, false); err != nil {
		t.Fatalf("rust is publishable; validation must succeed, got: %v", err)
	}
	out := captureStdout(t, func() {
		if err := runValidate(dir, false); err != nil {
			t.Fatalf("runValidate: %v", err)
		}
	})
	if !strings.Contains(out, "runtime_not_locally_buildable") {
		t.Errorf("expected a local-build advisory, got:\n%s", out)
	}
}
