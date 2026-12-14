package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// HistoryEntry is one row in ~/.ff/history.jsonl. We append a row per
// completed ff invocation so downstream consumers (the TUI live feed,
// analytics) can replay recent activity.
type HistoryEntry struct {
	Timestamp  time.Time `json:"ts"`
	Command    string    `json:"cmd"`
	Args       []string  `json:"args"`
	Exit       int       `json:"exit"`
	DurationMS int64     `json:"duration_ms"`
}

// historyDir returns the directory that holds ff's per-user state files
// (history.jsonl, credentials, etc.). We prefer $FF_HOME when set so
// tests can sandbox.
func historyDir() (string, error) {
	if v := os.Getenv("FF_HOME"); v != "" {
		return v, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("could not determine home dir: %w", err)
	}
	return filepath.Join(home, ".ff"), nil
}

// HistoryPath returns ~/.ff/history.jsonl — exposed for tests and the TUI.
func HistoryPath() (string, error) {
	dir, err := historyDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "history.jsonl"), nil
}

var historyMu sync.Mutex

// RecordInvocation appends a single line to ~/.ff/history.jsonl. The
// append is best-effort: if the home directory is missing, unwritable,
// or the disk is full, we silently drop the record rather than fail
// the user's actual command. Callers should defer this with the exit
// status in their main path.
func RecordInvocation(cmd string, args []string, exit int, durationMs int64) {
	historyMu.Lock()
	defer historyMu.Unlock()

	path, err := HistoryPath()
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	entry := HistoryEntry{
		Timestamp: time.Now().UTC(),
		// Scrub BEFORE writing. A history row that holds `ff login
		// --token ff_live_...` or `ff secrets set KEY=sk_live_...` is a
		// credential at rest in a plain file, and the TUI renders it.
		Command:    ScrubText(cmd),
		Args:       ScrubArgs(args),
		Exit:       exit,
		DurationMS: durationMs,
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return
	}
	data = append(data, '\n')
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(data)
}

// ReadHistory returns up to maxEntries most-recent history lines (newest
// last). Missing file is not an error — it just returns nil. Lines that
// fail to parse are skipped.
func ReadHistory(maxEntries int) ([]HistoryEntry, error) {
	path, err := HistoryPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var entries []HistoryEntry
	for _, line := range splitLines(data) {
		if len(line) == 0 {
			continue
		}
		var e HistoryEntry
		if err := json.Unmarshal(line, &e); err != nil {
			continue
		}
		entries = append(entries, e)
	}
	if maxEntries > 0 && len(entries) > maxEntries {
		entries = entries[len(entries)-maxEntries:]
	}
	return entries, nil
}

func splitLines(data []byte) [][]byte {
	var out [][]byte
	start := 0
	for i, b := range data {
		if b == '\n' {
			if i > start {
				out = append(out, data[start:i])
			}
			start = i + 1
		}
	}
	if start < len(data) {
		out = append(out, data[start:])
	}
	return out
}
