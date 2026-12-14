package testing

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/functionfly/ff-cli/internal/manifest"
)

// Validator handles function validation
type Validator struct {
	manifest *manifest.Manifest
}

// NewValidator creates a new validator
func NewValidator(m *manifest.Manifest) *Validator {
	return &Validator{manifest: m}
}

// ValidateManifest validates the function manifest
func (v *Validator) ValidateManifest() ValidationResult {
	if v.manifest.Name == "" {
		return ValidationResult{
			Check:   "Manifest: Name",
			Passed:  false,
			Message: "function name is required",
		}
	}

	if v.manifest.Version == "" {
		return ValidationResult{
			Check:   "Manifest: Version",
			Passed:  false,
			Message: "function version is required",
		}
	}

	if v.manifest.Runtime == "" {
		return ValidationResult{
			Check:   "Manifest: Runtime",
			Passed:  false,
			Message: "runtime is required",
		}
	}

	// Check for valid runtime
	validRuntimes := []string{"node18", "node20", "python3.11", "deno", "bun", "rust", "browser-wasm"}
	isValidRuntime := false
	for _, runtime := range validRuntimes {
		if v.manifest.Runtime == runtime {
			isValidRuntime = true
			break
		}
	}

	if !isValidRuntime {
		return ValidationResult{
			Check:   "Manifest: Runtime",
			Passed:  false,
			Message: fmt.Sprintf("invalid runtime '%s', must be one of: %s", v.manifest.Runtime, strings.Join(validRuntimes, ", ")),
		}
	}

	return ValidationResult{
		Check:   "Manifest",
		Passed:  true,
		Message: "manifest is valid",
	}
}

// ValidateRuntime validates runtime compatibility
func (v *Validator) ValidateRuntime() ValidationResult {
	// Check if runtime files exist
	switch v.manifest.Runtime {
	case "node18", "node20", "deno", "bun":
		if !fileExists("package.json") {
			return ValidationResult{
				Check:   "Runtime: Node.js",
				Passed:  false,
				Message: "package.json not found for Node.js runtime",
			}
		}
	case "python3.11":
		pythonFiles := []string{"requirements.txt", "pyproject.toml", "setup.py"}
		found := false
		for _, file := range pythonFiles {
			if fileExists(file) {
				found = true
				break
			}
		}
		if !found {
			return ValidationResult{
				Check:   "Runtime: Python",
				Passed:  false,
				Message: "no Python dependency file found (requirements.txt, pyproject.toml, or setup.py)",
			}
		}
	case "rust":
		if !fileExists("Cargo.toml") {
			return ValidationResult{
				Check:   "Runtime: Rust",
				Passed:  false,
				Message: "Cargo.toml not found for Rust runtime",
			}
		}
	}

	return ValidationResult{
		Check:   "Runtime",
		Passed:  true,
		Message: fmt.Sprintf("runtime '%s' is compatible", v.manifest.Runtime),
	}
}

// ValidateDependencies validates function dependencies
func (v *Validator) ValidateDependencies() ValidationResult {
	switch v.manifest.Runtime {
	case "node18", "node20", "deno", "bun":
		if !fileExists("package.json") {
			return ValidationResult{
				Check:   "Dependencies: Node.js",
				Passed:  false,
				Message: "package.json not found",
			}
		}
	case "python3.11":
		pythonDepsFound := false
		pythonDepFiles := []string{"requirements.txt", "pyproject.toml", "setup.py"}
		for _, file := range pythonDepFiles {
			if fileExists(file) {
				pythonDepsFound = true
				break
			}
		}
		if !pythonDepsFound {
			return ValidationResult{
				Check:   "Dependencies: Python",
				Passed:  false,
				Message: "no dependency file found",
			}
		}
	case "rust":
		if !fileExists("Cargo.toml") {
			return ValidationResult{
				Check:   "Dependencies: Rust",
				Passed:  false,
				Message: "Cargo.toml not found",
			}
		}
	}

	return ValidationResult{
		Check:   "Dependencies",
		Passed:  true,
		Message: "dependencies are valid",
	}
}

// ValidateStrict runs additional strict validation checks
func (v *Validator) ValidateStrict() []ValidationResult {
	results := []ValidationResult{}

	// Check for sensitive files that shouldn't be included
	sensitiveFiles := []string{".env", ".env.local", ".env.production", "secrets.json", "config.json"}
	for _, file := range sensitiveFiles {
		if fileExists(file) {
			results = append(results, ValidationResult{
				Check:   "Security: Sensitive Files",
				Passed:  false,
				Message: fmt.Sprintf("potentially sensitive file '%s' found in project", file),
			})
		}
	}

	// Check function entry point exists
	entryPoint := v.getEntryPoint()
	if entryPoint != "" && !fileExists(entryPoint) {
		results = append(results, ValidationResult{
			Check:   "Entry Point",
			Passed:  false,
			Message: fmt.Sprintf("entry point '%s' not found", entryPoint),
		})
	}

	// Check for large files that might cause deployment issues
	largeFiles := findLargeFiles(".", 10*1024*1024) // 10MB
	if len(largeFiles) > 0 {
		results = append(results, ValidationResult{
			Check:   "File Size",
			Passed:  false,
			Message: fmt.Sprintf("large files found: %s", strings.Join(largeFiles, ", ")),
		})
	}

	// If no issues found, return success
	if len(results) == 0 {
		results = append(results, ValidationResult{
			Check:   "Strict Validation",
			Passed:  true,
			Message: "all strict validation checks passed",
		})
	}

	return results
}

// getEntryPoint returns the expected entry point file for the runtime
func (v *Validator) getEntryPoint() string {
	switch v.manifest.Runtime {
	case "node18", "node20", "deno":
		return "index.js"
	case "bun":
		return "index.ts"
	case "python3.11":
		return "main.py"
	case "rust":
		return "src/lib.rs"
	case "browser-wasm":
		return "index.js"
	default:
		return ""
	}
}

// fileExists checks if a file exists
func fileExists(filename string) bool {
	_, err := os.Stat(filename)
	return !os.IsNotExist(err)
}

// findLargeFiles finds files larger than the specified size, ignoring hidden
// entries (dotfiles and dot-directories such as .git are skipped entirely so
// VCS internals never trip the deployment size check).
func findLargeFiles(dir string, maxSize int64) []string {
	var largeFiles []string

	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}

		// Skip hidden files and descend past hidden directories (.git, .cache…).
		if strings.HasPrefix(info.Name(), ".") && path != "." {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if info.IsDir() {
			return nil
		}

		if info.Size() > maxSize {
			largeFiles = append(largeFiles, path)
		}

		return nil
	})

	return largeFiles
}
