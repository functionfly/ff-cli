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
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

type PythonExecutor struct {
	mu          sync.Mutex
	pythonBin   string
	workingDir  string
	memoryLimit int
	timeoutMs   int
}

func NewPythonExecutor() (*PythonExecutor, error) {
	pythonBin, err := exec.LookPath("python3.12")
	if err != nil {
		pythonBin, err = exec.LookPath("python3")
		if err != nil {
			return nil, &ExecutorError{
				Code:    "python_not_found",
				Message: "Python 3.12 not found in PATH",
				Fix:     "Install Python 3.12: brew install python@3.12 or apt install python3.12",
			}
		}
	}

	workingDir := os.Getenv("FF_DEV_WORKDIR")
	if workingDir == "" {
		workingDir = "/tmp/ff-dev"
	}

	if err := os.MkdirAll(workingDir, 0700); err != nil {
		return nil, fmt.Errorf("create working dir: %w", err)
	}

	return &PythonExecutor{
		pythonBin:   pythonBin,
		workingDir:  workingDir,
		memoryLimit: 256,
		timeoutMs:   30000,
	}, nil
}

func (e *PythonExecutor) Name() string {
	return "python-light"
}

func (e *PythonExecutor) Execute(req *Request) (*Response, error) {
	e.mu.Lock()

	handlerPath, err := e.writeHandler(req.Code)
	e.mu.Unlock()
	if err != nil {
		return nil, err
	}
	defer os.Remove(handlerPath)

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(req.TimeoutMs)*time.Millisecond)
	defer cancel()

	wrapper := e.buildWrapper(handlerPath)
	cmd := exec.CommandContext(ctx, e.pythonBin, "-I", "-S", "-c", wrapper)

	cmd.Env = []string{
		"PYTHONDONTWRITEBYTECODE=1",
		"PYTHONUNBUFFERED=1",
		"PYTHONHASHSEED=random",
		"PATH=/usr/bin:/bin",
		"HOME=/nonexistent",
		"USER=nobody",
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
			Message: "failed to start Python subprocess",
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

func (e *PythonExecutor) writeHandler(code []byte) (string, error) {
	f, err := os.CreateTemp(e.workingDir, "handler-*.py")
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

func (e *PythonExecutor) buildWrapper(handlerPath string) string {
	_, file := filepath.Split(handlerPath)
	modname := "ffhandler_" + strings.TrimSuffix(file, ".py")

	return fmt.Sprintf(`
import sys, json, asyncio, importlib.util, traceback

sys.path.insert(0, %q)
sys.setrecursionlimit(256)

try:
    spec = importlib.util.spec_from_file_location(%q, %q)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
except Exception as _e:
    sys.stderr.write("import error: " + repr(_e) + "\n")
    sys.exit(2)

def _emit(payload):
    sys.stdout.write(json.dumps(payload) + "\n")
    sys.stdout.flush()

try:
    _input = sys.stdin.read()
    if not _input.strip():
        _input = "{}"
    _event = json.loads(_input)
except Exception as _e:
    sys.stderr.write("invalid input JSON: " + repr(_e) + "\n")
    sys.exit(3)

try:
    handler = getattr(mod, "handler", None)
    if handler is None:
        sys.stderr.write("no handler() in handler module\n")
        sys.exit(4)
    if asyncio.iscoroutinefunction(handler):
        result = asyncio.run(handler(_event, None, None))
    else:
        result = handler(_event, None, None)
    _emit({"ok": True, "result": result})
except SystemExit:
    raise
except Exception as _e:
    tb = traceback.format_exc()
    sys.stderr.write(tb)
    _emit({"ok": False, "error": str(_e), "traceback": tb})
    sys.exit(0)
`, filepath.Dir(handlerPath), modname, handlerPath)
}

func isValidEnvVarName(name string) bool {
	if name == "" {
		return false
	}
	for i, c := range name {
		if c >= 'A' && c <= 'Z' {
			continue
		}
		if c >= 'a' && c <= 'z' {
			continue
		}
		if c == '_' {
			continue
		}
		if i > 0 && c >= '0' && c <= '9' {
			continue
		}
		return false
	}
	return true
}
