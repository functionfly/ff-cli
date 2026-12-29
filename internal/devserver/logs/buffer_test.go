package logs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func entry(msg string, at time.Time) LogEntry {
	return LogEntry{Timestamp: at, Level: LogLevelInfo, Message: msg}
}

func TestNewRingBufferDefaultsOnBadCapacity(t *testing.T) {
	for _, cap := range []int{0, -5} {
		rb := NewRingBuffer(cap)
		if rb.capacity != 1000 {
			t.Errorf("NewRingBuffer(%d).capacity = %d, want 1000", cap, rb.capacity)
		}
	}
}

func TestRingBufferFIFOWithinCapacity(t *testing.T) {
	rb := NewRingBuffer(4)
	for i := 0; i < 3; i++ {
		rb.Write(entry("m", time.Now()))
	}
	all := rb.ReadAll()
	if len(all) != 3 || all[0].Message != "m" {
		t.Fatalf("unexpected read: %+v", all)
	}
}

func TestRingBufferEvictsOldestWhenFull(t *testing.T) {
	rb := NewRingBuffer(3)
	msgs := []string{"a", "b", "c", "d", "e"}
	for _, m := range msgs {
		rb.Write(entry(m, time.Now()))
	}
	all := rb.ReadAll()
	if len(all) != 3 {
		t.Fatalf("size = %d, want 3", len(all))
	}
	for i, want := range []string{"c", "d", "e"} {
		if all[i].Message != want {
			t.Errorf("all[%d] = %q, want %q (oldest must evict first)", i, all[i].Message, want)
		}
	}
}

func TestReadAllEmptyReturnsNil(t *testing.T) {
	if got := NewRingBuffer(4).ReadAll(); got != nil {
		t.Errorf("empty buffer ReadAll = %+v, want nil", got)
	}
}

func TestWriteStampsUTCTimestamp(t *testing.T) {
	rb := NewRingBuffer(2)
	before := time.Now().UTC().Add(-time.Second)
	rb.Write(LogEntry{Message: "x"})
	got := rb.ReadAll()[0]
	if got.Timestamp.Before(before) || got.Timestamp.Location() != time.UTC {
		t.Errorf("timestamp not stamped UTC: %+v", got)
	}
}

func TestWriteRedactsSecretKeysInMessage(t *testing.T) {
	rb := NewRingBuffer(2)
	rb.Write(entry(`{"api_key":"super-secret-abcdef0123456789"}`, time.Now()))
	got := rb.ReadAll()[0]
	if got.Message != "[REDACTED]" {
		t.Errorf("secret-looking message must be redacted, got %q", got.Message)
	}
}

func TestClearResetsSizeAndHead(t *testing.T) {
	rb := NewRingBuffer(2)
	rb.Write(entry("a", time.Now()))
	rb.Write(entry("b", time.Now()))
	rb.Clear()
	if got := rb.ReadAll(); got != nil {
		t.Errorf("after Clear ReadAll = %+v, want nil", got)
	}
	rb.Write(entry("c", time.Now()))
	all := rb.ReadAll()
	if len(all) != 1 || all[0].Message != "c" {
		t.Errorf("post-clear write broken: %+v", all)
	}
}

func TestSaveRestoreRoundTrip(t *testing.T) {
	dir := t.TempDir()

	src := NewRingBuffer(8)
	src.Write(LogEntry{
		Timestamp: time.Now().UTC(),
		Level:     LogLevelError,
		Message:   "boom",
		RequestID: "req_1",
		Function:  "slugify",
		Duration:  42,
	})
	if err := src.Persist(dir); err != nil {
		t.Fatalf("Persist: %v", err)
	}

	dst := NewRingBuffer(8)
	if err := dst.Restore(dir); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	all := dst.ReadAll()
	if len(all) != 1 || all[0].Message != "boom" || all[0].RequestID != "req_1" ||
		all[0].Level != LogLevelError || all[0].Duration != 42 {
		t.Fatalf("round trip mismatch: %+v", all)
	}

	// Persisted file should live at <dir>/logs.json with tight perms.
	fi, err := os.Stat(filepath.Join(dir, "logs.json"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if perm := fi.Mode().Perm(); perm != 0600 {
			t.Errorf("logs file perms = %o, want 600", perm)
		}
	}
}

func TestRestoreMissingFileIsNoop(t *testing.T) {
	dst := NewRingBuffer(4)
	if err := dst.Restore(t.TempDir()); err != nil {
		t.Fatalf("missing logs.json must not error: %v", err)
	}
	if got := dst.ReadAll(); got != nil {
		t.Errorf("expected empty after noop restore, got %+v", got)
	}
}

func TestLoadCorruptFileErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "logs.json")
	if err := os.WriteFile(path, []byte("{nope"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := NewRingBuffer(4).Load(path); err == nil {
		t.Fatal("corrupt log file should error")
	}
}

func TestReadSinceFiltersByTimestamp(t *testing.T) {
	rb := NewRingBuffer(8)
	now := time.Now().UTC()

	// Inject state directly: Write() re-stamps timestamps at insert time,
	// so pre-dated entries must be placed into the ring manually.
	stamped := []LogEntry{
		{Timestamp: now.Add(-time.Minute), Level: LogLevelInfo, Message: "old"},
		{Timestamp: now.Add(time.Minute), Level: LogLevelInfo, Message: "new1"},
		{Timestamp: now.Add(2 * time.Minute), Level: LogLevelInfo, Message: "new2"},
	}
	for i, e := range stamped {
		rb.entries[i] = e
	}
	rb.size = len(stamped)
	rb.head = len(stamped)

	got := rb.ReadSince(now)
	if len(got) != 2 || got[0].Message != "new1" || got[1].Message != "new2" {
		t.Fatalf("ReadSince = %+v, want new1,new2", got)
	}
	if all := rb.ReadSince(now.Add(-2 * time.Minute)); len(all) != 3 {
		t.Fatalf("ReadSince far past = %+v, want all 3", all)
	}
}

func TestConcurrentWritesAreSafe(t *testing.T) {
	rb := NewRingBuffer(64)
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rb.Write(entry("concurrent", time.Now()))
		}()
	}
	wg.Wait()
	if got := rb.ReadAll(); len(got) != 64 {
		t.Errorf("cap exceeded? size = %d, want 64", len(got))
	}
}

func TestLogEntryJSONShape(t *testing.T) {
	e := LogEntry{Level: LogLevelWarn, Message: "m"}
	data, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["level"] != "WARN" || raw["message"] != "m" {
		t.Errorf("json shape wrong: %s", data)
	}
	if _, ok := raw["request_id"]; ok {
		t.Error("omitempty fields must not serialize when empty")
	}
}
