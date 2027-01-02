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

type TSXBundler struct {
	tsxPath string
}

func NewTSXBundler() (*TSXBundler, error) {
	path, err := exec.LookPath("tsx")
	if err != nil {
		return nil, &Error{
			Code:    "tsx_not_found",
			Message: "tsx not found in PATH",
			Fix:     "Install tsx: npm install -g tsx or brew install tsx",
		}
	}
	return &TSXBundler{tsxPath: path}, nil
}

func (b *TSXBundler) Build(ctx context.Context, srcDir, entryFile string) ([]byte, error) {
	if os.Getenv("FF_OFFLINE_MODE") == "1" {
		return b.buildFromCache(srcDir, entryFile)
	}

	output := &bytes.Buffer{}
	cmd := exec.CommandContext(ctx, b.tsxPath, "build", "--bundle", "--platform=browser",
		"--format=esm", "--outfile=/dev/stdout", filepath.Join(srcDir, entryFile))
	cmd.Env = childenv.Env()
	cmd.Stdout = output
	cmd.Stderr = &bytes.Buffer{}

	if err := cmd.Run(); err != nil {
		return nil, &Error{
			Code:    "tsx_build_failed",
			Message: fmt.Sprintf("tsx build failed for %s", entryFile),
			Cause:   err,
			Fix:     "Check your TypeScript code for syntax errors",
		}
	}

	return output.Bytes(), nil
}

func (b *TSXBundler) buildFromCache(srcDir, entryFile string) ([]byte, error) {
	return nil, &Error{
		Code:    "offline_mode",
		Message: "offline mode requires pre-bundled output",
		Fix:     "Disable FF_OFFLINE_MODE or pre-bundle your code",
	}
}

func (b *TSXBundler) Validate(source []byte) error {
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
