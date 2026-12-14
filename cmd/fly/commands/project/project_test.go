package project

import (
	"archive/zip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// chdir points the process at dir for the duration of the test.
func chdir(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

func writeProj(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, "myproj.ffproj")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

const sampleProj = `{
  "schemaVersion": "1.0.0",
  "name": "myproj",
  "version": "0.1.0",
  "runtime": "node22-typescript",
  "assets": {
    "agents": [],
    "flows": [],
    "functions": [{"path": "functions/hello.fn", "type": "FN"}],
    "capabilities": []
  }
}`

func TestLoadProjectManifest(t *testing.T) {
	dir := t.TempDir()
	writeProj(t, dir, sampleProj)

	m, err := loadProjectManifest(filepath.Join(dir, "myproj.ffproj"))
	if err != nil {
		t.Fatalf("loadProjectManifest: %v", err)
	}
	if m.Name != "myproj" || m.Version != "0.1.0" || m.Runtime != "node22-typescript" {
		t.Errorf("unexpected manifest fields: %+v", m)
	}
	if len(m.Assets.Functions) != 1 || m.Assets.Functions[0].Path != "functions/hello.fn" {
		t.Errorf("functions assets not parsed: %+v", m.Assets.Functions)
	}
}

func TestLoadProjectManifestCorruptJSON(t *testing.T) {
	dir := t.TempDir()
	path := writeProj(t, dir, "{broken")
	if _, err := loadProjectManifest(path); err == nil {
		t.Fatal("corrupt .ffproj should error")
	}
}

func TestFindProjectManifestInRootAndSubdir(t *testing.T) {
	root := t.TempDir()

	// Not found anywhere → error mentioning init hint path.
	chdir(t, root)
	if _, err := findProjectManifest(); err == nil {
		t.Fatal("expected error when no .ffproj exists")
	}

	writeProj(t, root, sampleProj)
	got, err := findProjectManifest()
	if err != nil || got != "myproj.ffproj" {
		t.Fatalf("root lookup got %q, err %v", got, err)
	}

	// Subdirectory form: <subdir>/<name>.ffproj
	sub := filepath.Join(root, "svc")
	if err := os.Mkdir(sub, 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "myproj.ffproj")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "svc.ffproj"), []byte(sampleProj), 0600); err != nil {
		t.Fatal(err)
	}
	got, err = findProjectManifest()
	if err != nil || !strings.HasSuffix(got, filepath.Join("svc", "svc.ffproj")) {
		t.Fatalf("subdir lookup got %q, err %v", got, err)
	}
}

func TestBuildAssetsSkipsMissingAndCountsExisting(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)

	if err := os.MkdirAll(filepath.Join(dir, "functions"), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "functions", "hello.fn"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}

	m, err := loadProjectManifest(mustWrite(t, dir, sampleProj))
	if err != nil {
		t.Fatal(err)
	}

	// buildAssets must not error on missing refs and must visit existing ones.
	if err := buildAssets(m, "dist", "development", false, false); err != nil {
		t.Fatalf("buildAssets: %v", err)
	}
}

func TestGenerateBundleWritesValidJSONWithIdentity(t *testing.T) {
	dir := t.TempDir()

	m := &projectManifest{Name: "myproj", Version: "2.3.4", SchemaVersion: "1.0.0"}
	bundlePath := filepath.Join(dir, "myproj.ffbundle")
	if err := generateBundle(m, dir, bundlePath); err != nil {
		t.Fatalf("generateBundle: %v", err)
	}

	data, err := os.ReadFile(bundlePath) // #nosec G304 -- test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		ProjectID     string `json:"projectId"`
		Version       string `json:"version"`
		SchemaVersion string `json:"schemaVersion"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("bundle is not valid JSON: %v\n%s", err, data)
	}
	if parsed.ProjectID != "myproj" || parsed.Version != "2.3.4" || parsed.SchemaVersion != "1.0.0" {
		t.Errorf("bundle identity wrong: %+v", parsed)
	}
}

func TestCreatePackageProducesZipWithBundleAndMetadata(t *testing.T) {
	dir := t.TempDir()

	bundle := filepath.Join(dir, "myproj.ffbundle")
	if err := os.WriteFile(bundle, []byte(`{"ok":true}`), 0600); err != nil {
		t.Fatal(err)
	}

	m := &projectManifest{Name: "myproj", Version: "1.2.3", SchemaVersion: "1.0.0"}
	out := filepath.Join(dir, "out", "myproj.ffpkg")

	if err := createPackage(m, bundle, out, true, ""); err == nil {
		t.Fatal("--sign without --key-id must fail")
	}

	if err := createPackage(m, bundle, out, true, "key-42"); err != nil {
		t.Fatalf("createPackage: %v", err)
	}

	f, err := os.Open(out) // #nosec G304 -- test-controlled path
	if err != nil {
		t.Fatalf("package not written: %v", err)
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(f, fi.Size())
	if err != nil {
		t.Fatalf("not a valid zip: %v", err)
	}

	names := map[string]bool{}
	for _, zf := range zr.File {
		names[zf.Name] = true
	}
	if !names["myproj.ffbundle"] {
		t.Errorf("bundle missing from zip: %v", names)
	}
	if !names["package.json"] {
		t.Errorf("package.json missing from zip: %v", names)
	}

	pj, err := openZipFile(zr, "package.json")
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Signed  bool   `json:"signed"`
		KeyID   string `json:"keyID"`
	}
	if err := json.Unmarshal(pj, &meta); err != nil {
		t.Fatalf("package.json invalid: %v", err)
	}
	if !meta.Signed || meta.KeyID != "key-42" || meta.Name != "myproj" || meta.Version != "1.2.3" {
		t.Errorf("metadata wrong: %+v", meta)
	}
}

func TestFormatAssetRefsEmptyAndPopulated(t *testing.T) {
	if got := formatAssetRefs("agents", 0); got != "[]" {
		t.Errorf("zero count should render [], got %q", got)
	}
	got := formatAssetRefs("functions", 2)
	var refs []assetRef
	if err := json.Unmarshal([]byte(got), &refs); err != nil {
		t.Fatalf("refs not valid JSON: %v (%s)", err, got)
	}
	if len(refs) != 2 || refs[0].Type != "FN" || refs[0].Path != "functions/file1.fn" {
		t.Errorf("unexpected refs: %s", got)
	}
}

func TestCountFilesOnlyMatchingExt(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.fn", "b.fn", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if got := countFiles(dir, ".fn"); got != 2 {
		t.Errorf("countFiles(.fn) = %d, want 2", got)
	}
	if got := countFiles(dir, ".flow"); got != 0 {
		t.Errorf("countFiles(.flow) = %d, want 0", got)
	}
	if got := countFiles(filepath.Join(dir, "missing"), ".fn"); got != 0 {
		t.Errorf("missing dir should yield 0, got %d", got)
	}
}

func TestTypeForExtRoundTrip(t *testing.T) {
	for _, pair := range [][2]string{{"agt", "AGT"}, {"flow", "FLOW"}, {"fn", "FN"}, {"fci", "FCI"}, {"txt", "UNKNOWN"}} {
		if got := typeForExt(pair[0]); got != pair[1] {
			t.Errorf("typeForExt(%q) = %q, want %q", pair[0], got, pair[1])
		}
	}
}

func mustWrite(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, "myproj.ffproj")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func openZipFile(zr *zip.Reader, name string) ([]byte, error) {
	for _, zf := range zr.File {
		if zf.Name == name {
			rc, err := zf.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(rc)
		}
	}
	return nil, os.ErrNotExist
}
