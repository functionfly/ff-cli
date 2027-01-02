package commands

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/localbuild/fnenc"
)

func NewMigrateCmd() *cobra.Command {
	var force bool
	var asJSON bool
	var dryRun bool
	var outputDir string
	cmd := &cobra.Command{
		Use:   "migrate <artifact.fn>",
		Short: "Expand a built .fn artifact back into a source directory",
		Long: `Extract source and metadata from a built .fn artifact into a new
source directory containing manifest.yaml plus the original handler.

This runs entirely locally — no network access and no authentication required.

The generated manifest is a starting point: it carries the artifact's name,
version, runtime and entrypoint, but omits fields that are not encoded in the
artifact (intent, examples, assurance). Review it, then run 'ff validate'
and 'ff build' to regenerate a .fn.

--dry-run reports what would be written without touching the filesystem.

Examples:
  ff migrate build/out/my-function.fn
  ff migrate my-function.fn --output my-function.fn
  ff migrate my-function.fn --force
  ff migrate my-function.fn --dry-run`,
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMigrate(args[0], outputDir, force, asJSON, dryRun)
		},
	}
	cmd.Flags().StringVarP(&outputDir, "output", "O", "", "Output directory (default: <name>.fn)")
	cmd.Flags().BoolVarP(&force, "force", "f", false, "Overwrite existing output directory")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show what would change without writing files")
	return cmd
}

type MigrateResult struct {
	OK           bool     `json:"ok"`
	SourceFile   string   `json:"source_file"`
	OutputDir    string   `json:"output_dir"`
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	Runtime      string   `json:"runtime"`
	SourceFiles  []string `json:"source_files"`
	DryRun       bool     `json:"dry_run,omitempty"`
	ErrorCode    string   `json:"error_code,omitempty"`
	ErrorMessage string   `json:"error_message,omitempty"`
}

// runMigrate expands a .fn artifact into an editable source directory.
//
// This previously POSTed to /v1/migrate and required authentication. That
// endpoint does not exist on the orchestrator (the backend's ffn handler
// implements HandleBuild/HandlePack/HandleUnpack/HandleInspect but the handler
// is never registered on a router), so the command could only ever fail. The
// artifact is fully self-describing, so the expansion happens locally.
func runMigrate(sourceFn, outputDir string, force, asJSON, dryRun bool) error {
	stat, err := os.Stat(sourceFn)
	if err != nil {
		return fmt.Errorf("failed to stat %s: %w", sourceFn, err)
	}
	if stat.IsDir() {
		return fmt.Errorf("%s is a directory, not a .fn artifact file", sourceFn)
	}

	data, err := os.ReadFile(sourceFn)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", sourceFn, err)
	}

	decoded, err := fnenc.Decode(data)
	if err != nil {
		if asJSON {
			printJSON(MigrateResult{
				OK:           false,
				SourceFile:   sourceFn,
				ErrorCode:    "invalid_artifact",
				ErrorMessage: err.Error(),
			})
			return err
		}
		return fmt.Errorf("failed to decode %s: %w", sourceFn, err)
	}

	h := decoded.Header
	if h.Name == "" || h.Runtime == "" {
		return fmt.Errorf("%s is missing required header fields (name, runtime)", sourceFn)
	}

	entrypoint := h.Entrypoint
	if entrypoint == "" {
		entrypoint = "handler.py"
	}

	source, ext, err := extractSource(decoded)
	if err != nil {
		if asJSON {
			printJSON(MigrateResult{
				OK:           false,
				SourceFile:   sourceFn,
				ErrorCode:    "unsupported_payload",
				ErrorMessage: err.Error(),
			})
			return err
		}
		return fmt.Errorf("failed to extract source from %s: %w", sourceFn, err)
	}

	if outputDir == "" {
		outputDir = h.Name + ".fn"
	}

	// The entrypoint recorded in the header may not match the file extension we
	// actually recovered; keep them consistent so `ff build` can find it.
	if filepathExt(entrypoint) != ext {
		entrypoint = entrypointBase(entrypoint) + ext
	}

	manifestYAML := renderManifest(h, entrypoint)

	files := map[string][]byte{
		entrypoint:      source,
		"manifest.yaml": []byte(manifestYAML),
	}

	res := MigrateResult{
		OK:         true,
		SourceFile: sourceFn,
		OutputDir:  outputDir,
		Name:       h.Name,
		Version:    h.Version,
		Runtime:    h.Runtime,
		DryRun:     dryRun,
	}
	for name := range files {
		res.SourceFiles = append(res.SourceFiles, name)
	}

	if dryRun {
		return reportMigrate(res, asJSON, true)
	}

	if err := os.MkdirAll(outputDir, 0o750); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}
	for name, content := range files {
		p := outputDir + string(os.PathSeparator) + name
		if _, err := os.Stat(p); err == nil && !force {
			return fmt.Errorf("%s already exists\n   → Use --force to overwrite", p)
		}
		if err := os.WriteFile(p, content, 0o600); err != nil {
			return fmt.Errorf("failed to write %s: %w", p, err)
		}
	}

	return reportMigrate(res, asJSON, false)
}

func extractSource(f *fnenc.File) ([]byte, string, error) {
	switch {
	case f.Payload.Python != nil:
		return f.Payload.Python.PySource, ".py", nil
	case f.Payload.JavaScript != nil:
		return f.Payload.JavaScript.JSSource, ".js", nil
	default:
		return nil, "", fmt.Errorf("artifact payload has no source member (the CLI only migrates python and javascript payloads)")
	}
}

func renderManifest(h *fnenc.Header, entrypoint string) string {
	var b []byte
	appendLine := func(format string, args ...interface{}) {
		b = append(b, []byte(fmt.Sprintf(format, args...))...)
		b = append(b, '\n')
	}
	appendLine("# Generated by 'ff migrate'. Review before rebuilding.")
	appendLine("# Fields not encoded in the .fn artifact (intent, examples,")
	appendLine("# assurance, permissions) are intentionally absent.")
	appendLine("name: %s", h.Name)
	appendLine("version: %s", h.Version)
	appendLine("runtime: %s", h.Runtime)
	appendLine("entry: %s", entrypoint)
	if h.Description != "" {
		appendLine("description: %q", h.Description)
	}
	if h.Author != "" {
		appendLine("author: %q", h.Author)
	}
	appendLine("timeout_ms: %d", h.TimeoutMS)
	appendLine("memory_mb: %d", h.MemoryMB)
	appendLine("deterministic: %v", h.Deterministic)
	appendLine("idempotent: %v", h.Idempotent)
	for _, tag := range h.Tags {
		appendLine("tags:\n  - %s", tag)
	}
	for _, dep := range h.Depends {
		appendLine("depends:\n  - %s", dep)
	}
	return string(b)
}

func filepathExt(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '.' {
			return p[i:]
		}
		if p[i] == '/' || p[i] == '\\' {
			break
		}
	}
	return ""
}

func entrypointBase(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' || p[i] == '\\' {
			return p[:i]
		}
	}
	return p
}

func reportMigrate(res MigrateResult, asJSON, dryRun bool) error {
	if asJSON {
		printJSON(res)
		if !res.OK {
			return errors.New(res.ErrorMessage)
		}
		return nil
	}

	if dryRun {
		fmt.Printf("🔍 Dry-run: would migrate %s -> %s/\n", res.SourceFile, res.OutputDir)
		fmt.Printf("  Name:        %s\n", res.Name)
		fmt.Printf("  Version:     %s\n", res.Version)
		fmt.Printf("  Runtime:     %s\n", res.Runtime)
		fmt.Printf("  Files that would be written (%d):\n", len(res.SourceFiles))
		for _, f := range res.SourceFiles {
			fmt.Printf("    - %s\n", f)
		}
		fmt.Printf("\nRun without --dry-run to perform the migration.\n")
		return nil
	}

	fmt.Printf("✓ Migrated %s -> %s/\n", res.SourceFile, res.OutputDir)
	fmt.Printf("  Name:    %s\n", res.Name)
	fmt.Printf("  Version: %s\n", res.Version)
	fmt.Printf("  Runtime: %s\n", res.Runtime)
	for _, f := range res.SourceFiles {
		fmt.Printf("    - %s\n", f)
	}
	fmt.Printf("\nNext: review manifest.yaml, then run 'ff validate' and 'ff build'.\n")
	return nil
}
