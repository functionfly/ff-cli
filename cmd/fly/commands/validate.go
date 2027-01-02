package commands

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/localbuild/manifest"
)

func NewValidateCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "validate [source-dir]",
		Short: "Validate a .fn directory manifest",
		Long: `Validate the manifest.yaml in a .fn source directory.

Validation runs entirely locally and works offline. The checks are:

  - manifest.yaml parses as YAML
  - Required fields present (name, version, runtime)
  - Name format (lowercase letters, digits, hyphens; 1-64 chars)
  - Version in semver format (x.y.z)
  - Runtime is one the platform will accept at publish
  - entry / source_dir / schema_dir are relative paths with no '..' traversal
  - Manifest size (64KB limit)

This uses the same parser as 'ff build', so a directory that validates here is
guaranteed to build.

Examples:
  ff validate my-function.fn/
  ff validate --json          # Machine-readable output
  ff validate                 # Validate current directory`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			sourceDir := "."
			if len(args) > 0 {
				sourceDir = args[0]
			}
			return runValidate(sourceDir, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

type ValidationError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
	Fix     string `json:"fix,omitempty"`
}

type ValidationResult struct {
	OK     bool              `json:"ok"`
	Dir    string            `json:"dir"`
	Name   string            `json:"name,omitempty"`
	Errors []ValidationError `json:"errors,omitempty"`
}

// runValidate checks a .fn directory's manifest locally.
//
// This previously POSTed to /v1/validate and required authentication. No such
// endpoint exists on the orchestrator — the backend's ffn handler implements
// Validate but is never registered on a router — so the command failed with a
// misleading "not logged in" for valid projects and a 404 for logged-in ones.
// Validation needs no network and no credentials, so it now runs against the
// shared local parser.
func runValidate(sourceDir string, asJSON bool) error {
	manifestPath := filepath.Join(sourceDir, manifest.ManifestFileName)

	data, err := os.ReadFile(manifestPath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%s is not a .fn directory (missing %s)", sourceDir, manifest.ManifestFileName)
		}
		return fmt.Errorf("failed to read %s: %w", manifest.ManifestFileName, err)
	}

	if len(data) > manifest.MaxManifestSize {
		res := ValidationResult{
			OK:  false,
			Dir: sourceDir,
			Errors: []ValidationError{{
				Code:    "manifest_too_large",
				Message: fmt.Sprintf("%s exceeds %d byte limit (got %d bytes)", manifest.ManifestFileName, manifest.MaxManifestSize, len(data)),
			}},
		}
		return reportValidation(res, asJSON)
	}

	m, perr := manifest.Parse(manifestPath)
	if perr != nil {
		res := ValidationResult{
			OK:     false,
			Dir:    sourceDir,
			Errors: []ValidationError{toValidationError(perr)},
		}
		return reportValidation(res, asJSON)
	}

	res := ValidationResult{
		OK:   true,
		Dir:  sourceDir,
		Name: m.Name,
	}
	if !m.LocallyBuildable() {
		// Not a failure — the runtime is publishable, the CLI just cannot
		// compile it locally. Surface it so the user is not surprised later.
		res.Errors = append(res.Errors, ValidationError{
			Code:    "runtime_not_locally_buildable",
			Message: fmt.Sprintf("runtime %q cannot be built by 'ff build' on this machine", m.Runtime),
			Fix:     "The runtime is still publishable; only local builds are affected",
		})
	}
	return reportValidation(res, asJSON)
}

func toValidationError(err error) ValidationError {
	ve := ValidationError{Message: err.Error()}

	var lbe *manifest.LocalBuildError
	if errors.As(err, &lbe) {
		ve.Code = lbe.Code
		ve.Message = lbe.Message
		ve.Fix = lbe.Fix
		return ve
	}
	ve.Code = "invalid_manifest"
	return ve
}

func reportValidation(res ValidationResult, asJSON bool) error {
	if asJSON {
		printJSON(res)
		if !res.OK {
			// The JSON body is the machine-readable result; return a short error
			// so the exit code still signals failure for scripts that only check
			// $?. root.go sets SilenceErrors, so this prints nothing extra.
			return fmt.Errorf("validation failed with %d error(s)", len(res.Errors))
		}
		return nil
	}

	if !res.OK {
		fmt.Printf("✗ Validation failed for %s\n\n", res.Dir)
		for _, e := range res.Errors {
			fmt.Printf("  %s: %s\n", e.Code, e.Message)
			if e.Fix != "" {
				fmt.Printf("    → %s\n", e.Fix)
			}
		}
		return fmt.Errorf("validation failed with %d error(s)", len(res.Errors))
	}

	for _, e := range res.Errors {
		// Non-fatal advisory (currently only the local-build warning).
		fmt.Printf("⚠ %s: %s\n", e.Code, e.Message)
		if e.Fix != "" {
			fmt.Printf("  → %s\n", e.Fix)
		}
	}
	fmt.Printf("✓ %s is valid\n", res.Dir)
	return nil
}
