package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/functionfly/ff-cli/internal/localbuild/fnenc"
	"github.com/functionfly/ff-cli/internal/localbuild/manifest"
)

// The tests in this file guard the *contract* between the CLI and the
// orchestrator rather than any single command's behaviour.
//
// The class of bug they exist to prevent: the CLI called a dozen endpoints the
// backend never registered, and used three mutually incompatible manifest
// filenames. `go build` and `go test` were green throughout — the failures
// only appeared when a user ran the command against a real backend.

// TestManifestFormatIsSingleSourceOfTruth pins manifest.yaml as canonical.
//
// Regression: `ff init` scaffolded functionfly.jsonc while `ff build` and
// `ff validate` read manifest.yaml and the local builder read a phantom
// ffn.yaml, so `ff init && ff build` failed 100% of the time.
func TestManifestFormatIsSingleSourceOfTruth(t *testing.T) {
	if manifest.ManifestFileName != "manifest.yaml" {
		t.Fatalf("manifest.ManifestFileName = %q, want manifest.yaml (must match backend internal/ffn)", manifest.ManifestFileName)
	}
	if fnenc.Magic != "FFN1" {
		t.Errorf("fnenc.Magic = %q, want FFN1 (must match backend internal/ffn)", fnenc.Magic)
	}
	if fnenc.HeaderSize != 12 {
		t.Errorf("fnenc.HeaderSize = %d, want 12", fnenc.HeaderSize)
	}
	if fnenc.SchemaVersion != 1 {
		t.Errorf("fnenc.SchemaVersion = %d, want 1", fnenc.SchemaVersion)
	}
}

// TestLoadManifestPrefersYAML is the guard for the loader every command shares
// (publish, dev, schedule, env, secrets, deploy, diff — 16 call sites).
func TestLoadManifestPrefersYAML(t *testing.T) {
	dir := t.TempDir()
	writeFnManifest(t, dir, "name: yaml-proj\nversion: 2.1.0\nruntime: python3.12\ntimeout_ms: 9000\n")

	m, format, err := LoadManifestWithFormat(dir)
	if err != nil {
		t.Fatalf("LoadManifestWithFormat: %v", err)
	}
	if format != FormatYAML {
		t.Errorf("format = %q, want %q", format, FormatYAML)
	}
	if m.Name != "yaml-proj" {
		t.Errorf("name = %q, want yaml-proj", m.Name)
	}
	if m.Version != "2.1.0" {
		t.Errorf("version = %q, want 2.1.0", m.Version)
	}
	if m.TimeoutMS != 9000 {
		t.Errorf("timeout_ms = %d, want 9000", m.TimeoutMS)
	}
}

// TestLoadManifestFallsBackToJSONC keeps pre-existing projects working.
func TestLoadManifestFallsBackToJSONC(t *testing.T) {
	dir := t.TempDir()
	body := `{
  // legacy project
  "name": "jsonc-proj",
  "version": "0.1.0",
  "runtime": "python3.11"
}`
	if err := os.WriteFile(filepath.Join(dir, "functionfly.jsonc"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	m, format, err := LoadManifestWithFormat(dir)
	if err != nil {
		t.Fatalf("LoadManifestWithFormat: %v", err)
	}
	if format != FormatJSONC {
		t.Errorf("format = %q, want %q", format, FormatJSONC)
	}
	if m.Name != "jsonc-proj" {
		t.Errorf("name = %q, want jsonc-proj", m.Name)
	}
}

// TestLoadManifestYAMLWinsOverJSONC pins precedence when a directory has both.
// Two manifests is itself ambiguous; canonical wins silently is the least
// surprising behaviour.
func TestLoadManifestYAMLWinsOverJSONC(t *testing.T) {
	dir := t.TempDir()
	writeFnManifest(t, dir, "name: from-yaml\nversion: 1.0.0\nruntime: python3.12\n")
	if err := os.WriteFile(filepath.Join(dir, "functionfly.jsonc"), []byte(`{"name":"from-jsonc","version":"1.0.0","runtime":"python3.11"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	m, format, err := LoadManifestWithFormat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if format != FormatYAML || m.Name != "from-yaml" {
		t.Errorf("format=%q name=%q, want %q/from-yaml", format, m.Name, FormatYAML)
	}
}

// TestLoadManifestRejectsIncompleteYAML fails closed rather than returning a
// zero-value Manifest that would silently publish as an empty function.
func TestLoadManifestRejectsIncompleteYAML(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"no name", "version: 1.0.0\nruntime: python3.12\n"},
		{"no runtime", "name: a\nversion: 1.0.0\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFnManifest(t, dir, tc.body)
			if _, err := LoadManifest(dir); err == nil {
				t.Fatal("expected an error for an incomplete manifest")
			}
		})
	}
}

// TestReadRawManifestForPublishConvertsYAML pins the publish payload.
//
// The orchestrator's publish endpoint wants a raw JSON object. A YAML project
// must be converted faithfully — and fields the CLI does not model must
// survive, because the backend validates them.
func TestReadRawManifestForPublishConvertsYAML(t *testing.T) {
	dir := t.TempDir()
	writeFnManifest(t, dir, `name: pub-proj
version: 1.4.2
runtime: node22-typescript
entry: index.ts
description: "publish me"
custom_backend_only_field: "must survive"
tags:
  - alpha
  - beta
`)

	restore := chdirForTest(t, dir)
	defer restore()

	data, err := readRawManifestForPublish()
	if err != nil {
		t.Fatalf("readRawManifestForPublish: %v", err)
	}

	// Must be valid JSON — that is the wire contract.
	var doc map[string]interface{}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("publish payload is not valid JSON: %v\n%s", err, data)
	}
	if doc["name"] != "pub-proj" {
		t.Errorf("name = %v, want pub-proj", doc["name"])
	}
	if doc["runtime"] != "node22-typescript" {
		t.Errorf("runtime = %v, want node22-typescript", doc["runtime"])
	}
	if doc["custom_backend_only_field"] != "must survive" {
		t.Errorf("unknown fields must be forwarded to the backend, got %v", doc["custom_backend_only_field"])
	}
	tags, _ := doc["tags"].([]interface{})
	if len(tags) != 2 || tags[0] != "alpha" {
		t.Errorf("tags = %v, want [alpha beta]", doc["tags"])
	}
}

// TestReadRawManifestForPublishStillHandlesJSONC keeps the legacy path alive.
func TestReadRawManifestForPublishStillHandlesJSONC(t *testing.T) {
	dir := t.TempDir()
	body := "{\n  // comment\n  \"name\": \"legacy\",\n  \"version\": \"1.0.0\",\n  \"runtime\": \"python3.12\"\n}"
	if err := os.WriteFile(filepath.Join(dir, "functionfly.jsonc"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	restore := chdirForTest(t, dir)
	defer restore()

	data, err := readRawManifestForPublish()
	if err != nil {
		t.Fatalf("readRawManifestForPublish: %v", err)
	}
	if strings.Contains(string(data), "//") {
		t.Errorf("JSONC comments must be stripped before publish, got: %s", data)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("publish payload is not valid JSON: %v", err)
	}
	if doc["name"] != "legacy" {
		t.Errorf("name = %v, want legacy", doc["name"])
	}
}

// TestNoCommandCallsUnimplementedBackendEndpoints is the sweep that would have
// caught the original class of bug.
//
// The backend implements these handlers in internal/api/handlers/ffn/handler.go
// but never registers the handler on any router, so the routes do not exist.
// Each entry names a command and the endpoint it must NOT call.
func TestNoCommandCallsUnimplementedBackendEndpoints(t *testing.T) {
	forbidden := []string{
		"/v1/validate",
		"/v1/migrate",
		"/v1/build",
		"/v1/inspect",
		"/v1/pack",
		"/v1/unpack",
	}

	// Files that own the corresponding command.
	files := map[string][]string{
		"validate.go": {"/v1/validate"},
		"migrate.go":  {"/v1/migrate"},
		"build.go":    {"/v1/build"},
		"inspect.go":  {"/v1/inspect"},
		"pack.go":     {"/v1/pack", "/v1/unpack"},
	}

	for file, forbiddenInFile := range files {
		path := filepath.Join(".", file)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		src := string(data)
		for _, ep := range forbiddenInFile {
			if strings.Contains(src, `"`+ep+`"`) {
				t.Errorf("%s still calls the unimplemented endpoint %q", file, ep)
			}
		}
	}

	// Nothing anywhere in the command package may hardcode these paths.
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		data, err := os.ReadFile(e.Name())
		if err != nil {
			continue
		}
		src := string(data)
		for _, ep := range forbidden {
			if strings.Contains(src, `"`+ep+`"`) {
				t.Errorf("%s references the unimplemented endpoint %q", e.Name(), ep)
			}
		}
	}
}

// chdirForTest changes directory and returns a restore func that puts the
// *original* cwd back. Restoring to "/" — a bug that was actually present in
// this package — breaks every test that runs afterwards.
func chdirForTest(t *testing.T, dir string) func() {
	t.Helper()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	return func() { _ = os.Chdir(orig) }
}
