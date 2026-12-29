//go:build !windows

package runtime

import (
	"os"
	"os/exec"
	"syscall"
)

// setProcessGroup puts the child in its own process group so a timeout can
// kill the whole tree (bun/deno spawn worker processes).
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killProcessTree kills the child and everything in its process group.
func killProcessTree(p *os.Process) {
	if p == nil {
		return
	}
	_ = syscall.Kill(-p.Pid, syscall.SIGKILL)
	_ = p.Kill()
}

// isSignalKillExit reports whether the exit code represents death by SIGKILL
// or SIGXCPU (negative on Unix).
func isSignalKillExit(code int) bool {
	return code == -int(syscall.SIGKILL) || code == -int(syscall.SIGXCPU)
}
