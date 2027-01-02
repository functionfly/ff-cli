package devserver

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/functionfly/ff-cli/internal/devserver/logs"
	"github.com/functionfly/ff-cli/internal/devserver/state"
)

func newKVForTest() *state.KVStore { return state.NewKVStore() }

func newTestServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	s, err := New(&Config{Port: 0, DataDir: dir})
	if err != nil {
		t.Fatalf("New devserver: %v", err)
	}
	t.Cleanup(s.Shutdown)
	return s
}

func doReq(t *testing.T, s *Server, method, path string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), method, path, body)
	// The guard requires a loopback Host with the server's port and a JSON
	// Content-Type on POST; same-origin local clients send both.
	req.Host = fmt.Sprintf("127.0.0.1:%d", s.port)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	return rec
}

// TestServerBindsToLoopback pins the listener address.
//
// The dev server exposes /execute (which runs the function's code), /secrets
// (the function's environment) and /kv (its state) with no authentication.
// Binding to 0.0.0.0 put all of that on every network the machine is
// attached to: a laptop on conference wifi could execute code and read the
// function's environment from any peer on the same network.
func TestServerBindsToLoopback(t *testing.T) {
	s := newTestServer(t)

	host, _, err := net.SplitHostPort(s.httpServer.Addr)
	if err != nil {
		t.Fatalf("SplitHostPort(%q): %v", s.httpServer.Addr, err)
	}
	if host != "127.0.0.1" {
		t.Errorf("the dev server binds to %q; it must bind to loopback", host)
	}
}

func TestHealthEndpoint(t *testing.T) {
	s := newTestServer(t)
	rec := doReq(t, s, http.MethodGet, "/health", nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("health = %d", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" {
		t.Errorf("status = %q", body["status"])
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("content type = %q", ct)
	}
}

func TestRuntimesEndpoint(t *testing.T) {
	s := newTestServer(t)
	rec := doReq(t, s, http.MethodGet, "/runtimes", nil)

	var body struct {
		Runtimes []string `json:"runtimes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	// At least one runtime family should register in a working toolchain;
	// the endpoint must always answer with a valid list.
	if rec.Code != http.StatusOK || body.Runtimes == nil {
		t.Fatalf("runtimes response bad: %d %s", rec.Code, rec.Body.String())
	}
}

func TestKVEndpointsRoundTrip(t *testing.T) {
	s := newTestServer(t)

	rec := doReq(t, s, http.MethodPut, "/kv/session-token", strings.NewReader(`{"uid":7}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("PUT = %d, want 201", rec.Code)
	}

	rec = doReq(t, s, http.MethodGet, "/kv/session-token", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got != `{"uid":7}` {
		t.Errorf("GET body = %q", got)
	}

	rec = doReq(t, s, http.MethodDelete, "/kv/session-token", nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE = %d, want 204", rec.Code)
	}

	rec = doReq(t, s, http.MethodGet, "/kv/session-token", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET deleted = %d, want 404", rec.Code)
	}
}

func TestKVPutBinarySafe(t *testing.T) {
	s := newTestServer(t)

	payload := []byte{0x00, 0x01, 0xFF, 0xFE}
	rec := doReq(t, s, http.MethodPut, "/kv/blob", strings.NewReader(string(payload)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("PUT = %d", rec.Code)
	}
	rec = doReq(t, s, http.MethodGet, "/kv/blob", nil)
	if got := rec.Body.Bytes(); string(got) != string(payload) {
		t.Errorf("binary round trip corrupted: %x != %x", got, payload)
	}
}

func TestSecretsEndpointRedacts(t *testing.T) {
	s := newTestServer(t)
	envPath := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(envPath, []byte("SECRET_KEY=topsecret\ncount=3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// Reload secrets through the same loader used by New.
	if err := s.secrets.LoadFromEnv(envPath); err != nil {
		t.Fatal(err)
	}

	rec := doReq(t, s, http.MethodGet, "/secrets", nil)
	body := rec.Body.String()
	if strings.Contains(body, "topsecret") {
		t.Errorf("secrets endpoint leaked secret value: %s", body)
	}
	if !strings.Contains(body, "[REDACTED]") {
		t.Errorf("expected redaction marker: %s", body)
	}
	if !strings.Contains(body, `"count":"3"`) {
		t.Errorf("plain values must pass through: %s", body)
	}
}

func TestLogsEndpointReturnsEntries(t *testing.T) {
	s := newTestServer(t)
	s.logBuffer.Write(logs.LogEntry{Level: logs.LogLevelInfo, Message: "hello"})

	rec := doReq(t, s, http.MethodGet, "/logs", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("logs = %d", rec.Code)
	}
	var entries []logs.LogEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &entries); err != nil {
		t.Fatalf("logs not JSON array: %v (%s)", err, rec.Body.String())
	}
	if len(entries) != 1 || entries[0].Message != "hello" {
		t.Fatalf("entries = %+v", entries)
	}

	// since filter in the future yields empty list
	future := entries[0].Timestamp.Add(24 * time.Hour).UTC().Format(time.RFC3339)
	rec = doReq(t, s, http.MethodGet, "/logs?since="+future, nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("since-future should filter everything out, got %+v", entries)
	}
}

func TestReplayRejectsInvalidIndex(t *testing.T) {
	s := newTestServer(t)

	rec := doReq(t, s, http.MethodPost, "/replay", strings.NewReader(`{"entry_index":-1}`))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("negative index = %d, want 400", rec.Code)
	}

	rec = doReq(t, s, http.MethodPost, "/replay", strings.NewReader(`{"entry_index":99}`))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("out-of-range index = %d, want 400", rec.Code)
	}

	rec = doReq(t, s, http.MethodPost, "/replay", strings.NewReader(`not json`))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("malformed body = %d, want 400", rec.Code)
	}
}

func TestResetDevStateEmptiesPersistedFiles(t *testing.T) {
	dataDir := t.TempDir()

	// Seed state files first.
	kv := newKVForTest()
	kv.Set("k", []byte("v"))
	if err := kv.Persist(dataDir); err != nil {
		t.Fatal(err)
	}

	if err := ResetDevState(dataDir); err != nil {
		t.Fatalf("ResetDevState: %v", err)
	}

	fresh := newKVForTest()
	if err := fresh.Restore(dataDir); err != nil {
		t.Fatal(err)
	}
	if len(fresh.Keys()) != 0 {
		t.Errorf("state not reset: %v", fresh.Keys())
	}
}

func TestServerGuardRejectsForeignHost(t *testing.T) {
	s := newTestServer(t)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/health", nil)
	req.Host = "evil.example"
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign Host = %d, want 403", rec.Code)
	}
}

func TestServerGuardRejectsForeignOrigin(t *testing.T) {
	s := newTestServer(t)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/health", nil)
	req.Host = fmt.Sprintf("127.0.0.1:%d", s.port)
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign Origin = %d, want 403", rec.Code)
	}

	// A same-origin loopback Origin is allowed.
	req = httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/health", nil)
	req.Host = fmt.Sprintf("127.0.0.1:%d", s.port)
	req.Header.Set("Origin", fmt.Sprintf("http://localhost:%d", s.port))
	rec = httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("loopback same-origin Origin = %d, want 200", rec.Code)
	}
}

func TestServerGuardRequiresJSONForPost(t *testing.T) {
	s := newTestServer(t)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/replay", strings.NewReader(`{"entry_index":0}`))
	req.Host = fmt.Sprintf("127.0.0.1:%d", s.port)
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain POST = %d, want 415", rec.Code)
	}
}

func TestCleanDevStateRemovesDirAndRegistry(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dataDir := t.TempDir()
	registry := filepath.Join(os.Getenv("HOME"), ".ff", "local-registry")
	if err := os.MkdirAll(registry, 0750); err != nil {
		t.Fatal(err)
	}

	if err := CleanDevState(dataDir); err != nil {
		t.Fatalf("CleanDevState: %v", err)
	}
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Error("data dir should be gone")
	}
	if _, err := os.Stat(registry); !os.IsNotExist(err) {
		t.Error("local registry should be gone")
	}
}
