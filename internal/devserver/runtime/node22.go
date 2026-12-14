package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Node22Executor struct {
	mu         sync.Mutex
	nodeBin    string
	tsxBin     string
	workingDir string
}

func NewNode22Executor() (*Node22Executor, error) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		return nil, &ExecutorError{
			Code:    "node_not_found",
			Message: "Node.js not found in PATH",
			Fix:     "Install Node.js 22: nvm install 22 or brew install node@22",
		}
	}

	tsxBin, _ := exec.LookPath("tsx")

	workingDir := os.Getenv("FF_DEV_WORKDIR")
	if workingDir == "" {
		workingDir = "/tmp/ff-dev"
	}

	return &Node22Executor{
		nodeBin:    nodeBin,
		tsxBin:     tsxBin,
		workingDir: workingDir,
	}, nil
}

func (e *Node22Executor) Name() string {
	return "node22-typescript"
}

func (e *Node22Executor) Execute(req *Request) (*Response, error) {
	if e.tsxBin == "" {
		return nil, &ExecutorError{
			Code:    "tsx_not_found",
			Message: "tsx not found in PATH",
			Fix:     "Install tsx: npm install -g tsx",
		}
	}

	e.mu.Lock()
	handlerPath, err := e.writeHandler(req.Code)
	e.mu.Unlock()
	if err != nil {
		return nil, err
	}
	defer os.Remove(handlerPath)

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(req.TimeoutMs)*time.Millisecond)
	defer cancel()

	cmd := exec.CommandContext(ctx, e.tsxBin, handlerPath)

	cmd.Env = []string{
		"NODE_ENV=development",
		"PATH=/usr/bin:/bin",
	}

	secretNames := make([]string, 0, len(req.Secrets))
	for name, value := range req.Secrets {
		if name == "" || !isValidEnvVarName(name) {
			continue
		}
		cmd.Env = append(cmd.Env, name+"="+value)
		secretNames = append(secretNames, name)
	}

	cmd.Dir = e.workingDir

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
		Pgid:    0,
	}

	if err := cmd.Start(); err != nil {
		return nil, &ExecutorError{
			Code:    "start_failed",
			Message: "failed to start tsx subprocess",
			Cause:   err,
		}
	}

	inputData, _ := io.ReadAll(req.Input)
	if len(inputData) == 0 {
		inputData = []byte("{}")
	}

	if _, err := stdin.Write(inputData); err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return nil, fmt.Errorf("write stdin: %w", err)
	}
	stdin.Close()

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	select {
	case err := <-done:
		outBytes := stdout.Bytes()
		errBytes := stderr.Bytes()

		if len(outBytes) > 1024*1024 {
			outBytes = outBytes[:1024*1024]
		}
		if len(errBytes) > 1024*1024 {
			errBytes = errBytes[:1024*1024]
		}

		var output json.RawMessage
		parsed := false
		if len(outBytes) > 0 {
			if idx := bytes.IndexByte(outBytes, '\n'); idx >= 0 {
				jsonLine := bytes.TrimSpace(outBytes[:idx])
				if json.Valid(jsonLine) {
					output = jsonLine
					parsed = true
				}
			} else if json.Valid(outBytes) {
				output = outBytes
				parsed = true
			}
		}

		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				switch exitErr.ExitCode() {
				case -int(syscall.SIGKILL), -int(syscall.SIGXCPU):
					return nil, &ExecutorError{Code: "timeout", Message: "execution timeout"}
				case 137:
					return nil, &ExecutorError{Code: "oom", Message: "killed (likely OOM)"}
				}
				handlerErr := strings.TrimSpace(string(errBytes))
				if handlerErr == "" {
					handlerErr = err.Error()
				}
				return nil, &ExecutorError{Code: "handler_exception", Message: handlerErr}
			}
			return nil, &ExecutorError{Code: "sandbox_failure", Message: err.Error()}
		}

		if !parsed {
			return &Response{Output: []byte(`null`)}, nil
		}
		return &Response{Output: output}, nil

	case <-time.After(time.Duration(req.TimeoutMs) * time.Millisecond):
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		return nil, &ExecutorError{Code: "timeout", Message: "execution timeout"}

	case <-ctx.Done():
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		return nil, &ExecutorError{Code: "cancelled", Message: ctx.Err().Error()}
	}
}

func (e *Node22Executor) writeHandler(code []byte) (string, error) {
	f, err := os.CreateTemp(e.workingDir, "handler-*.ts")
	if err != nil {
		return "", err
	}
	defer f.Close()

	if _, err := f.Write(code); err != nil {
		os.Remove(f.Name())
		return "", err
	}

	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return "", err
	}

	if err := os.Chmod(f.Name(), 0600); err != nil {
		os.Remove(f.Name())
		return "", err
	}

	return f.Name(), nil
}
