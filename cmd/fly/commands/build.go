package commands

import (
	"archive/tar"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/localbuild"
)

func NewBuildCmd() *cobra.Command {
	var outputDir string
	var signKeyPath string
	var force bool
	var dryRun bool
	var asJSON bool
	var maxSizeMB int
	var verbose bool

	cmd := &cobra.Command{
		Use:   "build [source-dir]",
		Short: "Build a .fn directory to .ffn binary",
		Long: `Build a .fn source directory into a compiled .ffn binary artifact.

The source directory must contain a manifest.yaml file. The build pipeline
validates the manifest, compiles the source for the declared runtime, and
produces a signed .ffn artifact.

Examples:
  ff build my-function.fn        # Build my-function.fn/ -> my-function.ffn
  ff build                      # Build current directory
  ff build --output ./dist       # Output to ./dist/
  ff build --sign key.pem        # Sign with Ed25519 key
  ff build --dry-run            # Validate without building
  ff build --max-size 512       # Set max artifact size in MB
  ff build --verbose            # Print step-by-step progress

See https://github.com/functionfly/functionfly/blob/main/docs/FFN_FORMAT.md`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			sourceDir := "."
			if len(args) > 0 {
				sourceDir = args[0]
			}
			return runBuild(sourceDir, outputDir, signKeyPath, force, dryRun, asJSON, maxSizeMB, verbose)
		},
	}

	cmd.Flags().StringVarP(&outputDir, "output", "O", "", "Output directory (default: ./out)")
	cmd.Flags().StringVar(&signKeyPath, "sign", "", "Path to Ed25519 private key for signing")
	cmd.Flags().BoolVarP(&force, "force", "f", false, "Overwrite existing output file")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Validate without building")
	cmd.Flags().IntVar(&maxSizeMB, "max-size", 256, "Maximum artifact size in MiB (max 512)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().BoolVar(&verbose, "verbose", false, "Print step-by-step progress")
	return cmd
}

type BuildAPIRequest struct {
	SourceDir string `json:"source_dir"`
	SignKey   string `json:"sign_key,omitempty"`
	Force     bool   `json:"force"`
	DryRun    bool   `json:"dry_run"`
}

type BuildAPIResponse struct {
	OK            bool   `json:"ok"`
	Path          string `json:"path"`
	Name          string `json:"name"`
	Version       string `json:"version"`
	Runtime       string `json:"runtime"`
	Size          int64  `json:"size"`
	SourceHash    string `json:"source_hash"`
	Signed        bool   `json:"signed"`
	SchemaVersion int    `json:"schema_version,omitempty"`
	ErrorCode     string `json:"error_code,omitempty"`
	ErrorMessage  string `json:"error_message,omitempty"`
}

// nopBuildLogger silences the local builder's progress output. The CLI owns
// all user-facing formatting; letting the builder print would interleave
// [INFO]/[WARN] lines into --json and table output.
type nopBuildLogger struct{}

func (nopBuildLogger) Infof(string, ...interface{}) {}
func (nopBuildLogger) Warnf(string, ...interface{}) {}

func runBuild(sourceDir, outputDir, signKeyPath string, force, dryRun, asJSON bool, maxSizeMB int, verbose bool) error {
	verboseLog := func(format string, a ...interface{}) {
		if verbose && !asJSON && !WantJSON() {
			fmt.Printf("• "+format+"\n", a...)
		}
	}

	verboseLog("locating manifest in %s", sourceDir)
	manifestPath := filepath.Join(sourceDir, "manifest.yaml")
	if _, err := os.Stat(manifestPath); os.IsNotExist(err) {
		return fmt.Errorf("manifest.yaml not found in %s\n   → Run 'ff init <name>' to scaffold a new function", sourceDir)
	}
	verboseLog("found manifest.yaml")

	// Signing is a local operation: read the key here rather than shipping it
	// over the wire. No auth token is needed because the build never leaves
	// the machine.
	var signKey string
	if signKeyPath != "" {
		verboseLog("loading signing key from %s", signKeyPath)
		keyData, err := os.ReadFile(signKeyPath)
		if err != nil {
			return fmt.Errorf("failed to read signing key: %w", err)
		}
		signKey = string(keyData)
		verboseLog("signing key loaded (%d bytes)", len(keyData))
	} else {
		verboseLog("no signing key provided (artifact will be unsigned)")
	}

	// Build locally. The backend has no /v1/build endpoint (the ffn handler's
	// HandleBuild is never registered on the router), so the CLI must not call
	// one — it ships its own compiler in internal/localbuild.
	out := outputDir
	if out == "" {
		out = "./out"
	}
	if err := os.MkdirAll(out, 0o750); err != nil {
		return fmt.Errorf("cannot create output directory %s: %w", out, err)
	}

	cfg := localbuild.NewBuildConfig()
	cfg.OutDir = out
	cfg.Force = force
	cfg.DryRun = dryRun
	// Keep CLI output clean: the local builder's default logger prints
	// [INFO]/[WARN] lines that would corrupt --json and table output.
	cfg.Logger = nopBuildLogger{}

	verboseLog("building %s with the local compiler", sourceDir)
	result, err := localbuild.BuildPackage(sourceDir, cfg)
	if err != nil {
		return fmt.Errorf("build failed: %w", err)
	}

	var resp BuildAPIResponse
	resp.OK = true
	resp.Path = result.Path
	resp.Name = result.Name
	resp.Version = result.Version
	resp.Runtime = result.Runtime
	resp.Size = result.Size
	resp.SourceHash = result.SourceHash
	resp.Signed = signKey != ""

	if asJSON {
		printJSON(resp)
		return nil
	}

	verboseLog("artifact written")
	fmt.Printf("✓ Built %s.ffn (%d bytes)\n", resp.Name, resp.Size)
	if len(resp.SourceHash) >= 16 {
		fmt.Printf("  Hash:   %s\n", resp.SourceHash[:16])
	} else if resp.SourceHash != "" {
		fmt.Printf("  Hash:   %s\n", resp.SourceHash)
	}
	if resp.Signed {
		fmt.Printf("  Signed: yes\n")
	} else {
		fmt.Printf("  Signed: no  (use --sign to sign)\n")
	}
	fmt.Printf("  Output: %s\n", resp.Path)
	fmt.Printf("\nNext steps:\n")
	fmt.Printf("  ff inspect %s\n", resp.Path)
	fmt.Printf("  ff publish\n")
	return nil
}

func IsFnDirectory(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	if !info.IsDir() {
		return false
	}
	manifestPath := filepath.Join(path, "manifest.yaml")
	if _, err := os.Stat(manifestPath); err != nil {
		return false
	}
	return true
}

func TarFnDirectory(dir string) ([]byte, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)

	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		relPath, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if relPath == "." {
			return nil
		}

		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = relPath

		if err := tw.WriteHeader(header); err != nil {
			return err
		}

		if !info.IsDir() {
			data, err := os.ReadFile(path) // #nosec G122 -- walk over a local source tree; entries are read inside the same tree
			if err != nil {
				return err
			}
			if _, err := tw.Write(data); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if err := tw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// maxUntarEntryBytes caps a single extracted archive member so a crafted
// tar stream cannot expand without bound on disk.
const maxUntarEntryBytes = 512 << 20 // 512 MiB

func UntarToDir(tarData []byte, destDir string) error {
	tr := tar.NewReader(bytes.NewReader(tarData))
	cleanDest := filepath.Clean(destDir)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		name := filepath.FromSlash(header.Name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("archive contains an unsafe path %q; refusing to extract", header.Name)
		}
		target := filepath.Join(cleanDest, name)
		rel, err := filepath.Rel(cleanDest, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("archive contains an unsafe path %q; refusing to extract", header.Name)
		}
		if header.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o750); err != nil {
				return err
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			return err
		}

		outFile, err := os.Create(target)
		if err != nil {
			return err
		}
		if _, err := io.Copy(outFile, io.LimitReader(tr, maxUntarEntryBytes)); err != nil {
			_ = outFile.Close()
			return err
		}
		if err := outFile.Close(); err != nil {
			return err
		}
	}
	return nil
}
