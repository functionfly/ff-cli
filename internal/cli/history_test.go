package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecordAndReadHistory(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("FF_HOME", tmp)

	RecordInvocation("test", []string{"a", "b"}, 0, 123)
	RecordInvocation("other", []string{"--flag"}, 1, 7)

	got, err := ReadHistory(0)
	if err != nil {
		t.Fatalf("ReadHistory: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 entries, got %d", len(got))
	}
	if got[0].Command != "test" || got[0].Args[0] != "a" {
		t.Errorf("first entry wrong: %+v", got[0])
	}
	if got[1].Exit != 1 || got[1].DurationMS != 7 {
		t.Errorf("second entry wrong: %+v", got[1])
	}
	if got[0].Timestamp.IsZero() {
		t.Errorf("first entry missing timestamp")
	}
}

func TestReadHistoryMaxEntries(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("FF_HOME", tmp)
	for i := 0; i < 5; i++ {
		RecordInvocation("c", []string{}, 0, int64(i))
	}
	got, err := ReadHistory(2)
	if err != nil {
		t.Fatalf("ReadHistory: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 (capped), got %d", len(got))
	}
	if got[0].DurationMS != 3 || got[1].DurationMS != 4 {
		t.Errorf("capping kept wrong tail: %+v", got)
	}
}

func TestReadHistoryMissingFile(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("FF_HOME", tmp)
	got, err := ReadHistory(0)
	if err != nil {
		t.Fatalf("ReadHistory on missing dir: %v", err)
	}
	if got != nil {
		t.Errorf("expected nil on missing file, got %v", got)
	}
}

func TestHistoryPathDefault(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("FF_HOME", "")
	// Force user home dir resolution through os.UserHomeDir.
	p, err := HistoryPath()
	if err != nil {
		t.Fatalf("HistoryPath: %v", err)
	}
	if !strings.HasSuffix(p, filepath.Join(".ff", "history.jsonl")) {
		t.Errorf("HistoryPath unexpected: %s", p)
	}
}

func TestSplitLines(t *testing.T) {
	in := []byte("a\nb\nc\n")
	got := splitLines(in)
	if len(got) != 3 || string(got[0]) != "a" || string(got[2]) != "c" {
		t.Errorf("splitLines: %q", got)
	}
}

// TestRecordInvocationRoundTrip checks that an entry survives marshal →
// unmarshal intact (guards against silent field drift).
func TestRecordInvocationRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("FF_HOME", tmp)
	before := time.Now().UTC()
	RecordInvocation("rt", []string{"x"}, 2, 42)
	after := time.Now().UTC()

	got, _ := ReadHistory(1)
	if len(got) != 1 {
		t.Fatalf("want 1, got %d", len(got))
	}
	e := got[0]
	if e.Command != "rt" || e.Exit != 2 || e.DurationMS != 42 {
		t.Errorf("rt mismatch: %+v", e)
	}
	if e.Timestamp.Before(before) || e.Timestamp.After(after) {
		t.Errorf("ts outside window: %v (window %v..%v)", e.Timestamp, before, after)
	}
	// Re-marshal and check no panic / valid JSON.
	b, _ := json.Marshal(e)
	if !strings.Contains(string(b), `"cmd":"rt"`) {
		t.Errorf("marshalled JSON missing cmd: %s", b)
	}
}
