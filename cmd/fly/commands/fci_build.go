package commands

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/childenv"
)

func NewFCIBuildCmd() *cobra.Command {
	var (
		output string
		entry  string
		noTS   bool
	)
	cmd := &cobra.Command{
		Use:   "build",
		Short: "Compile TypeScript sources to a .fci artifact",
		Long: `Compile the implant's TypeScript sources into a single .fci artifact
and place it at dist/<slug>.fci (configurable with --output).

The artifact is a 4-byte big-endian length prefix + JSON manifest header
followed by the JS payload, so ` + "`ff fci sign`" + ` and ` + "`ff fci publish`" + ` can
recover both pieces.`,
		Example: `  ff fci build
  ff fci build --output dist/custom.fci
  ff fci build --no-ts         # skip tsc, bundle dist-bundle/implant.js`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runFCIBuild(output, entry, noTS)
		},
	}
	cmd.Flags().StringVarP(&output, "output", "O", "", "Output path (defaults to dist/<slug>.fci)")
	cmd.Flags().StringVar(&entry, "entry", "runtime/bootstrap.ts", "Entry file to compile")
	cmd.Flags().BoolVar(&noTS, "no-ts", false, "Skip TypeScript compilation")
	return cmd
}

func runFCIBuild(outputPath, entry string, skipTS bool) error {
	slug := defaultArtifactSlug()
	if outputPath == "" {
		outputPath = filepath.Join("dist", slug+".fci")
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0750); err != nil {
		return fmt.Errorf("create dist: %w", err)
	}

	manifestBytes, err := os.ReadFile("implant.yaml")
	if err != nil {
		return fmt.Errorf("read implant.yaml: %w — run `ff fci init` first", err)
	}

	m, err := loadFCIManifest(".")
	if err != nil {
		return fmt.Errorf("parse implant.yaml: %w", err)
	}

	runtime := "node22-typescript"
	if rt, ok := m.Entrypoint["runtime"].(string); ok {
		runtime = rt
	}
	entryFile := entry
	if ef, ok := m.Entrypoint["file"].(string); ok && entry == "runtime/bootstrap.ts" {
		entryFile = ef
	}

	var payload []byte
	var actualSize int

	switch {
	case strings.HasPrefix(runtime, "python") || runtime == "python-light":
		payload, actualSize, err = bundlePythonImplant(entryFile)
	case runtime == "node22-typescript", runtime == "typescript-wasm", runtime == "":
		payload, err = compileOrSkipTS(skipTS, entry)
		actualSize = len(payload)
	default:
		return fmt.Errorf("unsupported runtime: %s — supported runtimes: node22-typescript, python3.12, python-light", runtime)
	}
	if err != nil {
		return err
	}

	sha := sha256.Sum256(payload)
	hash := hex.EncodeToString(sha[:])

	manifest := map[string]any{
		"yaml":    string(manifestBytes),
		"slug":    slug,
		"sha256":  hash,
		"size":    actualSize,
		"runtime": runtime,
	}
	canonical, err := json.Marshal(manifest)
	if err != nil {
		return fmt.Errorf("encode manifest: %w", err)
	}

	out, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("create artifact: %w", err)
	}
	defer out.Close()

	lenBuf := []byte{
		byte((len(canonical) >> 24) & 0xff),
		byte((len(canonical) >> 16) & 0xff),
		byte((len(canonical) >> 8) & 0xff),
		byte(len(canonical) & 0xff),
	}
	if _, err := out.Write(lenBuf); err != nil {
		return err
	}
	if _, err := out.Write(canonical); err != nil {
		return err
	}
	if _, err := out.Write(payload); err != nil {
		return err
	}

	fmt.Printf("✅ Built %s (%d bytes)\n", outputPath, len(payload)+4+len(canonical))
	fmt.Printf("   sha256: %s\n", hash)
	fmt.Printf("   runtime: %s\n", runtime)
	return nil
}

func compileOrSkipTS(skipTS bool, entry string) ([]byte, error) {
	bundleDir := "dist-bundle"
	if err := os.MkdirAll(bundleDir, 0750); err != nil {
		return nil, fmt.Errorf("mkdir %s: %w", bundleDir, err)
	}

	if !skipTS {
		if _, err := exec.LookPath("tsc"); err != nil {
			return nil, fmt.Errorf("`tsc` not on PATH — install with `bun add -d typescript` or pass --no-ts")
		}
		tsc := exec.CommandContext(context.Background(), "tsc", "--outDir", "dist-tsc", "--target", "ES2022", "--module", "ESNext", "--moduleResolution", "Bundler")
		tsc.Env = childenv.Env()
		tsc.Stdout = os.Stdout
		tsc.Stderr = os.Stderr
		if err := tsc.Run(); err != nil {
			return nil, fmt.Errorf("tsc failed: %w", err)
		}
	}

	jsEntry := filepath.Join(bundleDir, "implant.js")
	if err := copyBundleFile(filepath.Join("dist-tsc", toJS(entry)), jsEntry); err != nil {
		return nil, fmt.Errorf("copy entry to bundle dir: %w — did tsc produce output?", err)
	}

	payload, err := os.ReadFile(jsEntry)
	if err != nil {
		return nil, fmt.Errorf("read bundle: %w", err)
	}
	return payload, nil
}

func toJS(tsPath string) string {
	ext := filepath.Ext(tsPath)
	if ext == ".ts" {
		return tsPath[:len(tsPath)-len(ext)] + ".js"
	}
	return tsPath
}

func copyBundleFile(src, dst string) error {
	in, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, in, 0600)
}

func bundlePythonImplant(entryFile string) ([]byte, int, error) {
	bundleDir := "dist-bundle"
	if err := os.MkdirAll(bundleDir, 0750); err != nil {
		return nil, 0, fmt.Errorf("mkdir %s: %w", bundleDir, err)
	}

	if _, err := exec.LookPath("python3"); err != nil {
		if _, err := exec.LookPath("python"); err != nil {
			return nil, 0, fmt.Errorf("`python3` not on PATH — Python runtime required for this implant")
		}
	}

	walker := func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(".", path)
		if err != nil {
			return err
		}
		if rel == "." || rel == "implant.yaml" || rel == "requirements.txt" {
			return nil
		}
		if info.IsDir() {
			return nil
		}
		ext := filepath.Ext(path)
		if ext == ".py" || ext == ".txt" || ext == ".json" || ext == ".md" || ext == "" {
			dst := filepath.Join(bundleDir, rel)
			if err := os.MkdirAll(filepath.Dir(dst), 0750); err != nil {
				return err
			}
			if err := copyBundleFile(path, dst); err != nil {
				return err
			}
		}
		return nil
	}

	if err := filepath.Walk(".", walker); err != nil {
		return nil, 0, fmt.Errorf("walk implant sources: %w", err)
	}

	var buf bytes.Buffer
	zipWriter := zip.NewWriter(&buf)
	defer zipWriter.Close()

	zipWalker := func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(bundleDir, path)
		if err != nil {
			return err
		}
		if info.IsDir() || rel == "." {
			return nil
		}
		file, err := os.Open(path) // #nosec G122 -- walk over the local bundle directory; entries are read inside the same tree
		if err != nil {
			return err
		}
		defer file.Close()
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = rel
		hdr.Method = zip.Deflate
		w, err := zipWriter.CreateHeader(hdr)
		if err != nil {
			return err
		}
		_, err = io.Copy(w, file)
		return err
	}

	if err := filepath.Walk(bundleDir, zipWalker); err != nil {
		return nil, 0, fmt.Errorf("create zip: %w", err)
	}

	payload := buf.Bytes()
	return payload, len(payload), nil
}
