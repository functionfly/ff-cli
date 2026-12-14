package commands

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBumpVersion(t *testing.T) {
	cases := []struct {
		current, bump, want string
		wantErr             bool
	}{
		{"1.0.0", "patch", "1.0.1", false},
		{"1.0.0", "minor", "1.1.0", false},
		{"1.0.0", "major", "2.0.0", false},
		{"1.0.9", "patch", "1.0.10", false},
		{"1.9.9", "minor", "1.10.0", false},
		{"9.9.9", "major", "10.0.0", false},
		{"1.0.0", "2.5.7", "2.5.7", false},
		{"1.0.0", "v2.0.0", "2.0.0", false},
		{"v1.0.0", "patch", "1.0.1", false},
		{"1.0.0", "", "", true},         // empty bump → default branch tries to split ""
		{"1.0", "patch", "", true},      // only 2 parts
		{"abc", "patch", "", true},      // non-numeric
		{"1.x.0", "patch", "", true},    // non-numeric minor
		{"1.0.0", "wat", "1.0.0", true}, // invalid bump name that's not semver
		{"1.0.0", "1.0", "", true},      // bump is not semver-shaped
	}
	for _, c := range cases {
		got, err := bumpVersion(c.current, c.bump)
		if c.wantErr {
			if err == nil {
				t.Errorf("%q + %q: expected error, got %q", c.current, c.bump, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q + %q: unexpected error: %v", c.current, c.bump, err)
			continue
		}
		if got != c.want {
			t.Errorf("%q + %q: got %q, want %q", c.current, c.bump, got, c.want)
		}
	}
}

func TestRunUpdate_HappyPath(t *testing.T) {
	dir := t.TempDir()
	cwd, _ := os.Getwd()
	defer func() { _ = os.Chdir(cwd) }()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	if err := os.WriteFile("functionfly.jsonc",
		[]byte(`{"name":"alice/test","version":"1.0.0","runtime":"node20"}`),
		0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	out := captureStdout(t, func() {
		if err := runUpdate("patch"); err != nil {
			t.Fatalf("runUpdate: %v", err)
		}
	})
	for _, want := range []string{"1.0.0", "1.0.1", "ff publish"} {
		if !containsAny(out, want) {
			t.Errorf("missing %q in: %s", want, out)
		}
	}
	// Verify the manifest was actually bumped on disk.
	data, err := os.ReadFile(filepath.Join(dir, "functionfly.jsonc"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !containsAny(string(data), "1.0.1") {
		t.Errorf("manifest should have new version 1.0.1:\n%s", data)
	}
}

func TestRunUpdate_NoManifest(t *testing.T) {
	dir := t.TempDir()
	cwd, _ := os.Getwd()
	defer func() { _ = os.Chdir(cwd) }()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	if err := runUpdate("patch"); err == nil {
		t.Fatal("expected error when no manifest present")
	}
}
