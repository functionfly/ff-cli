package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeManifest(t *testing.T, dir, content string) string {
	t.Helper()
	p := filepath.Join(dir, "functionfly.jsonc")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	return p
}

func TestFmt_CanonicalizesFieldOrder(t *testing.T) {
	dir := t.TempDir()
	// Author wrote fields in random order.
	p := writeManifest(t, dir, `{
  "description": "greeting",
  "version": "1.0.0",
  "runtime": "nodejs20",
  "name": "hello",
  "public": true,
  "deterministic": false,
  "cache_ttl": 60,
  "memory_mb": 128,
  "timeout_ms": 5000
}
`)
	if err := runFmt(p, false, true); err != nil {
		t.Fatalf("runFmt: %v", err)
	}
	out, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read after fmt: %v", err)
	}
	got := string(out)
	// Each canonical field must appear before the one written after it in
	// the source.
	want := []string{
		`"name"`,
		`"version"`,
		`"runtime"`,
		`"public"`,
		`"deterministic"`,
		`"cache_ttl"`,
		`"timeout_ms"`,
		`"memory_mb"`,
		`"description"`,
	}
	last := -1
	for _, w := range want {
		idx := strings.Index(got, w)
		if idx <= last {
			t.Errorf("field %s out of canonical order in:\n%s", w, got)
		}
		last = idx
	}
}

func TestFmt_CheckPassesWhenCanonical(t *testing.T) {
	dir := t.TempDir()
	manifest := `{
	"name": "hello",
	"version": "1.0.0",
	"runtime": "nodejs20",
	"public": true,
	"description": "hi"
}
`
	p := writeManifest(t, dir, manifest)
	// First, format it to canonicalize.
	if err := runFmt(p, false, true); err != nil {
		t.Fatalf("initial fmt: %v", err)
	}
	// Then check.
	if err := runFmt(p, true, false); err != nil {
		t.Errorf("--check should pass on canonical file: %v", err)
	}
}

func TestFmt_CheckFailsWhenUncanonical(t *testing.T) {
	dir := t.TempDir()
	manifest := `{
  "description": "greeting",
  "version": "1.0.0",
  "name": "hello"
}
`
	p := writeManifest(t, dir, manifest)
	err := runFmt(p, true, false)
	if err == nil {
		t.Errorf("--check should fail on un-canonical file")
	}
}

func TestFmt_PreservesUnknownFields(t *testing.T) {
	dir := t.TempDir()
	manifest := `{
  "name": "hello",
  "version": "1.0.0",
  "runtime": "nodejs20",
  "custom_field": "keep me",
  "another_field": 42
}
`
	p := writeManifest(t, dir, manifest)
	if err := runFmt(p, false, true); err != nil {
		t.Fatalf("runFmt: %v", err)
	}
	out, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	if m["custom_field"] != "keep me" {
		t.Errorf("custom_field lost: %v", m)
	}
	if m["another_field"].(float64) != 42 {
		t.Errorf("another_field lost: %v", m)
	}
}

func TestFmt_NoComments(t *testing.T) {
	dir := t.TempDir()
	// A JSON file (no comments) should round-trip unchanged in spirit.
	manifest := `{"name":"hello","version":"1.0.0"}`
	p := writeManifest(t, dir, manifest)
	if err := runFmt(p, false, true); err != nil {
		t.Fatalf("runFmt: %v", err)
	}
	out, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(out), `"name"`) {
		t.Errorf("name missing: %s", out)
	}
}

// ---------------------------------------------------------------------------
// YAML support.
//
// `ff init` writes manifest.yaml (the canonical format) and `ff build` reads
// it, so a JSONC-only formatter would strand every freshly scaffolded
// project. These tests pin the YAML path, including the property that makes
// it safe to run: the reformatted file must still build.
// ---------------------------------------------------------------------------

func writeYAMLManifest(t *testing.T, dir, content string) string {
	t.Helper()
	p := filepath.Join(dir, "manifest.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	return p
}

func TestFmtYAML_CanonicalizesFieldOrder(t *testing.T) {
	dir := t.TempDir()
	p := writeYAMLManifest(t, dir, `# leading comment
description: greeting
version: 1.0.0
name: hello
runtime: node22-typescript
entry: index.ts
`)

	if err := runFmt(p, false, true); err != nil {
		t.Fatalf("runFmt: %v", err)
	}

	got, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)

	wantOrder := []string{"name:", "version:", "runtime:", "description:", "entry:"}
	prev := -1
	for _, key := range wantOrder {
		idx := strings.Index(s, key)
		if idx < 0 {
			t.Fatalf("key %q missing after fmt:\n%s", key, s)
		}
		if idx < prev {
			t.Errorf("key %q out of canonical order:\n%s", key, s)
		}
		prev = idx
	}
}

func TestFmtYAML_PreservesComments(t *testing.T) {
	dir := t.TempDir()
	const src = `# FunctionFly function manifest
# Schema: https://functionfly.com/schemas/manifest.yaml
name: hello
version: 1.0.0
runtime: node22-typescript
`
	p := writeYAMLManifest(t, dir, src)

	if err := runFmt(p, false, true); err != nil {
		t.Fatalf("runFmt: %v", err)
	}

	got, _ := os.ReadFile(p)
	s := string(got)
	for _, want := range []string{"# FunctionFly function manifest", "# Schema:"} {
		if !strings.Contains(s, want) {
			t.Errorf("comment %q dropped by fmt:\n%s", want, s)
		}
	}
}

func TestFmtYAML_CheckIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	p := writeYAMLManifest(t, dir, `name: hello
version: 1.0.0
runtime: node22-typescript
`)

	// A freshly scaffolded manifest may already be canonical.
	before, _ := os.ReadFile(p)
	checkErr := runFmt(p, true, false)
	after, _ := os.ReadFile(p)

	if string(before) != string(after) {
		t.Errorf("--check must not modify the file")
	}
	// Whatever the verdict, running fmt then check must converge.
	if err := runFmt(p, false, true); err != nil {
		t.Fatalf("runFmt: %v", err)
	}
	if err := runFmt(p, true, false); err != nil {
		t.Errorf("--check should pass right after fmt, got: %v", err)
	}
	_ = checkErr
}

func TestFmtYAML_RejectsNonMapping(t *testing.T) {
	dir := t.TempDir()
	p := writeYAMLManifest(t, dir, "- just\n- a\n- list\n")
	if err := runFmt(p, false, true); err == nil {
		t.Fatal("expected an error for a top-level sequence")
	}
}

// The point of canonicalising is that the result stays consumable. If fmt
// reorders a key out from under the parser, or drops a field, the project
// silently stops building — which is worse than leaving it unformatted.
func TestFmtYAML_ResultStillValidates(t *testing.T) {
	dir := t.TempDir()
	p := writeYAMLManifest(t, dir, `description: greeting
runtime: node22-typescript
name: hello
version: 1.0.0
entry: index.ts
timeout_ms: 5000
`)
	if err := runFmt(p, false, true); err != nil {
		t.Fatalf("runFmt: %v", err)
	}

	m, err := LoadManifest(dir)
	if err != nil {
		t.Fatalf("formatted manifest no longer loads: %v", err)
	}
	if m.Name != "hello" || m.Version != "1.0.0" {
		t.Errorf("identity fields corrupted by fmt: name=%q version=%q", m.Name, m.Version)
	}
	if m.Runtime != "node22-typescript" {
		t.Errorf("runtime corrupted by fmt: %q", m.Runtime)
	}
	if m.Entry != "index.ts" {
		t.Errorf("entry corrupted by fmt: %q", m.Entry)
	}
	_ = json.Marshal // keep the import used if the assertions above change
}
