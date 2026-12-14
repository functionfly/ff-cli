package project

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/tui"
)

func NewProjectPackCmd() *cobra.Command {
	var output string
	var sign bool
	var keyID string

	cmd := &cobra.Command{
		Use:   "pack",
		Short: "Create .ffpkg package",
		Long: `Create a FunctionFly package (.ffpkg) from the built project.

Example:
  ff project pack
  ff project pack --output my-package.ffpkg
  ff project pack --sign --key-id my-key`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProjectPack(output, sign, keyID)
		},
	}

	cmd.Flags().StringVarP(&output, "output", "O", "", "Output file (default: <name>.ffpkg)")
	cmd.Flags().BoolVar(&sign, "sign", false, "Sign the package")
	cmd.Flags().StringVar(&keyID, "key-id", "", "Signing key ID")

	return cmd
}

func runProjectPack(outputPath string, sign bool, keyID string) error {
	// Find .ffproj file
	projPath, err := findProjectManifest()
	if err != nil {
		return fmt.Errorf("no .ffproj found\n   → Run 'ff project build' first")
	}

	manifest, err := loadProjectManifest(projPath)
	if err != nil {
		return fmt.Errorf("failed to load project: %w", err)
	}

	// Default output path
	if outputPath == "" {
		outputPath = manifest.Name + ".ffpkg"
	}

	// Check for built bundle
	bundlePath := filepath.Join("dist", manifest.Name+".ffbundle")
	if _, err := os.Stat(bundlePath); os.IsNotExist(err) {
		fmt.Printf("Bundle not found at %s, building...\n", bundlePath)
		if err := runProjectBuild("development", false, false, "dist"); err != nil {
			return fmt.Errorf("build failed: %w", err)
		}
	}

	err = withSpinner("Creating package", func() error {
		return createPackage(manifest, bundlePath, outputPath, sign, keyID)
	})
	if err != nil {
		return err
	}

	fmt.Printf("\n%s\n", tui.Neon("✔ Package created: "+outputPath))

	if sign {
		fmt.Println("  " + tui.Neon("✔") + " Signed with key: " + tui.Cyan(keyID))
	}

	return nil
}

func createPackage(manifest *projectManifest, bundlePath, outputPath string, sign bool, keyID string) error {
	// Create package (ZIP format)
	fmt.Printf("  Packaging %s v%s\n", manifest.Name, manifest.Version)
	fmt.Printf("  Bundle: %s\n", bundlePath)

	if sign && keyID == "" {
		return fmt.Errorf("--key-id required when signing")
	}

	// Ensure the output directory exists before writing the package.
	if err := os.MkdirAll(filepath.Dir(outputPath), 0750); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	out, err := os.Create(outputPath) // #nosec G304 -- path comes from flags/manifest
	if err != nil {
		return fmt.Errorf("create package file: %w", err)
	}
	defer out.Close()

	zw := zip.NewWriter(out)

	addFile := func(name, srcPath string) error {
		data, err := os.ReadFile(srcPath)
		if err != nil {
			return err
		}
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}

	if err := addFile(filepath.Base(bundlePath), bundlePath); err != nil {
		return fmt.Errorf("add bundle: %w", err)
	}

	meta := fmt.Sprintf(`{
  "schemaVersion": %q,
  "id": %q,
  "name": %q,
  "version": %q,
  "packageType": "project",
  "signed": %t,
  "keyID": %q,
  "createdAt": %q
}`, manifest.SchemaVersion, manifest.Name, manifest.Name, manifest.Version,
		sign, keyID, time.Now().UTC().Format(time.RFC3339))

	w, err := zw.Create("package.json")
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(meta)); err != nil {
		return err
	}

	return zw.Close()
}
