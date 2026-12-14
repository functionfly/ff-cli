package testing

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/functionfly/ff-cli/internal/manifest"
)

// fakeRuntime is a scripted runtime used to exercise the runner without a
// real WASM engine.
type fakeRuntime struct {
	initErr   error
	execErr   error
	status    int
	output    string
	execCalls int
}

func (f *fakeRuntime) Initialize(_ context.Context, _ []byte, _ *manifest.Manifest) error {
	return f.initErr
}

func (f *fakeRuntime) Execute(context.Context, string) (*RuntimeResult, error) {
	f.execCalls++
	if f.execErr != nil {
		return nil, f.execErr
	}
	return &RuntimeResult{Status: f.status, Output: f.output}, nil
}

func (f *fakeRuntime) Cleanup() error { return nil }

func withRuntime(t *testing.T, name string, rt Runtime) {
	t.Helper()
	RegisterRuntime(name, rt)
	t.Cleanup(func() { runtimeRegistry = map[string]Runtime{} })
}

func runnerWith(t *testing.T, rt Runtime) *LocalTestRunner {
	runtimeRegistry = map[string]Runtime{"test-runtime": rt}
	t.Cleanup(func() { runtimeRegistry = map[string]Runtime{} })
	return NewLocalTestRunner([]byte("wasm"), &manifest.Manifest{Name: "fn", Runtime: "test-runtime"})
}

func TestRegisterAndGetRuntime(t *testing.T) {
	rt := &fakeRuntime{}
	withRuntime(t, "my-runtime", rt)

	got := GetRuntime("my-runtime")
	if got != rt {
		t.Fatal("GetRuntime should return the registered instance")
	}
	// Unknown names fall back to the default WASM runtime rather than nil.
	if fallback := GetRuntime("absent"); fallback == nil {
		t.Error("unknown runtime should fall back to a non-nil WASM runtime")
	}
}

func TestValidatePassesOnHealthyResult(t *testing.T) {
	rt := &fakeRuntime{status: 200, output: `{"ok":true}`}
	r := runnerWith(t, rt)
	if err := r.Validate(`{"in":1}`); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if rt.execCalls != 1 {
		t.Errorf("expected exactly 1 execution, got %d", rt.execCalls)
	}
}

func TestValidateRejectsBadStatusAndEmptyOutput(t *testing.T) {
	for name, rt := range map[string]*fakeRuntime{
		"status 100": {status: 100, output: "x"},
		"status 600": {status: 600, output: "x"},
		"empty out":  {status: 200, output: ""},
	} {
		err := runnerWith(t, rt).Validate("{}")
		if err == nil {
			t.Errorf("%s: expected failure", name)
		}
	}
}

func TestValidatePropagatesInitAndExecErrors(t *testing.T) {
	sentinel := errors.New("boom")
	rt := &fakeRuntime{initErr: sentinel}
	if err := runnerWith(t, rt).Validate("{}"); !errors.Is(err, sentinel) || err == nil {
		t.Fatalf("init failure must wrap cause, got %v", err)
	}

	rt2 := &fakeRuntime{execErr: sentinel}
	err := runnerWith(t, rt2).Validate("{}")
	if !errors.Is(err, sentinel) {
		t.Fatalf("exec failure must wrap cause, got %v", err)
	}
}

func TestTestReturnsLatencyAndEchoesFields(t *testing.T) {
	scripted := &scriptedRuntime{result: &RuntimeResult{Status: 201, Output: "made it"}}
	r := runnerWith(t, scripted)

	res, err := r.Test(TestConfig{Input: `{"a":1}`, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	if res.Status != 201 || res.Output != "made it" || res.Input != `{"a":1}` {
		t.Errorf("result fields wrong: %+v", res)
	}
	if res.LatencyMs < 0 {
		t.Errorf("latency must not be negative: %d", res.LatencyMs)
	}
}

// scriptedRuntime returns a fixed result (or error).
type scriptedRuntime struct {
	result *RuntimeResult
	err    error
}

func (s *scriptedRuntime) Initialize(context.Context, []byte, *manifest.Manifest) error { return nil }
func (s *scriptedRuntime) Execute(context.Context, string) (*RuntimeResult, error) {
	return s.result, s.err
}
func (s *scriptedRuntime) Cleanup() error { return nil }

func TestPercentile(t *testing.T) {
	data := []float64{10, 20, 30, 40, 50, 60, 70, 80, 90, 100}

	cases := []struct {
		p    float64
		want float64
	}{
		{0, 10},
		{100, 100},
		{50, 55}, // median of even-length set interpolates
		{90, 91},
	}
	for _, tc := range cases {
		got := percentile(data, tc.p)
		if math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("percentile(%v) = %v, want %v", tc.p, got, tc.want)
		}
	}

	if got := percentile([]float64{}, 50); got != 0 {
		t.Errorf("percentile of empty data should be 0, got %v", got)
	}
}
