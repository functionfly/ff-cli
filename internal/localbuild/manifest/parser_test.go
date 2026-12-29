package manifest

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const validYAML = `name: slugify
version: 1.2.3
runtime: python-light
entry: main.py
description: URL slug generator
permissions:
  - net:http
tags:
  - text
env:
  MODE: strict
`

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestParseValidManifest(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, ManifestFileName, validYAML)

	m, err := Parse(path)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if m.Name != "slugify" || m.Version != "1.2.3" || m.Runtime != "python-light" {
		t.Errorf("core fields wrong: %+v", m)
	}
	if m.Entry != "main.py" || m.Description != "URL slug generator" {
		t.Errorf("optional fields wrong: %+v", m)
	}
	if len(m.Permissions) != 1 || m.Permissions[0] != "net:http" {
		t.Errorf("permissions wrong: %v", m.Permissions)
	}
	if m.Env["MODE"] != "strict" {
		t.Errorf("env wrong: %v", m.Env)
	}
}

func TestParseFromDir(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ManifestFileName, validYAML)

	m, err := ParseFromDir(dir)
	if err != nil {
		t.Fatalf("ParseFromDir: %v", err)
	}
	if m.Name != "slugify" {
		t.Errorf("name = %q", m.Name)
	}
}

func TestParseMissingFileReturnsCodedError(t *testing.T) {
	_, err := Parse(filepath.Join(t.TempDir(), "nope.yaml"))
	var lbe *LocalBuildError
	if !errors.As(err, &lbe) {
		t.Fatalf("want LocalBuildError, got %T: %v", err, err)
	}
	if lbe.Code != "manifest_not_found" {
		t.Errorf("code = %q", lbe.Code)
	}
}

func TestParseInvalidYAMLErrors(t *testing.T) {
	path := writeFile(t, t.TempDir(), ManifestFileName, "name: [unclosed")
	_, err := Parse(path)
	var lbe *LocalBuildError
	if !errors.As(err, &lbe) || lbe.Code != "manifest_parse_failed" {
		t.Fatalf("want manifest_parse_failed, got %v", err)
	}
}

func TestValidateRules(t *testing.T) {
	base := &FnManifest{Name: "slugify", Version: "1.0.0", Runtime: "bun"}
	if err := Validate(base); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}

	cases := []struct {
		name     string
		mutate   func(*FnManifest)
		wantCode string
		wantMsg  string
	}{
		{"empty name", func(m *FnManifest) { m.Name = "" }, "manifest_invalid", "name is required"},
		{"uppercase name", func(m *FnManifest) { m.Name = "Slugify" }, "manifest_invalid", "lowercase"},
		{"underscore name", func(m *FnManifest) { m.Name = "slug_ify" }, "manifest_invalid", "lowercase"},
		{"leading hyphen", func(m *FnManifest) { m.Name = "-slug" }, "manifest_invalid", "hyphen"},
		{"trailing hyphen", func(m *FnManifest) { m.Name = "slug-" }, "manifest_invalid", "hyphen"},
		{"too long name", func(m *FnManifest) { m.Name = strings.Repeat("a", 65) }, "manifest_invalid", "64 characters"},
		{"empty version", func(m *FnManifest) { m.Version = "" }, "manifest_invalid", "version is required"},
		{"bad semver", func(m *FnManifest) { m.Version = "1.0" }, "invalid_semver", "semver"},
		{"v-prefixed semver", func(m *FnManifest) { m.Version = "v1.0.0" }, "invalid_semver", "semver"},
		{"empty runtime", func(m *FnManifest) { m.Runtime = "" }, "manifest_invalid", "runtime is required"},
		{"unknown runtime", func(m *FnManifest) { m.Runtime = "cobol" }, "manifest_invalid", "not a publishable runtime"},
		// node20 went EOL on 2026-04-30 and the backend fails closed on it.
		// `ff init` used to scaffold it, which produced TypeScript functions
		// that could never be published.
		{"EOL runtime node20", func(m *FnManifest) { m.Runtime = "node20" }, "manifest_invalid", "not a publishable runtime"},
		{"EOL runtime node18", func(m *FnManifest) { m.Runtime = "node18" }, "manifest_invalid", "not a publishable runtime"},
		{"EOL runtime node23", func(m *FnManifest) { m.Runtime = "node23" }, "manifest_invalid", "not a publishable runtime"},
		// The bare "python" alias is NOT publishable on the backend
		// (internal/runtimetypes marks only python3.11-3.14, python-light and
		// python-microvm). Accepting it here would defer the failure to
		// publish time.
		{"bare python is not publishable", func(m *FnManifest) { m.Runtime = "python" }, "manifest_invalid", "not a publishable runtime"},
		{"path traversal in entry", func(m *FnManifest) { m.Entry = "../../etc/passwd" }, "manifest_invalid", "relative path"},
		{"absolute entry", func(m *FnManifest) { m.Entry = "/etc/passwd" }, "manifest_invalid", "relative path"},
		{"windows drive in entry", func(m *FnManifest) { m.Entry = `C:\Windows\System32` }, "manifest_invalid", "relative path"},
		{"path traversal in source_dir", func(m *FnManifest) { m.SourceDir = "../escape" }, "manifest_invalid", "relative path"},
		{"path traversal in schema_dir", func(m *FnManifest) { m.SchemaDir = "../../etc" }, "manifest_invalid", "relative path"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &FnManifest{Name: "slugify", Version: "1.0.0", Runtime: "bun"}
			tc.mutate(m)
			err := Validate(m)
			var lbe *LocalBuildError
			if !errors.As(err, &lbe) {
				t.Fatalf("want LocalBuildError, got %v", err)
			}
			if lbe.Code != tc.wantCode {
				t.Errorf("code = %q, want %q", lbe.Code, tc.wantCode)
			}
			if !strings.Contains(lbe.Message, tc.wantMsg) {
				t.Errorf("message %q should contain %q", lbe.Message, tc.wantMsg)
			}
		})
	}
}

// TestRuntimeList_MatchesBackendPublishGate pins the CLI's accept-list against
// the backend's canonical registry.
//
// The list is transcribed from
// `functionfly/internal/runtimetypes.validate.go::runtimeSpecs` filtered to
// `Publishable: true`. This test is the tripwire: when the backend adds or
// retires a runtime, this fails until the CLI list is updated in the same
// change. That is deliberate — the previous CLI accepted bare "python" and
// rejected nothing else, so a project could pass `ff validate` and then fail
// at publish.
func TestRuntimeList_MatchesBackendPublishGate(t *testing.T) {
	// Runtimes the backend accepts for publication, transcribed 2026-12 from
	// functionfly/internal/runtimetypes/validate.go (Publishable: true and not
	// deprecated).
	wantPublishable := []string{
		"bun", "c", "cpp", "deno", "fly-ai", "fly-machines", "flypy", "go",
		"gvisor", "java", "kotlin", "kotlin-wasm", "node-lite", "node22",
		"node22-typescript", "node24", "python-light", "python-microvm",
		"python3.11", "python3.12", "python3.13", "python3.14", "ruby",
		"ruby-wasm", "ruby3.3", "rust", "rust-daemon", "sar", "swift",
		"swift-wasm", "swift6.4", "typescript", "typescript-wasm", "wasm", "zig",
	}

	for _, rt := range wantPublishable {
		if !publishableRuntimes[rt] {
			t.Errorf("runtime %q is publishable on the backend but missing from the CLI list", rt)
		}
	}

	for rt := range publishableRuntimes {
		found := false
		for _, w := range wantPublishable {
			if w == rt {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("runtime %q is in the CLI list but not in the backend publish gate (remove it or update the backend)", rt)
		}
	}
}

// TestRuntimeList_RejectsEOLRuntimes is the regression guard for the `ff init`
// bug that scaffolded EOL runtimes.
func TestRuntimeList_RejectsEOLRuntimes(t *testing.T) {
	for _, rt := range []string{"node18", "node20", "node23", "python", ""} {
		if publishableRuntimes[rt] {
			t.Errorf("runtime %q must not be in the publishable list", rt)
		}
	}
}

// TestLocallyBuildableSubsetOfPublishable guards the invariant that the local
// builder never advertises a runtime the publish gate rejects.
func TestLocallyBuildableSubsetOfPublishable(t *testing.T) {
	for rt := range locallyBuildableRuntimes {
		if !publishableRuntimes[rt] {
			t.Errorf("runtime %q is locally buildable but not publishable — inconsistent", rt)
		}
	}
}

func TestLocalBuildErrorFormattingAndUnwrap(t *testing.T) {
	cause := os.ErrNotExist
	e := &LocalBuildError{Code: "c", Message: "m", Cause: cause}
	if got := e.Error(); got != "c: m: file does not exist" {
		t.Errorf("Error() = %q", got)
	}
	if !errors.Is(e, os.ErrNotExist) {
		t.Error("Unwrap must expose Cause for errors.Is")
	}

	noCause := &LocalBuildError{Code: "c", Message: "m"}
	if got := noCause.Error(); got != "c: m" {
		t.Errorf("Error() without cause = %q", got)
	}
}

func TestIsFnProject(t *testing.T) {
	dir := t.TempDir()
	if IsFnProject(dir) {
		t.Error("dir without ffn.yaml is not a project")
	}
	writeFile(t, dir, ManifestFileName, validYAML)
	if !IsFnProject(dir) {
		t.Error("dir with ffn.yaml should be a project")
	}
}

func TestDetectFunctionDir(t *testing.T) {
	// Direct project directory.
	direct := t.TempDir()
	writeFile(t, direct, ManifestFileName, validYAML)
	gotDir, gotName, err := DetectFunctionDir(direct)
	if err != nil || gotDir != direct || gotName != filepath.Base(direct) {
		t.Fatalf("direct detect: dir=%q name=%q err=%v", gotDir, gotName, err)
	}

	// Monorepo with a single functions/<name>/ffn.yaml.
	repo := t.TempDir()
	fnDir := filepath.Join(repo, "functions", "solo")
	if err := os.MkdirAll(fnDir, 0750); err != nil {
		t.Fatal(err)
	}
	writeFile(t, fnDir, ManifestFileName, validYAML)
	gotDir, gotName, err = DetectFunctionDir(repo)
	if err != nil || filepath.Base(gotDir) != "solo" || gotName != "solo" {
		t.Fatalf("single-function detect: dir=%q name=%q err=%v", gotDir, gotName, err)
	}

	// Multiple functions → coded error listing them.
	for _, name := range []string{"alpha", "beta"} {
		d := filepath.Join(repo, "functions", name)
		if err := os.MkdirAll(d, 0750); err != nil {
			t.Fatal(err)
		}
		writeFile(t, d, ManifestFileName, validYAML)
	}
	_, _, err = DetectFunctionDir(repo)
	var lbe *LocalBuildError
	if !errors.As(err, &lbe) || lbe.Code != "multiple_functions_found" {
		t.Fatalf("want multiple_functions_found, got %v", err)
	}
	if !strings.Contains(lbe.Fix, "alpha") || !strings.Contains(lbe.Fix, "beta") {
		t.Errorf("fix hint should list functions: %q", lbe.Fix)
	}

	// Nothing anywhere → no_manifest_found.
	empty := t.TempDir()
	_, _, err = DetectFunctionDir(empty)
	if !errors.As(err, &lbe) || lbe.Code != "no_manifest_found" {
		t.Fatalf("want no_manifest_found, got %v", err)
	}
}
