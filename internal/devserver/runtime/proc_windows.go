//go:build windows

package runtime

import (
	"os"
	"os/exec"
)

// setProcessGroup is a no-op on Windows: there are no POSIX process groups.
func setProcessGroup(cmd *exec.Cmd) {}

// killProcessTree terminates the child process.
func killProcessTree(p *os.Process) {
	if p == nil {
		return
	}
	_ = p.Kill()
}

// isSignalKillExit: Windows has no POSIX signal exit codes; a killed process
// reports exit code 1 instead.
func isSignalKillExit(code int) bool { return false }
