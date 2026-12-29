package testing

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/functionfly/ff-cli/internal/manifest"
)

func validManifest() *manifest.Manifest {
	return &manifest.Manifest{Name: "slugify", Version: "1.0.0", Runtime: "node22"}
}

func TestValidateManifestPasses(t *testing.T) {
	v := NewValidator(validManifest())
	res := v.ValidateManifest()
	if !res.Passed {
		t.Errorf("expected pass, got %+v", res)
	}
}

func TestValidateManifestMissingFields(t *testing.T) {
	cases := []struct {
		name      string
		mutate    func(*manifest.Manifest)
		wantCheck string
	}{
		{"no name", func(m *manifest.Manifest) { m.Name = "" }, "Manifest: Name"},
		{"no version", func(m *manifest.Manifest) { m.Version = "" }, "Manifest: Version"},
		{"no runtime", func(m *manifest.Manifest) { m.Runtime = "" }, "Manifest: Runtime"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := validManifest()
			tc.mutate(m)
			res := NewValidator(m).ValidateManifest()
			if res.Passed {
				t.Fatalf("expected failure, got %+v", res)
			}
			if res.Check != tc.wantCheck {
				t.Errorf("check = %q, want %q", res.Check, tc.wantCheck)
			}
		})
	}
}

func TestValidateManifestInvalidRuntime(t *testing.T) {
	m := validManifest()
	m.Runtime = "cobol77"
	res := NewValidator(m).ValidateManifest()
	if res.Passed {
		t.Fatal("cobol77 must not validate")
	}
	for _, want := range []string{"cobol77", "node22", "python3.12"} {
		if !strings.Contains(res.Message, want) {
			t.Errorf("message %q should mention %q", res.Message, want)
		}
	}
}

func chdirProject(t *testing.T, files map[string]string) string {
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
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestValidateRuntimeNodeRequiresPackageJSON(t *testing.T) {
	chdirProject(t, map[string]string{})
	res := NewValidator(validManifest()).ValidateRuntime()
	if res.Passed || !strings.Contains(res.Message, "package.json") {
		t.Errorf("node runtime without package.json should fail: %+v", res)
	}

	chdirProject(t, map[string]string{"package.json": `{"name":"x"}`})
	if res := NewValidator(validManifest()).ValidateRuntime(); !res.Passed {
		t.Errorf("node runtime with package.json should pass: %+v", res)
	}
}

func TestValidateRuntimePythonAcceptsAnyDepFile(t *testing.T) {
	m := validManifest()
	m.Runtime = "python3.12"

	chdirProject(t, map[string]string{})
	if res := NewValidator(m).ValidateRuntime(); res.Passed {
		t.Error("python without dep file should fail")
	}

	chdirProject(t, map[string]string{"requirements.txt": "flask\n"})
	if res := NewValidator(m).ValidateRuntime(); !res.Passed {
		t.Errorf("requirements.txt should satisfy python runtime: %+v", res)
	}

	chdirProject(t, map[string]string{"pyproject.toml": "[project]\nname='x'\n"})
	if res := NewValidator(m).ValidateRuntime(); !res.Passed {
		t.Errorf("pyproject.toml should satisfy python runtime: %+v", res)
	}
}

func TestValidateRuntimeRustRequiresCargoToml(t *testing.T) {
	m := validManifest()
	m.Runtime = "rust"

	chdirProject(t, map[string]string{})
	if res := NewValidator(m).ValidateRuntime(); res.Passed {
		t.Error("rust without Cargo.toml should fail")
	}

	chdirProject(t, map[string]string{"Cargo.toml": "[package]\nname='x'\n"})
	if res := NewValidator(m).ValidateRuntime(); !res.Passed {
		t.Errorf("rust with Cargo.toml should pass: %+v", res)
	}
}

func TestValidateDependenciesMirrorsRuntimeFiles(t *testing.T) {
	dir := chdirProject(t, map[string]string{"Cargo.toml": "[package]\nname='x'\n"})
	_ = dir
	m := validManifest()
	m.Runtime = "rust"
	if res := NewValidator(m).ValidateDependencies(); !res.Passed {
		t.Errorf("deps should pass when Cargo.toml exists: %+v", res)
	}
	m.Runtime = "bun"
	if res := NewValidator(m).ValidateDependencies(); res.Passed {
		t.Error("bun deps should fail without package.json")
	}
}

func TestValidateStrictDetectsSensitiveFilesAndMissingEntry(t *testing.T) {
	chdirProject(t, map[string]string{
		".env":         "SECRET=1\n",
		"secrets.json": "{}",
	})

	v := NewValidator(validManifest())
	results := v.ValidateStrict()

	var sawSensitive, sawEntry bool
	for _, r := range results {
		switch r.Check {
		case "Security: Sensitive Files":
			sawSensitive = true
		case "Entry Point":
			sawEntry = true
		}
	}
	if !sawSensitive {
		t.Error(".env/secrets.json presence must flag sensitive-files check")
	}
	if !sawEntry {
		t.Error("missing index.js for node22 must flag entry-point check")
	}
}

func TestValidateStrictAllClean(t *testing.T) {
	chdirProject(t, map[string]string{
		"package.json": `{}`,
		"index.js":     "export default 1",
	})
	results := NewValidator(validManifest()).ValidateStrict()
	if len(results) != 1 || !results[0].Passed {
		t.Fatalf("clean project should yield single passing result, got %+v", results)
	}
}

func TestFindLargeFiles(t *testing.T) {
	dir := chdirProject(t, map[string]string{
		"small.bin": strings.Repeat("a", 100),
	})
	if err := os.WriteFile(filepath.Join(dir, "huge.bin"), make([]byte, 2048), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "giant"), make([]byte, 4096), 0600); err != nil {
		t.Fatal(err)
	}

	found := findLargeFiles(".", 1024)
	if len(found) != 1 || filepath.Base(found[0]) != "huge.bin" {
		t.Errorf("should find only huge.bin (skip hidden dirs), got %v", found)
	}
	if found := findLargeFiles(".", 10*1024*1024); len(found) != 0 {
		t.Errorf("nothing exceeds 10MB, got %v", found)
	}
}

func TestGetEntryPointByRuntime(t *testing.T) {
	cases := map[string]string{
		"node22": "index.js", "node24": "index.js", "deno": "index.js",
		"bun": "index.ts", "python3.12": "main.py", "rust": "src/lib.rs",
		"node22-typescript": "index.ts",
	}
	for runtime, want := range cases {
		m := validManifest()
		m.Runtime = runtime
		if got := NewValidator(m).getEntryPoint(); got != want {
			t.Errorf("runtime %s entry = %q, want %q", runtime, got, want)
		}
	}
}
