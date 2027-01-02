package bundler

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/functionfly/ff-cli/internal/childenv"
)

// compileWATToWasm compiles WebAssembly Text format to WebAssembly binary using wat2wasm
func compileWATToWasm(watContent string) ([]byte, error) {
	return compileWATToWasmWithOptions(watContent, false)
}

// compileWATToWasmRelocatable compiles WAT to WASM as a relocatable object file
// This is needed for linking multiple WASM modules together with wasm-ld
func compileWATToWasmRelocatable(watContent string) ([]byte, error) {
	return compileWATToWasmWithOptions(watContent, true)
}

// compileWATToWasmWithOptions compiles WAT to WASM with optional relocatable flag
func compileWATToWasmWithOptions(watContent string, relocatable bool) ([]byte, error) {
	// Create a private directory for the input/output pair. A predictable
	// name in the shared temp directory can be pre-created by another user.
	tempDir, err := os.MkdirTemp("", "ff-wat-*")
	if err != nil {
		return nil, fmt.Errorf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)
	watFile := filepath.Join(tempDir, "input.wat")
	wasmFile := filepath.Join(tempDir, "output.wasm")

	// Write WAT content to temp file
	if err := os.WriteFile(watFile, []byte(watContent), 0600); err != nil {
		return nil, fmt.Errorf("failed to write WAT file: %v", err)
	}

	// Build wat2wasm command
	args := []string{watFile, "-o", wasmFile}
	if relocatable {
		args = append(args, "-r") // Relocatable output for linking
	}

	// Compile WAT to WASM using wat2wasm
	cmd := exec.CommandContext(context.Background(), "wat2wasm", args...)
	cmd.Env = childenv.Env()
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("wat2wasm compilation failed: %v\nOutput: %s", err, string(output))
	}

	// Read compiled WASM bytes
	wasmBytes, err := os.ReadFile(wasmFile)
	if err != nil {
		return nil, fmt.Errorf("failed to read compiled WASM file: %v", err)
	}

	return wasmBytes, nil
}
