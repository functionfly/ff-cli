package commands

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHasGoMod(t *testing.T) {
	tmp := t.TempDir()
	if hasGoMod(tmp) {
		t.Errorf("empty dir should not have go.mod")
	}
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasGoMod(tmp) {
		t.Errorf("with go.mod present should be true")
	}
}

func TestHasAnyGoFile(t *testing.T) {
	tmp := t.TempDir()
	if hasAnyGoFile(tmp) {
		t.Errorf("empty dir should not have .go file")
	}
	if err := os.WriteFile(filepath.Join(tmp, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasAnyGoFile(tmp) {
		t.Errorf("with main.go should be true")
	}
}

func TestDetectGoEntryPoint(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Run inside the test dir so Getwd picks it up.
	orig, _ := os.Getwd()
	defer os.Chdir(orig)
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}

	dir, name, err := detectGoEntryPoint("")
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if filepath.Clean(dir) != filepath.Clean(tmp) {
		t.Errorf("dir = %s, want %s", dir, tmp)
	}
	if name == "" {
		t.Errorf("name should be non-empty")
	}
}

func TestDetectGoEntryPointNoGoFiles(t *testing.T) {
	tmp := t.TempDir()
	orig, _ := os.Getwd()
	defer os.Chdir(orig)
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	_, _, err := detectGoEntryPoint("")
	if err == nil {
		t.Errorf("expected error when no Go files")
	}
}
