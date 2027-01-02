package bundler

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/functionfly/ff-cli/internal/childenv"
)

type ESBuildBundler struct {
	esbuildPath string
}

func NewESBuildBundler() (*ESBuildBundler, error) {
	path, err := exec.LookPath("esbuild")
	if err != nil {
		return nil, &Error{
			Code:    "esbuild_not_found",
			Message: "esbuild not found in PATH",
			Fix:     "Install esbuild: npm install -g esbuild or brew install esbuild",
		}
	}
	return &ESBuildBundler{esbuildPath: path}, nil
}

func (b *ESBuildBundler) Build(ctx context.Context, srcDir, entryFile string) ([]byte, error) {
	if os.Getenv("FF_OFFLINE_MODE") == "1" {
		return nil, &Error{
			Code:    "offline_mode",
			Message: "offline mode requires pre-bundled output",
			Fix:     "Disable FF_OFFLINE_MODE or pre-bundle your code",
		}
	}

	output := &bytes.Buffer{}
	cmd := exec.CommandContext(ctx, b.esbuildPath,
		filepath.Join(srcDir, entryFile),
		"--bundle",
		"--platform=browser",
		"--format=esm",
		"--outfile=/dev/stdout")
	cmd.Env = childenv.Env()
	cmd.Stdout = output
	cmd.Stderr = &bytes.Buffer{}

	if err := cmd.Run(); err != nil {
		return nil, &Error{
			Code:    "esbuild_failed",
			Message: fmt.Sprintf("esbuild failed for %s", entryFile),
			Cause:   err,
			Fix:     "Check your JavaScript code for syntax errors",
		}
	}

	return output.Bytes(), nil
}

func (b *ESBuildBundler) Validate(source []byte) error {
	if bytes.Contains(source, []byte("eval(")) {
		return &Error{
			Code:    "eval_detected",
			Message: "eval() is not allowed",
			Fix:     "Remove eval() calls from your code",
		}
	}
	if bytes.Contains(source, []byte("new Function")) {
		return &Error{
			Code:    "function_constructor_detected",
			Message: "new Function() is not allowed",
			Fix:     "Replace new Function() with direct function definitions",
		}
	}
	return nil
}
