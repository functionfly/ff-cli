package manifest

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// ManifestFileName is the canonical .fn/ directory manifest.
//
// This MUST stay in lockstep with the backend's
// `internal/ffn/manifest.go::ManifestFileName`. The CLI previously used
// "ffn.yaml", a name that appears nowhere in the backend — which meant
// `ff init` produced projects that `ff build` and `ff validate` could never
// read.
const ManifestFileName = "manifest.yaml"

// MaxManifestSize mirrors the backend's `ffn.MaxManifestSize` (64 KiB).
const MaxManifestSize = 64 * 1024

// FnManifest mirrors the backend's `ffn.FnManifest` (internal/ffn/manifest.go).
// Field-for-field so a directory that validates here is guaranteed to parse
// there. Do not add or drop fields without checking the backend first.
type FnManifest struct {
	Name          string                 `yaml:"name"`
	Version       string                 `yaml:"version"`
	Runtime       string                 `yaml:"runtime"`
	Entry         string                 `yaml:"entry,omitempty"`
	Description   string                 `yaml:"description,omitempty"`
	Author        string                 `yaml:"author,omitempty"`
	TimeoutMS     *int                   `yaml:"timeout_ms,omitempty"`
	MemoryMB      *int                   `yaml:"memory_mb,omitempty"`
	Deterministic *bool                  `yaml:"deterministic,omitempty"`
	Idempotent    *bool                  `yaml:"idempotent,omitempty"`
	InputSchema   map[string]interface{} `yaml:"input_schema,omitempty"`
	OutputSchema  map[string]interface{} `yaml:"output_schema,omitempty"`
	Permissions   []string               `yaml:"permissions,omitempty"`
	Depends       []string               `yaml:"depends,omitempty"`
	Intent        []string               `yaml:"intent,omitempty"`
	Tags          []string               `yaml:"tags,omitempty"`
	Examples      []string               `yaml:"examples,omitempty"`
	Env           map[string]string      `yaml:"env,omitempty"`
	SourceDir     string                 `yaml:"source_dir,omitempty"`
	SchemaDir     string                 `yaml:"schema_dir,omitempty"`
	Assurance     *AssuranceBlock        `yaml:"assurance,omitempty"`
}

// AssuranceBlock mirrors the backend's `ffn.AssuranceBlock`.
type AssuranceBlock struct {
	Compliance    []string `yaml:"compliance,omitempty"`
	DataClass     string   `yaml:"data_class,omitempty"`
	AuditLevel    string   `yaml:"audit_level,omitempty"`
	Verifiable    bool     `yaml:"verifiable,omitempty"`
	RetentionDays int      `yaml:"retention_days,omitempty"`
	PolicyRef     string   `yaml:"policy_ref,omitempty"`
}

type LocalBuildError struct {
	Code    string
	Message string
	Cause   error
	Fix     string
}

func (e *LocalBuildError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *LocalBuildError) Unwrap() error {
	return e.Cause
}

// publishableRuntimes is the set of runtime strings the backend accepts at the
// publish gate. Derived from the backend's canonical registry
// (`internal/runtimetypes.runtimeSpecs` filtered to `Publishable: true`).
// Editing this without editing the backend reintroduces the exact drift this
// check exists to catch — the parser tests pin both directions.
//
// EOL runtimes (node18, node20, node23) are deliberately absent: the backend
// fails closed on them, so accepting them here would only defer the error to
// publish time with a much worse message.
var publishableRuntimes = map[string]bool{
	// JavaScript / TypeScript
	"node22":            true,
	"node24":            true,
	"node-lite":         true,
	"bun":               true,
	"deno":              true,
	"node22-typescript": true,
	"typescript":        true,
	"typescript-wasm":   true,
	"wasm":              true,
	// Python
	"python3.11":     true,
	"python3.12":     true,
	"python3.13":     true,
	"python3.14":     true,
	"python-light":   true,
	"python-microvm": true,
	// Ruby
	"ruby":      true,
	"ruby3.3":   true,
	"ruby-wasm": true,
	// Native / compiled
	"rust":        true,
	"go":          true,
	"c":           true,
	"cpp":         true,
	"swift":       true,
	"swift6.0":    true,
	"kotlin":      true,
	"kotlin-wasm": true,
	"java":        true,
	"zig":         true,
	// WASM toolchains
	"swift-wasm": true,
	// Platform-specific
	"flypy":        true,
	"fly-ai":       true,
	"fly-machines": true,
	"rust-daemon":  true,
	"sar":          true,
	"prism":        true,
	"mruby":        true,
}

// locallyBuildableRuntimes is the subset `localbuild.BuildPackage` can
// actually compile on the developer's machine. A manifest may legitimately
// declare a publishable runtime we cannot build locally (e.g. `rust` needs a
// cross-compile toolchain); validation must not reject it, but the builder
// must fail loudly rather than silently emit an empty payload.
var locallyBuildableRuntimes = map[string]bool{
	"python-light":      true,
	"python3.11":        true,
	"python3.12":        true,
	"python3.13":        true,
	"python3.14":        true,
	"node22-typescript": true,
	"typescript":        true,
	"node22":            true,
	"bun":               true,
	"deno":              true,
}

// LocallyBuildable reports whether this manifest's runtime can be compiled by
// the local builder. Callers should surface the fix hint when it returns false.
func (m *FnManifest) LocallyBuildable() bool {
	return locallyBuildableRuntimes[m.Runtime]
}

func Parse(path string) (*FnManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &LocalBuildError{Code: "manifest_not_found", Message: fmt.Sprintf("cannot read %s", path), Cause: err}
	}

	if len(data) > MaxManifestSize {
		return nil, &LocalBuildError{
			Code:    "manifest_too_large",
			Message: fmt.Sprintf("%s exceeds %d bytes", ManifestFileName, MaxManifestSize),
		}
	}

	var m FnManifest
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, &LocalBuildError{Code: "manifest_parse_failed", Message: fmt.Sprintf("failed to parse %s", ManifestFileName), Cause: err}
	}

	if err := Validate(&m); err != nil {
		return nil, err
	}

	return &m, nil
}

func ParseFromDir(dir string) (*FnManifest, error) {
	return Parse(filepath.Join(dir, ManifestFileName))
}

func Validate(m *FnManifest) error {
	if m.Name == "" {
		return &LocalBuildError{Code: "manifest_invalid", Message: "name is required", Fix: "Add `name: <slug>` to " + ManifestFileName}
	}
	if err := validateName(m.Name); err != nil {
		return err
	}
	if m.Version == "" {
		return &LocalBuildError{Code: "manifest_invalid", Message: "version is required", Fix: "Add `version: 0.1.0` to " + ManifestFileName}
	}
	if err := validateVersion(m.Version); err != nil {
		return err
	}
	if m.Runtime == "" {
		return &LocalBuildError{Code: "manifest_invalid", Message: "runtime is required", Fix: "Add `runtime: python3.12` to " + ManifestFileName}
	}
	if err := validateRuntime(m.Runtime); err != nil {
		return err
	}
	// Path-traversal guards. A manifest becomes attacker-supplied input once a
	// third party can publish a package, and these fields get joined onto the
	// package directory by the builder.
	for _, field := range []struct{ name, val string }{
		{"entry", m.Entry},
		{"source_dir", m.SourceDir},
		{"schema_dir", m.SchemaDir},
	} {
		if validateRelativePath(field.val) != nil {
			return &LocalBuildError{
				Code:    "manifest_invalid",
				Message: fmt.Sprintf("%s must be a relative path inside the package: %q", field.name, field.val),
				Fix:     "Remove any leading '/' and any '..' segments",
			}
		}
	}
	return nil
}

var nameRegex = regexp.MustCompile(`^[a-z0-9-]+$`)

func validateName(name string) error {
	if len(name) > 64 {
		return &LocalBuildError{Code: "manifest_invalid", Message: "name must be 64 characters or less"}
	}
	if !nameRegex.MatchString(name) {
		return &LocalBuildError{Code: "manifest_invalid", Message: "name must contain only lowercase letters, numbers, and hyphens"}
	}
	if strings.HasPrefix(name, "-") || strings.HasSuffix(name, "-") {
		return &LocalBuildError{Code: "manifest_invalid", Message: "name cannot start or end with a hyphen"}
	}
	return nil
}

var semverRegex = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

func validateVersion(version string) error {
	if !semverRegex.MatchString(version) {
		return &LocalBuildError{
			Code:    "invalid_semver",
			Message: "version must be in semver format (x.y.z)",
			Fix:     "Use three dot-separated numbers, e.g. 0.1.0 (no 'v' prefix, no prerelease suffix)",
		}
	}
	return nil
}

func validateRuntime(runtime string) error {
	if !publishableRuntimes[runtime] {
		return &LocalBuildError{
			Code:    "manifest_invalid",
			Message: fmt.Sprintf("runtime %q is not a publishable runtime", runtime),
			Fix:     "Run 'ff runtimes' to list the runtimes this platform accepts",
		}
	}
	return nil
}

// validateRelativePath rejects absolute paths and any '..' traversal. An empty
// value is valid (it means "unset").
func validateRelativePath(p string) error {
	if p == "" {
		return nil
	}
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) {
		return fmt.Errorf("absolute path")
	}
	// Reject Windows drive letters (C:\...) which are absolute on Windows but
	// not on Linux — validating only on the host OS would let them through.
	if len(p) >= 2 && p[1] == ':' {
		return fmt.Errorf("drive-letter path")
	}
	for _, seg := range strings.Split(filepath.ToSlash(p), "/") {
		if seg == ".." {
			return fmt.Errorf("parent traversal")
		}
	}
	return nil
}

func IsFnProject(dir string) bool {
	manifestPath := filepath.Join(dir, ManifestFileName)
	if _, err := os.Stat(manifestPath); err != nil {
		return false
	}
	return true
}

func DetectFunctionDir(cwd string) (string, string, error) {
	if IsFnProject(cwd) {
		return cwd, filepath.Base(cwd), nil
	}

	functionsDir := filepath.Join(cwd, "functions")
	if entries, err := os.ReadDir(functionsDir); err == nil {
		var funcs []string
		for _, e := range entries {
			if e.IsDir() && IsFnProject(filepath.Join(functionsDir, e.Name())) {
				funcs = append(funcs, e.Name())
			}
		}
		if len(funcs) == 1 {
			fnDir := filepath.Join(functionsDir, funcs[0])
			return fnDir, funcs[0], nil
		}
		if len(funcs) > 1 {
			return "", "", &LocalBuildError{
				Code:    "multiple_functions_found",
				Message: fmt.Sprintf("multiple functions found in %s/functions. Use --function=<name>", cwd),
				Fix:     "Specify one of: " + strings.Join(funcs, ", "),
			}
		}
	}

	return "", "", &LocalBuildError{
		Code:    "no_manifest_found",
		Message: fmt.Sprintf("no %s found in current directory", ManifestFileName),
		Fix:     "Run 'ff init' to create a new function or cd to a function directory",
	}
}
