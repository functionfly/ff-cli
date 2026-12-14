package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// fdSwap swaps os.Stdout (or os.Stderr) with a pipe, runs fn, and
// returns the bytes captured. Drains the pipe to a buffer after fn
// returns and restores the original fd.
//
// We DON'T read concurrently because lipgloss / fmt may interleave
// writes with our own goroutine, causing lost output. Reading only
// after closing the write end guarantees we get every byte.
func fdSwap(t *testing.T, target **os.File, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	orig := *target
	*target = w

	var panicVal interface{}
	func() {
		defer func() { panicVal = recover() }()
		fn()
	}()

	// Close the write end so the read end sees EOF, then restore orig
	// and read everything that was buffered.
	_ = w.Close()
	*target = orig
	data, _ := io.ReadAll(r)
	_ = r.Close()

	if panicVal != nil {
		panic(panicVal)
	}
	return string(data)
}

// var _ ensures the sync/bytes imports are referenced even on platforms
// where the concurrent-drain variant above is preferred; we keep the
// lightweight drain-in-after variant.
var _ = bytes.Buffer{}
var _ sync.Mutex

func captureStdout(t *testing.T, fn func()) string { return fdSwap(t, &os.Stdout, fn) }
func captureStderr(t *testing.T, fn func()) string { return fdSwap(t, &os.Stderr, fn) }

// TestStatusTableRendering wires the real endpoint fetchStatus calls and
// confirms the table renders all the expected columns.
//
// fetchStatus reads /v2/functions/mine (the backend registers it on the apiV2
// subrouter — see internal/api/routes_registry.go:321). These tests used to
// mock /v1/registry/users/{u}/functions, an endpoint that does not exist, so
// they passed while exercising the wrong contract.
func TestStatusTableRendering(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/v2/functions/mine" {
			http.NotFound(w, r)
			return
		}
		resp := StatusResponse{
			Username: "alice",
			Total:    2,
			Functions: []StatusFunction{
				{
					Name:           "alice/hello",
					LatestVersion:  "1.0.0",
					Environments:   []string{"production", "staging"},
					LastInvocation: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
					SuccessRate:    0.99,
					TrafficPercent: 100,
				},
				{
					Name:           "alice/echo",
					LatestVersion:  "0.3.1",
					Environments:   []string{"staging"},
					TrafficPercent: 0,
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := NewAPIClientWithToken("ff_test_token")
	client.BaseURL = srv.URL

	resp, err := fetchStatus(client, "alice")
	if err != nil {
		t.Fatalf("fetchStatus: %v", err)
	}
	out := captureStdout(t, func() { printStatusTable(resp, "") })
	for _, want := range []string{
		"NAME", "VERSION", "ENV", "alice/hello", "1.0.0",
		"production,staging", "99.0%", "100%",
		"alice/echo", "0.3.1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("table missing %q in:\n%s", want, out)
		}
	}
	if calls != 1 {
		t.Errorf("expected exactly 1 fetch, got %d", calls)
	}
}

// TestStatusTableEmpty covers the no-functions case.
func TestStatusTableEmpty(t *testing.T) {
	out := captureStdout(t, func() { printStatusTable(&StatusResponse{}, "") })
	if !strings.Contains(out, "no functions deployed") {
		t.Errorf("expected 'no functions deployed', got: %q", out)
	}
}

// TestStatusJSONMarshal ensures StatusResponse round-trips through JSON.
func TestStatusJSONMarshal(t *testing.T) {
	in := StatusResponse{
		Username: "alice",
		Functions: []StatusFunction{
			{Name: "alice/hello", LatestVersion: "1.0.0", SuccessRate: 0.95, TrafficPercent: 50},
		},
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out StatusResponse
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if out.Username != "alice" || len(out.Functions) != 1 {
		t.Errorf("round-trip mismatch: %+v", out)
	}
	if out.Functions[0].TrafficPercent != 50 {
		t.Errorf("traffic mismatch")
	}
}

// TestStatusFilterByEnv exercises filterStatusByEnv directly.
func TestStatusFilterByEnv(t *testing.T) {
	fns := []StatusFunction{
		{Name: "a", Environments: []string{"production", "staging"}},
		{Name: "b", Environments: []string{"staging"}},
		{Name: "c", Environments: []string{"production"}},
	}
	if got := len(filterStatusByEnv(fns, "production")); got != 2 {
		t.Errorf("production filter = %d", got)
	}
	if got := len(filterStatusByEnv(fns, "staging")); got != 2 {
		t.Errorf("staging filter = %d", got)
	}
	if got := len(filterStatusByEnv(fns, "")); got != 3 {
		t.Errorf("empty filter = %d (expected 3)", got)
	}
	if got := len(filterStatusByEnv(fns, "nope")); got != 0 {
		t.Errorf("unknown env = %d (expected 0)", got)
	}
}

// TestStatusFetchPaginatesThroughTotal pins the pagination contract.
//
// fetchStatus walks /v2/functions/mine until it has `total` rows. The previous
// test in this file asserted a fallback to /v1/registry/{u} — an endpoint
// that does not exist on the backend — so it only ever proved that the CLI
// could talk to a mock it wrote itself.
func TestStatusFetchPaginatesThroughTotal(t *testing.T) {
	const pageSize = 100
	var paths []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.String())
		if r.URL.Path != "/v2/functions/mine" {
			http.NotFound(w, r)
			return
		}
		offset := r.URL.Query().Get("offset")
		// Page 0 reports a total of 150 so the client must ask twice; page 1
		// returns a short final page.
		switch offset {
		case "0":
			funcs := make([]StatusFunction, pageSize)
			for i := range funcs {
				funcs[i] = StatusFunction{Name: fmt.Sprintf("alice/fn-%03d", i), LatestVersion: "1.0.0"}
			}
			_ = json.NewEncoder(w).Encode(StatusResponse{Username: "alice", Functions: funcs, Total: 150})
		case "100":
			_ = json.NewEncoder(w).Encode(StatusResponse{
				Username: "alice",
				Functions: []StatusFunction{
					{Name: "alice/fn-100", LatestVersion: "2.0.0"},
					{Name: "alice/fn-101", LatestVersion: "2.0.0"},
				},
				Total: 150,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewAPIClientWithToken("ff_test_token")
	client.BaseURL = srv.URL

	resp, err := fetchStatus(client, "alice")
	if err != nil {
		t.Fatalf("fetchStatus: %v", err)
	}
	if len(resp.Functions) != 102 {
		t.Errorf("got %d functions, want 102", len(resp.Functions))
	}
	if resp.Functions[len(resp.Functions)-1].Name != "alice/fn-101" {
		t.Errorf("last = %q, want alice/fn-101", resp.Functions[len(resp.Functions)-1].Name)
	}
	if len(paths) != 2 {
		t.Errorf("expected 2 page requests, got %d: %v", len(paths), paths)
	}
}

// TestStatusPropagates404 pins that a 404 on the first page surfaces as an
// error rather than an empty table. Previously fetchStatus silently swallowed
// this and printed a blank "no functions" table, which reads as "you have no
// functions" when the truth is "this API version does not exist".
func TestStatusPropagates404(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	client := NewAPIClientWithToken("ff_test_token")
	client.BaseURL = srv.URL

	if _, err := fetchStatus(client, "bob"); err == nil {
		t.Fatal("expected an error when the endpoint 404s, got nil")
	}
}
