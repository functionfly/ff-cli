package watcher

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestShouldIgnoreFile(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		// temp/editor/build artifacts → ignored
		{"temp suffix", "main.ts.tmp", true},
		{"editor swap", "index.js.swp", true},
		{"backup", "old.bak", true},
		{"log", "debug.log", true},
		{"wasm artifact", "module.wasm", true},
		{"node_modules", "node_modules/react/index.js", true},
		{"git dir", ".git/objects/ab", true},
		{"dist", "dist/bundle.js", true},
		{"build", "build/out.js", true},
		{"target", "target/release/app", true},

		// CLI tooling by exact base name → ignored
		{"cli binary", "./ff", true},
		{"fly binary", "bin/fly", true},
		{"functionfly binary", "/usr/local/bin/functionfly", true},
		{"local runtime", "tmp/functionfly-local", true},
		{"migrate binary", "cmd/migrate", true},
		{"health monitor", "health-monitor", true},
		{"orchestrator", "orchestrator-api", true},

		// user code that merely contains the letters must NOT be ignored (regression)
		{"traffic fn", "traffic/main.js", false},
		{"coffee ts", "src/coffee.ts", false},
		{"diff py", "diff.py", false},
		{"effect js", "effects/effect.js", false},
		{"plain source", "index.js", false},
		{"handler", "handler.py", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ShouldIgnoreFile(tc.in); got != tc.want {
				t.Errorf("ShouldIgnoreFile(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func chdirTmp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	return dir
}

func touch(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestIdentifyWatchableFilesByRuntime(t *testing.T) {
	dir := chdirTmp(t)

	files := map[string]string{
		"functionfly.jsonc":  "{}",
		"package.json":       "{}",
		"package-lock.json":  "{}",
		"index.js":           "",
		"main.py":            "",
		"requirements.txt":   "",
	}
	for name, content := range files {
		touch(t, filepath.Join(dir, name), content)
	}

	got := IdentifyWatchableFiles("node20")
	wantContains := []string{"functionfly.jsonc", "package.json", "package-lock.json", "index.js"}
	for _, want := range wantContains {
		found := false
		for _, f := range got {
			if f == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("node20 watch list missing %q; got %v", want, got)
		}
	}
	for _, f := range got {
		if f == "main.py" {
			t.Errorf("python entry should not be watched for node20: %v", got)
		}
	}

	pyList := IdentifyWatchableFiles("python3.11")
	var hasPy, hasJS bool
	for _, f := range pyList {
		switch f {
		case "main.py":
			hasPy = true
		case "index.js":
			hasJS = true
		}
	}
	if !hasPy || hasJS {
		t.Errorf("python watch list wrong: %v", pyList)
	}
}

func TestIdentifyWatchableFilesEmptyDir(t *testing.T) {
	chdirTmp(t)
	if got := IdentifyWatchableFiles("node20"); len(got) != 0 {
		t.Errorf("empty project should watch nothing, got %v", got)
	}
}

func TestWatchFilesSkipsMissingAndTracksAdded(t *testing.T) {
	dir := chdirTmp(t)
	touch(t, filepath.Join(dir, "exists.js"), "")

	fw, err := NewFileWatcher(func(string) {})
	if err != nil {
		t.Fatalf("NewFileWatcher: %v", err)
	}
	defer fw.Stop()

	if err := fw.WatchFiles([]string{
		filepath.Join(dir, "exists.js"),
		filepath.Join(dir, "missing.js"),
	}); err != nil {
		t.Fatalf("WatchFiles: %v", err)
	}

	watched := fw.GetWatchedFiles()
	if len(watched) != 1 || filepath.Base(watched[0]) != "exists.js" {
		t.Errorf("watched = %v, want only exists.js", watched)
	}
}

func TestFileWatcherFiresOnChangeOnWrite(t *testing.T) {
	dir := chdirTmp(t)
	target := filepath.Join(dir, "index.js")
	touch(t, target, "v1")

	var mu sync.Mutex
	var fired []string
	done := make(chan struct{}, 8)
	fw, err := NewFileWatcher(func(name string) {
		mu.Lock()
		fired = append(fired, name)
		mu.Unlock()
		select {
		case done <- struct{}{}:
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer fw.Stop()

	if err := fw.WatchFiles([]string{target}); err != nil {
		t.Fatal(err)
	}
	fw.Start()

	// Editors typically write-then-rename; a plain append triggers Write.
	time.Sleep(100 * time.Millisecond) // let inotify settle
	fh, err := os.OpenFile(target, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fh.WriteString("// changed"); err != nil {
		t.Fatal(err)
	}
	fh.Close()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		mu.Lock()
		defer mu.Unlock()
		t.Fatalf("onChange never fired; events seen: %v", fired)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(fired) == 0 || filepath.Base(fired[0]) != "index.js" {
		t.Errorf("callback got %v, want index.js", fired)
	}
}

func TestStopClosesCleanly(t *testing.T) {
	chdirTmp(t)
	fw, err := NewFileWatcher(func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	if err := fw.Stop(); err != nil {
		t.Fatalf("first Stop: %v", err)
	}
}
