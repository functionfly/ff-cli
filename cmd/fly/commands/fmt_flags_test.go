package commands

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
)

// uncanonicalYAML is a manifest with the keys in reverse canonical order, so
// any canonicalizing run has something to actually change.
const uncanonicalYAML = `# comment
version: 0.1.0
name: hello
runtime: python3.12
description: test
`

// runFmtCmd parses args against a real `ff fmt` command and reports whether
// the file changed. This exercises the flag wiring (including --no-write),
// not just the runFmt helper the other tests call directly.
func runFmtCmd(t *testing.T, body string, args ...string) (changed bool, err error) {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "manifest.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatalf("seed manifest: %v", err)
	}
	before, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read seed: %v", err)
	}

	cmd := NewFmtCmd()
	cmd.SetArgs(append([]string{p}, args...))
	cmd.SetOut(os.NewFile(0, os.DevNull))
	cmd.SetErr(os.NewFile(0, os.DevNull))
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	err = cmd.Execute()

	after, readErr := os.ReadFile(p)
	if readErr != nil {
		t.Fatalf("read after: %v", readErr)
	}
	return string(before) != string(after), err
}

func TestFmtCmd_NoWriteDoesNotModify(t *testing.T) {
	// --no-write is advertised in the help text, so it has to be a real,
	// honoured flag rather than an "unknown flag" error or a no-op that
	// still rewrites the file.
	changed, err := runFmtCmd(t, uncanonicalYAML, "--no-write")
	if err != nil {
		t.Fatalf("--no-write returned an error: %v", err)
	}
	if changed {
		t.Error("--no-write modified the file; it must report without writing")
	}
}

func TestFmtCmd_NoWriteIsRegistered(t *testing.T) {
	// Guards the regression where --no-write was documented but never
	// declared, so `ff fmt x.yaml --no-write` failed with "unknown flag".
	cmd := NewFmtCmd()
	if cmd.Flags().Lookup("no-write") == nil {
		t.Fatal("--no-write is advertised in the help text but is not a registered flag")
	}
}

func TestFmtCmd_DefaultWrites(t *testing.T) {
	changed, err := runFmtCmd(t, uncanonicalYAML)
	if err != nil {
		t.Fatalf("default fmt returned an error: %v", err)
	}
	if !changed {
		t.Error("default fmt should rewrite an un-canonical manifest")
	}
}

func TestFmtCmd_CheckDoesNotWrite(t *testing.T) {
	changed, err := runFmtCmd(t, uncanonicalYAML, "--check")
	if err == nil {
		t.Error("--check should exit non-zero on an un-canonical manifest")
	}
	if changed {
		t.Error("--check must never modify the file")
	}
}

func TestFmtCmd_CheckOverridesWriteTrue(t *testing.T) {
	// Explicitly asking to write AND to check: check is a predicate and
	// must win, otherwise a CI run could rewrite files it only meant to lint.
	changed, err := runFmtCmd(t, uncanonicalYAML, "--check", "--write=true")
	if err == nil {
		t.Error("--check should still exit non-zero")
	}
	if changed {
		t.Error("--check must win over --write=true and leave the file untouched")
	}
}

func TestFmtCmd_NoWriteOnAlreadyCanonicalFile(t *testing.T) {
	canonical := `name: hello
version: 0.1.0
runtime: python3.12
`
	changed, err := runFmtCmd(t, canonical, "--no-write")
	if err != nil {
		t.Fatalf("--no-write on canonical file: %v", err)
	}
	if changed {
		t.Error("--no-write modified an already-canonical file")
	}
}

func TestFmtCmd_CheckPassesWhenCanonical(t *testing.T) {
	canonical := `name: hello
version: 0.1.0
runtime: python3.12
`
	changed, err := runFmtCmd(t, canonical, "--check")
	if err != nil {
		t.Errorf("--check should pass on a canonical manifest: %v", err)
	}
	if changed {
		t.Error("--check modified a canonical file")
	}
}

// TestFmtCmd_RequiresPath pins the documented `ff fmt <manifest>` contract so
// a future "default to manifest.yaml" change is a deliberate, visible edit.
func TestFmtCmd_RequiresPath(t *testing.T) {
	cmd := NewFmtCmd()
	if cmd.Args == nil {
		t.Fatal("fmt has no Args validator")
	}
	if err := cmd.Args(cmd, []string{}); err == nil {
		t.Error("ff fmt with no argument should be rejected (Usage: ff fmt <manifest>)")
	}
	if err := cmd.Args(cmd, []string{"a.yaml", "b.yaml"}); err == nil {
		t.Error("ff fmt with two arguments should be rejected")
	}
}

var _ = cobra.Command{} // keep the cobra import meaningful if the file is trimmed
