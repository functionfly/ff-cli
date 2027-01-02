package logs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/functionfly/ff-cli/internal/localbuild"
)

type LogLevel string

const (
	LogLevelDebug LogLevel = "DEBUG"
	LogLevelInfo  LogLevel = "INFO"
	LogLevelWarn  LogLevel = "WARN"
	LogLevelError LogLevel = "ERROR"
)

type LogEntry struct {
	Timestamp time.Time              `json:"timestamp"`
	Level     LogLevel               `json:"level"`
	Message   string                 `json:"message"`
	RequestID string                 `json:"request_id,omitempty"`
	Function  string                 `json:"function,omitempty"`
	Runtime   string                 `json:"runtime,omitempty"`
	Duration  int64                  `json:"duration_ms,omitempty"`
	MemoryMB  int                    `json:"memory_mb,omitempty"`
	Output    string                 `json:"output,omitempty"`
	Error     string                 `json:"error,omitempty"`
	Metadata  map[string]interface{} `json:"metadata,omitempty"`
}

type RingBuffer struct {
	mu       sync.RWMutex
	entries  []LogEntry
	capacity int
	head     int
	size     int
}

func NewRingBuffer(capacity int) *RingBuffer {
	if capacity <= 0 {
		capacity = 1000
	}
	return &RingBuffer{
		entries:  make([]LogEntry, capacity),
		capacity: capacity,
	}
}

func (r *RingBuffer) Write(entry LogEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.writeLocked(entry)
}

// writeLocked performs the ring-buffer insert. Callers must hold r.mu
// (write). Kept separate so Load can batch-insert without re-entering the
// lock, which would deadlock.
func (r *RingBuffer) writeLocked(entry LogEntry) {
	if localbuild.IsSecretKey(entry.Message) {
		entry.Message = "[REDACTED]"
	}

	entry.Timestamp = time.Now().UTC()
	r.entries[r.head] = entry
	r.head = (r.head + 1) % r.capacity
	if r.size < r.capacity {
		r.size++
	}
}

// readAllLocked snapshots entries oldest-first. Callers must hold r.mu.
func (r *RingBuffer) readAllLocked() []LogEntry {
	if r.size == 0 {
		return nil
	}

	result := make([]LogEntry, r.size)
	for i := 0; i < r.size; i++ {
		idx := (r.head - r.size + i + r.capacity) % r.capacity
		result[i] = r.entries[idx]
	}
	return result
}

func (r *RingBuffer) ReadAll() []LogEntry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.readAllLocked()
}

func (r *RingBuffer) ReadSince(since time.Time) []LogEntry {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var result []LogEntry
	for i := 0; i < r.size; i++ {
		idx := (r.head - r.size + i + r.capacity) % r.capacity
		if r.entries[idx].Timestamp.After(since) {
			result = append(result, r.entries[idx])
		}
	}
	return result
}

func (r *RingBuffer) Clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.head = 0
	r.size = 0
}

func (r *RingBuffer) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		return err
	}

	r.mu.RLock()
	data, err := json.Marshal(r.readAllLocked())
	r.mu.RUnlock()
	if err != nil {
		return err
	}

	return os.WriteFile(path, data, 0600)
}

func (r *RingBuffer) Load(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	var entries []LogEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	for _, entry := range entries {
		r.writeLocked(entry)
	}

	return nil
}

func (r *RingBuffer) Persist(dir string) error {
	path := filepath.Join(dir, "logs.json")
	return r.Save(path)
}

func (r *RingBuffer) Restore(dir string) error {
	path := filepath.Join(dir, "logs.json")
	return r.Load(path)
}
