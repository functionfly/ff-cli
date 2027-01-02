/*
Copyright © 2026 FunctionFly
*/
package commands

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/childenv"
	"github.com/functionfly/ff-cli/internal/tui"
)

var (
	compileGoInput   string
	compileGoOutput  string
	compileGoName    string
	compileGoTrim    bool
	compileGoLdflags string
)

// newCompileGoCmd creates the `ff compile go` subcommand.
func newCompileGoCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "go",
		Short: "Compile a Go function to a static .ffbin binary",
		Long: `Compile a Go function source tree to a single static binary (.ffbin).

This wraps 'go build -trimpath -ldflags="-s -w"' and writes the output to
dist/<name>.ffbin (or wherever --output points). The compiler is invoked
from the project root so any go.mod there governs dependencies.

Examples:
  # Auto-detect: if main.go lives in the current dir, this just works.
  ff compile go --name my-fn

  # Point at an explicit entry-point source.
  ff compile go --input ./cmd/server --name my-fn

  # Pick your own output directory.
  ff compile go --output ./build --name my-fn`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCompileGo(cmd)
		},
	}
	cmd.Flags().StringVarP(&compileGoInput, "input", "i", "", "Input package directory containing main.go (defaults to . if main.go is present)")
	cmd.Flags().StringVar(&compileGoOutput, "output", "./dist", "Output directory for the compiled binary")
	cmd.Flags().StringVar(&compileGoName, "name", "", "Function name (defaults to the manifest's name, or the directory name)")
	cmd.Flags().BoolVar(&compileGoTrim, "trimpath", true, "Pass -trimpath to strip local filesystem paths from the binary")
	cmd.Flags().StringVar(&compileGoLdflags, "ldflags", "-s -w", "ldflags passed to 'go build'")
	// No local --verbose flag: we read VerboseMode (the persistent -v
	// flag) directly so the user sees one consistent verbose mode
	// across the whole CLI.
	return cmd
}

// detectGoEntryPoint returns the directory to use as the build target
// and the function name derived from it. It looks for a go.mod in the
// current working directory; if one is found and a main.go or any *.go
// file is present, the cwd itself is used. Otherwise it falls back to
// the --input directory.
func detectGoEntryPoint(input string) (dir, name string, err error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", "", err
	}
	// Prefer the project root if it has a go.mod and any .go file.
	if hasGoMod(wd) && hasAnyGoFile(wd) {
		return wd, filepath.Base(wd), nil
	}
	// Fall back to --input.
	if input == "" {
		// Nothing supplied — see if the cwd at least has a .go file.
		if hasAnyGoFile(wd) {
			return wd, filepath.Base(wd), nil
		}
		return "", "", fmt.Errorf("no Go source files found in %s; pass --input or 'cd' to a directory containing main.go", wd)
	}
	abs, err := filepath.Abs(input)
	if err != nil {
		return "", "", err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return "", "", fmt.Errorf("input path not accessible: %w", err)
	}
	if !fi.IsDir() {
		abs = filepath.Dir(abs)
	}
	if !hasAnyGoFile(abs) {
		return "", "", fmt.Errorf("no Go source files in %s", abs)
	}
	return abs, filepath.Base(abs), nil
}

func hasGoMod(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "go.mod"))
	return err == nil
}

func hasAnyGoFile(dir string) bool {
	matches, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return false
	}
	return len(matches) > 0
}

func runCompileGo(cmd *cobra.Command) error {
	dir, defaultName, err := detectGoEntryPoint(compileGoInput)
	if err != nil {
		return err
	}

	name := compileGoName
	if name == "" {
		// Prefer manifest name if present.
		if m, err := LoadManifest(dir); err == nil && m.Name != "" {
			name = m.Name
		} else {
			name = defaultName
		}
	}
	if name == "" {
		return fmt.Errorf("could not determine function name; pass --name")
	}

	if err := os.MkdirAll(compileGoOutput, 0o755); err != nil {
		return fmt.Errorf("failed to create output dir: %w", err)
	}
	absOutput, err := filepath.Abs(compileGoOutput)
	if err != nil {
		return fmt.Errorf("failed to resolve output path: %w", err)
	}

	binaryPath := filepath.Join(absOutput, name+".ffbin")
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("failed to resolve input dir: %w", err)
	}

	args := []string{"build"}
	if compileGoTrim {
		args = append(args, "-trimpath")
	}
	if compileGoLdflags != "" {
		args = append(args, "-ldflags="+compileGoLdflags)
	}
	args = append(args, "-o", binaryPath, ".")

	if !WantJSON() {
		fmt.Printf("Compiling Go function: %s\n", absDir)
		fmt.Printf("  Output:   %s\n", binaryPath)
		fmt.Printf("  Flags:    %s\n", strings.Join(args, " "))
		fmt.Println()
	}

	execCmd := exec.CommandContext(context.Background(), "go", args...)
	execCmd.Dir = absDir
	execCmd.Env = childenv.Env("GOFLAGS=", "CGO_ENABLED=0")
	if VerboseMode {
		execCmd.Stdout = os.Stdout
		execCmd.Stderr = os.Stderr
	} else {
		var stdout, stderr bytes.Buffer
		execCmd.Stdout = &stdout
		execCmd.Stderr = &stderr
		if err := execCmd.Run(); err != nil {
			fmt.Fprintln(os.Stderr, stderr.String())
			return fmt.Errorf("go build failed: %w", err)
		}
		if stdout.Len() > 0 && !WantJSON() {
			fmt.Print(stdout.String())
		}
		return nil
	}
	if err := execCmd.Run(); err != nil {
		return fmt.Errorf("go build failed: %w", err)
	}

	if !WantJSON() {
		fmt.Println(tui.Neon(tui.GlyphOK+" Compilation successful → ") + tui.Cyan(binaryPath))
		fmt.Printf("   Binary: %s\n", binaryPath)
		fmt.Printf("\nTo deploy:\n   ff deploy --binary %s\n", binaryPath)
	}
	return nil
}
