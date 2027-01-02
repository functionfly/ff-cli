package devserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/functionfly/ff-cli/internal/devserver/logs"
	"github.com/functionfly/ff-cli/internal/devserver/runtime"
	"github.com/functionfly/ff-cli/internal/devserver/state"
	"github.com/functionfly/ff-cli/internal/localbuild/manifest"
)

type Server struct {
	httpServer *http.Server
	dispatcher *runtime.Dispatcher
	kv         *state.KVStore
	secrets    *state.SecretsManager
	logBuffer  *logs.RingBuffer
	manifest   *manifest.FnManifest
	code       []byte
	port       int
	dataDir    string
	mu         sync.Mutex
	closed     bool
}

type Config struct {
	Port        int
	DataDir     string
	FunctionDir string
}

func New(cfg *Config) (*Server, error) {
	if cfg.Port == 0 {
		cfg.Port = 8787
	}

	if cfg.DataDir == "" {
		cfg.DataDir = filepath.Join(os.Getenv("HOME"), ".ff", "devserver")
	}

	if err := os.MkdirAll(cfg.DataDir, 0750); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	kv := state.NewKVStore()
	if err := kv.Restore(cfg.DataDir); err != nil {
		log.Printf("warning: failed to restore kv state: %v", err)
	}

	secrets := state.NewSecretsManager()
	if envPath := findEnvFile(cfg.FunctionDir); envPath != "" {
		if err := secrets.LoadFromEnv(envPath); err != nil {
			log.Printf("warning: failed to load .env: %v", err)
		}
	}

	logBuffer := logs.NewRingBuffer(1000)
	if err := logBuffer.Load(filepath.Join(cfg.DataDir, "logs.json")); err != nil {
		log.Printf("warning: failed to load logs: %v", err)
	}

	fnManifest := &manifest.FnManifest{
		Name:    "local-dev",
		Version: "0.0.1",
		Runtime: "python-light",
	}

	dispatcher := runtime.NewDispatcher()

	pythonExec, err := runtime.NewPythonExecutor()
	if err == nil {
		dispatcher.Register("python-light", pythonExec)
		dispatcher.Register("python3.12", pythonExec)
		dispatcher.Register("python", pythonExec)
	}

	nodeExec, err := runtime.NewNode22Executor()
	if err == nil {
		dispatcher.Register("node22-typescript", nodeExec)
		dispatcher.Register("typescript", nodeExec)
		dispatcher.Register("node22", nodeExec)
	}

	bunExec, err := runtime.NewBunExecutor()
	if err == nil {
		dispatcher.Register("bun", bunExec)
	}

	denoExec, err := runtime.NewDenoExecutor()
	if err == nil {
		dispatcher.Register("deno", denoExec)
	}

	s := &Server{
		dispatcher: dispatcher,
		kv:         kv,
		secrets:    secrets,
		logBuffer:  logBuffer,
		manifest:   fnManifest,
		port:       cfg.Port,
		dataDir:    cfg.DataDir,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /execute", s.handleExecute)
	mux.HandleFunc("GET /logs", s.handleLogs)
	mux.HandleFunc("POST /replay", s.handleReplay)
	mux.HandleFunc("GET /secrets", s.handleSecrets)
	mux.HandleFunc("GET /kv/{key}", s.handleKVGet)
	mux.HandleFunc("PUT /kv/{key}", s.handleKVPut)
	mux.HandleFunc("DELETE /kv/{key}", s.handleKVDelete)
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /runtimes", s.handleRuntimes)

	s.httpServer = &http.Server{
		// The listener binds to LOOPBACK, not to every interface.
		//
		// The dev server exposes /execute (which runs the function's code),
		// /secrets (the function's environment) and /kv (its state) with no
		// authentication. Binding to 0.0.0.0 put all of that on every
		// network the machine is attached to: a developer's laptop on a
		// conference wifi could execute code and read the function's
		// environment from any peer on the same network.
		//
		// A local development server has no reason to be reachable from
		// off-host. `ff dev` binds 127.0.0.1 for the same reason.
		Addr:         fmt.Sprintf("127.0.0.1:%d", cfg.Port),
		Handler:      s.guard(mux),
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
	}

	return s, nil
}

// guard rejects requests that did not come from a same-origin page served to
// this loopback dev server.
//
// The dev server has no authentication: without these checks any web page in
// the developer's browser could POST to http://127.0.0.1:8787 (DNS rebinding
// or a cross-origin form/fetch) and run code, replay entries or touch KV
// state. Requiring a loopback Host header, a matching Origin when present,
// and a JSON Content-Type on POST closes that cross-origin path while leaving
// local CLI/browser same-origin clients working.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.allowedHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || !s.allowedHost(u.Host) {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
		}
		if r.Method == http.MethodPost {
			mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mediaType != "application/json" {
				http.Error(w, "content type must be application/json", http.StatusUnsupportedMediaType)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// allowedHost reports whether host is a loopback host with the dev server's
// port. SplitHostPort handles bracketed IPv6 ([::1]:port).
func (s *Server) allowedHost(host string) bool {
	hostname, port, err := net.SplitHostPort(host)
	if err != nil {
		return false
	}
	if port != strconv.Itoa(s.port) {
		return false
	}
	switch hostname {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

func (s *Server) Start(ctx context.Context) error {
	port, err := s.findAvailablePort(s.port)
	if err != nil {
		return fmt.Errorf("find port: %w", err)
	}
	s.port = port
	// Keep the loopback bind. Assigning ":port" here would undo the
	// address set in New and put the unauthenticated /execute, /secrets and
	// /kv routes on every interface.
	s.httpServer.Addr = fmt.Sprintf("127.0.0.1:%d", port)

	errCh := make(chan error, 1)
	go func() {
		errCh <- s.httpServer.ListenAndServe()
	}()

	go s.handleSignals(ctx)

	select {
	case err := <-errCh:
		return err
	case <-time.After(100 * time.Millisecond):
		log.Printf("Dev server started on port %d", s.port)
		return nil
	}
}

func (s *Server) findAvailablePort(start int) (int, error) {
	for port := start; port < start+100; port++ {
		addr := fmt.Sprintf("127.0.0.1:%d", port)
		ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
		if err == nil {
			_ = ln.Close()
			return port, nil
		}
	}
	return 0, fmt.Errorf("no available port in range %d-%d", start, start+99)
}

func (s *Server) handleSignals(ctx context.Context) {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		log.Printf("Received %v, shutting down...", sig)
		s.Shutdown()
	case <-ctx.Done():
		s.Shutdown()
	}
}

func (s *Server) Shutdown() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := s.httpServer.Shutdown(ctx); err != nil {
		log.Printf("warning: http server shutdown: %v", err)
	}

	if err := s.kv.Persist(s.dataDir); err != nil {
		log.Printf("warning: failed to persist kv state: %v", err)
	}
	if err := s.logBuffer.Persist(s.dataDir); err != nil {
		log.Printf("warning: failed to persist logs: %v", err)
	}

	log.Println("Dev server stopped")
}

type ExecuteRequest struct {
	Code  string            `json:"code"`
	Input json.RawMessage   `json:"input"`
	Env   map[string]string `json:"env"`
}

type ExecuteResponse struct {
	OK        bool            `json:"ok"`
	Output    json.RawMessage `json:"output,omitempty"`
	Error     string          `json:"error,omitempty"`
	ErrorCode string          `json:"error_code,omitempty"`
}

func (s *Server) handleExecute(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	var req ExecuteRequest
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	secrets := s.secrets.All()
	for k, v := range req.Env {
		secrets[k] = v
	}

	start := time.Now()

	response, err := s.dispatcher.Execute(s.manifest, []byte(req.Code), bytesReader(string(req.Input)), secrets)

	entry := logs.LogEntry{
		Level:     logs.LogLevelInfo,
		Message:   "execution completed",
		Function:  s.manifest.Name,
		Runtime:   s.manifest.Runtime,
		Duration:  time.Since(start).Milliseconds(),
		Timestamp: time.Now().UTC(),
	}

	if err != nil {
		entry.Level = logs.LogLevelError
		entry.Error = err.Error()
		s.logBuffer.Write(entry)
		writeJSON(w, ExecuteResponse{
			OK:        false,
			Error:     err.Error(),
			ErrorCode: getErrorCode(err),
		}, http.StatusInternalServerError)
		return
	}

	entry.Output = string(response.Output)
	s.logBuffer.Write(entry)

	writeJSON(w, ExecuteResponse{
		OK:     true,
		Output: response.Output,
	}, http.StatusOK)
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	since := r.URL.Query().Get("since")
	var entries []logs.LogEntry

	if since != "" {
		t, err := time.Parse(time.RFC3339, since)
		if err == nil {
			entries = s.logBuffer.ReadSince(t)
		}
	} else {
		entries = s.logBuffer.ReadAll()
	}

	writeJSON(w, entries, http.StatusOK)
}

type ReplayRequest struct {
	EntryIndex int `json:"entry_index"`
}

func (s *Server) handleReplay(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	var req ReplayRequest
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	entries := s.logBuffer.ReadAll()
	if req.EntryIndex < 0 || req.EntryIndex >= len(entries) {
		http.Error(w, "invalid entry index", http.StatusBadRequest)
		return
	}

	entry := entries[req.EntryIndex]
	secrets := s.secrets.All()

	_, err = s.dispatcher.Execute(s.manifest, s.code, bytesReader(entry.Output), secrets)
	if err != nil {
		writeJSON(w, map[string]interface{}{
			"ok":    false,
			"error": err.Error(),
		}, http.StatusInternalServerError)
		return
	}

	writeJSON(w, map[string]interface{}{
		"ok": true,
	}, http.StatusOK)
}

func (s *Server) handleSecrets(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	writeJSON(w, s.secrets.All(), http.StatusOK)
}

func (s *Server) handleKVGet(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	key := r.PathValue("key")
	value, ok := s.kv.Get(key)
	if !ok {
		http.Error(w, "key not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(value) // #nosec G705 -- local dev KV endpoint serves opaque bytes as application/octet-stream with nosniff
}

func (s *Server) handleKVPut(w http.ResponseWriter, r *http.Request) {
	if r.Method != "PUT" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	key := r.PathValue("key")
	value, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.kv.Set(key, value)
	w.WriteHeader(http.StatusCreated)
}

func (s *Server) handleKVDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != "DELETE" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	key := r.PathValue("key")
	s.kv.Delete(key)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]string{"status": "ok"}, http.StatusOK)
}

func (s *Server) handleRuntimes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]interface{}{
		"runtimes": s.dispatcher.ListRuntimes(),
	}, http.StatusOK)
}

func writeJSON(w http.ResponseWriter, v interface{}, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func bytesReader(data string) io.Reader {
	if len(data) == 0 {
		return bytes.NewReader([]byte("{}"))
	}
	return bytes.NewReader([]byte(data))
}

func getErrorCode(err error) string {
	if e, ok := err.(*runtime.ExecutorError); ok {
		return e.Code
	}
	return "unknown"
}

func findEnvFile(dir string) string {
	for _, name := range []string{".env", ".env.local", ".env.development"} {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

func ResetDevState(dataDir string) error {
	kv := state.NewKVStore()
	kv.Clear()
	if err := kv.Persist(dataDir); err != nil {
		return err
	}

	logBuffer := logs.NewRingBuffer(1000)
	logBuffer.Clear()
	if err := logBuffer.Persist(dataDir); err != nil {
		return err
	}

	return nil
}

func CleanDevState(dataDir string) error {
	if err := os.RemoveAll(dataDir); err != nil {
		return err
	}

	registryPath := filepath.Join(os.Getenv("HOME"), ".ff", "local-registry")
	if err := os.RemoveAll(registryPath); err != nil {
		return err
	}

	return nil
}
