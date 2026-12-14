package runtime

import (
	"fmt"
	"io"

	"github.com/functionfly/ff-cli/internal/localbuild/manifest"
)

type Request struct {
	FunctionID string
	Code       []byte
	Input      io.Reader
	MemoryMB   int
	TimeoutMs  int
	Secrets    map[string]string
	Runtime    string
}

type Response struct {
	Output []byte
	Error  string
}

type Executor interface {
	Execute(req *Request) (*Response, error)
	Name() string
}

type Dispatcher struct {
	executors map[string]Executor
}

func NewDispatcher() *Dispatcher {
	return &Dispatcher{
		executors: make(map[string]Executor),
	}
}

func (d *Dispatcher) Register(name string, executor Executor) {
	d.executors[name] = executor
}

func (d *Dispatcher) Execute(fn *manifest.FnManifest, code []byte, input io.Reader, secrets map[string]string) (*Response, error) {
	executor, ok := d.executors[fn.Runtime]
	if !ok {
		return nil, fmt.Errorf("no executor registered for runtime %q", fn.Runtime)
	}

	req := &Request{
		FunctionID: fn.Name,
		Code:       code,
		Input:      input,
		MemoryMB:   256,
		TimeoutMs:  30000,
		Secrets:    secrets,
		Runtime:    fn.Runtime,
	}

	if fn.MemoryMB != nil {
		req.MemoryMB = *fn.MemoryMB
	}
	if fn.TimeoutMS != nil {
		req.TimeoutMs = *fn.TimeoutMS
	}

	return executor.Execute(req)
}

func (d *Dispatcher) ListRuntimes() []string {
	runtimes := make([]string, 0, len(d.executors))
	for name := range d.executors {
		runtimes = append(runtimes, name)
	}
	return runtimes
}
