package runtime

import (
	"errors"
	"strings"
	"testing"

	"github.com/functionfly/ff-cli/internal/localbuild/manifest"
)

type fakeExecutor struct {
	name     string
	response *Response
	err      error
	lastReq  *Request
}

func (f *fakeExecutor) Execute(req *Request) (*Response, error) {
	f.lastReq = req
	if f.err != nil {
		return nil, f.err
	}
	return f.response, nil
}

func (f *fakeExecutor) Name() string { return f.name }

func TestDispatcherUnknownRuntimeErrors(t *testing.T) {
	d := NewDispatcher()
	_, err := d.Execute(&manifest.FnManifest{Runtime: "cobol"}, nil, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "no executor registered") {
		t.Fatalf("want unknown-runtime error, got %v", err)
	}
}

func TestDispatcherRoutesAndCarriesLimits(t *testing.T) {
	mem := 512
	timeout := 1234
	fn := &manifest.FnManifest{Name: "slugify", Runtime: "python-light", MemoryMB: &mem, TimeoutMS: &timeout}

	fe := &fakeExecutor{name: "python-light", response: &Response{Output: []byte(`{"ok":true}`)}}
	d := NewDispatcher()
	d.Register("python-light", fe)

	resp, err := d.Execute(fn, []byte("code"), strings.NewReader(`{}`), map[string]string{"K": "V"})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if string(resp.Output) != `{"ok":true}` {
		t.Errorf("output = %q", resp.Output)
	}
	if fe.lastReq == nil {
		t.Fatal("executor never received a request")
	}
	if fe.lastReq.MemoryMB != 512 || fe.lastReq.TimeoutMs != 1234 {
		t.Errorf("manifest limits not applied: %+v", fe.lastReq)
	}
	if fe.lastReq.FunctionID != "slugify" || fe.lastReq.Runtime != "python-light" {
		t.Errorf("identity fields wrong: %+v", fe.lastReq)
	}
	if fe.lastReq.Secrets["K"] != "V" {
		t.Errorf("secrets not forwarded: %v", fe.lastReq.Secrets)
	}
}

func TestDispatcherDefaultsWhenManifestOmitsLimits(t *testing.T) {
	fe := &fakeExecutor{name: "x"}
	d := NewDispatcher()
	d.Register("x", fe)
	if _, err := d.Execute(&manifest.FnManifest{Runtime: "x"}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if fe.lastReq.MemoryMB != 256 || fe.lastReq.TimeoutMs != 30000 {
		t.Errorf("defaults wrong: memory=%d timeout=%d", fe.lastReq.MemoryMB, fe.lastReq.TimeoutMs)
	}
}

func TestDispatcherPropagatesExecutorError(t *testing.T) {
	sentinel := errors.New("interpreter crashed")
	fe := &fakeExecutor{name: "x", err: sentinel}
	d := NewDispatcher()
	d.Register("x", fe)
	if _, err := d.Execute(&manifest.FnManifest{Runtime: "x"}, nil, nil, nil); !errors.Is(err, sentinel) {
		t.Fatalf("error should propagate unwrapped, got %v", err)
	}
}

func TestListRuntimes(t *testing.T) {
	d := NewDispatcher()
	d.Register("a", &fakeExecutor{name: "a"})
	d.Register("b", &fakeExecutor{name: "b"})

	got := map[string]bool{}
	for _, name := range d.ListRuntimes() {
		got[name] = true
	}
	if len(got) != 2 || !got["a"] || !got["b"] {
		t.Errorf("ListRuntimes = %v", got)
	}

	if r := NewDispatcher().ListRuntimes(); len(r) != 0 {
		t.Errorf("fresh dispatcher should list none, got %v", r)
	}
}

func TestCheckAllReturnsEntriesWithNames(t *testing.T) {
	checks := CheckAll()
	if len(checks) < 5 {
		t.Fatalf("expected at least 5 runtime checks, got %d", len(checks))
	}
	for _, c := range checks {
		if c.Name == "" {
			t.Error("check name must not be empty")
		}
	}
}

// The real executors must never panic when the toolchain is absent — the
// constructor returns either a working executor or a coded ExecutorError.
func TestExecutorConstructorsDegracefullyWithoutToolchain(t *testing.T) {
	if _, err := NewBunExecutor(); err != nil {
		var ee *ExecutorError
		if !errors.As(err, &ee) || ee.Code != "bun_not_found" {
			t.Errorf("bun ctor error should be ExecutorError{bun_not_found}, got %v", err)
		}
	}
	if _, err := NewDenoExecutor(); err != nil {
		var ee *ExecutorError
		if !errors.As(err, &ee) {
			t.Errorf("deno ctor error should be ExecutorError, got %v", err)
		}
	}
}
