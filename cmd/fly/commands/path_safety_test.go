package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSafeWritePathBlocksSymlinks(t *testing.T) {
	dir := t.TempDir()

	target := filepath.Join(dir, "target")
	if err := os.Symlink("/etc/passwd", target); err != nil {
		t.Skipf("cannot create symlinks in this environment: %v", err)
	}

	_, err := safeWritePath(target)
	if err == nil {
		t.Fatal("expected error for symlink path, got nil")
	}
}

func TestSafeWritePathRejectsTraversal(t *testing.T) {
	root := t.TempDir()

	outer := filepath.Join(root, "outer")
	if err := os.MkdirAll(outer, 0o700); err != nil {
		t.Fatalf("setup: %v", err)
	}
	inner := filepath.Join(outer, "inner")
	if err := os.MkdirAll(inner, 0o700); err != nil {
		t.Fatalf("setup: %v", err)
	}
	t.Chdir(inner)

	// The policy also permits writes under the user's home directory. When
	// the system temp dir lives inside home (Windows), this fixture is not
	// outside the allowed tree, so there is nothing to reject.
	if home, homeErr := os.UserHomeDir(); homeErr == nil {
		if rel, relErr := filepath.Rel(home, root); relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			t.Skipf("temp dir %s is under home %s; traversal fixture is inside the allowed home tree", root, home)
		}
	}

	_, err := safeWritePath(filepath.Join(root, "outer", "evil.txt"))
	if err == nil {
		t.Fatal("expected error for traversal outside cwd, got nil")
	}
}
