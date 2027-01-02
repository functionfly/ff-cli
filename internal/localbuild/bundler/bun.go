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

type BunBundler struct {
	bunPath string
}

func NewBunBundler() (*BunBundler, error) {
	path, err := exec.LookPath("bun")
	if err != nil {
		return nil, &Error{
			Code:    "bun_not_found",
			Message: "bun not found in PATH",
			Fix:     "Install bun: curl -fsSL https://bun.sh/install | bash",
		}
	}
	return &BunBundler{bunPath: path}, nil
}

func (b *BunBundler) Build(ctx context.Context, srcDir, entryFile string) ([]byte, error) {
	if os.Getenv("FF_OFFLINE_MODE") == "1" {
		return nil, &Error{
			Code:    "offline_mode",
			Message: "offline mode requires pre-bundled output",
			Fix:     "Disable FF_OFFLINE_MODE or pre-bundle your code",
		}
	}

	output := &bytes.Buffer{}
	cmd := exec.CommandContext(ctx, b.bunPath, "build",
		filepath.Join(srcDir, entryFile),
		"--bundle",
		"--target=browser",
		"--format=esm",
		"--outfile=/dev/stdout")
	cmd.Env = childenv.Env()
	cmd.Stdout = output
	cmd.Stderr = &bytes.Buffer{}

	if err := cmd.Run(); err != nil {
		return nil, &Error{
			Code:    "bun_build_failed",
			Message: fmt.Sprintf("bun build failed for %s", entryFile),
			Cause:   err,
			Fix:     "Check your code for syntax errors",
		}
	}

	return output.Bytes(), nil
}

func (b *BunBundler) Validate(source []byte) error {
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
