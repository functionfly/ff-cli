package commands

import (
	"strings"
	"testing"
	"time"

	"github.com/functionfly/ff-cli/internal/cli"
)

// ── shellSplit (critical for TUI exec) ────────────────────────────────────────

func TestShellSplit(t *testing.T) {
	type exp struct {
		args []string
		err  bool
	}
	cases := []struct {
		name string
		in   string
		want exp
	}{
		{"empty", "", exp{}},
		{"single", "ff", exp{args: []string{"ff"}}},
		{"two", "ff deploy", exp{args: []string{"ff", "deploy"}}},
		{"three", "ff deploy --env production", exp{args: []string{"ff", "deploy", "--env", "production"}}},
		{"double-quoted", `ff deploy --message "hello world"`, exp{args: []string{"ff", "deploy", "--message", "hello world"}}},
		{"single-quoted", `ff deploy --message 'hello world'`, exp{args: []string{"ff", "deploy", "--message", "hello world"}}},
		{"escaped space", `ff deploy --msg hello\ world`, exp{args: []string{"ff", "deploy", "--msg", "hello world"}}},
		{"mixed-quotes", `ff run --a 1 --b "two words" --c 'three word phrase'`, exp{args: []string{"ff", "run", "--a", "1", "--b", "two words", "--c", "three word phrase"}}},
		{"tabs", "ff\tdeploy", exp{args: []string{"ff", "deploy"}}},
		{"trailing-space", "ff deploy ", exp{args: []string{"ff", "deploy"}}},
		{"leading-space", " ff deploy", exp{args: []string{"ff", "deploy"}}},
		{"unbalanced-double", `ff run "open quote`, exp{err: true}},
		{"unbalanced-single", `ff run 'open quote`, exp{err: true}},
		{"escaped-quote-inside-double", `ff run "say \"hi\""`, exp{args: []string{"ff", "run", `say "hi"`}}},
		{"escapes-only-outside-quotes", `ff run a\$b`, exp{args: []string{"ff", "run", "a$b"}}},
		{"no-escape-inside-single", `ff run 'a\nb'`, exp{args: []string{"ff", "run", `a\nb`}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := shellSplit(c.in)
			if c.want.err {
				if err == nil {
					t.Fatalf("expected error, got %v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(c.want.args) {
				t.Fatalf("len = %d (%v), want %d (%v)", len(got), got, len(c.want.args), c.want.args)
			}
			for i := range got {
				if got[i] != c.want.args[i] {
					t.Errorf("arg[%d] = %q, want %q", i, got[i], c.want.args[i])
				}
			}
		})
	}
}

// ── tabForX (mouse-click → tab) ──────────────────────────────────────────────

func TestTabForX(t *testing.T) {
	const width = 80
	// Implementation uses band = x*bands/(width+1) with bands=4, so for
	// width=80 the breakpoints are at 21, 41, 61 (inclusive of the
	// boundary going to the right). x == width is in-bounds (last band);
	// x == width+1 is out of bounds.
	cases := []struct {
		x      int
		want   int
		wantOK bool
	}{
		{x: 0, want: 0, wantOK: true},
		{x: 20, want: 0, wantOK: true}, // band = 20*4/81 = 0
		{x: 21, want: 1, wantOK: true}, // band = 21*4/81 = 1
		{x: 30, want: 1, wantOK: true}, // 30*4/81 = 1
		{x: 41, want: 2, wantOK: true}, // 41*4/81 = 2
		{x: 50, want: 2, wantOK: true},
		{x: 61, want: 3, wantOK: true}, // 61*4/81 = 3
		{x: 79, want: 3, wantOK: true}, // last cell still in-bounds
		{x: 80, want: 3, wantOK: true}, // 80*4/81 = 3 (still in range)
		{x: 81, want: 0, wantOK: false},
		{x: -1, want: 0, wantOK: false},
		{x: 9999, want: 0, wantOK: false},
	}
	for _, c := range cases {
		got, ok := tabForX(c.x, width)
		if ok != c.wantOK {
			t.Errorf("x=%d: ok = %v, want %v", c.x, ok, c.wantOK)
		}
		if ok && got != c.want {
			t.Errorf("x=%d: tab = %d, want %d", c.x, got, c.want)
		}
	}
}

// ── formatHistoryLine (TUI live-feed rendering) ───────────────────────────────

func TestFormatHistoryLine(t *testing.T) {
	now := time.Date(2026, 9, 1, 13, 4, 5, 0, time.UTC)
	e := cli.HistoryEntry{
		Timestamp:  now,
		Command:    "deploy",
		Args:       []string{"--env", "production"},
		Exit:       0,
		DurationMS: 1543,
	}
	got := formatHistoryLine(e)
	// formatHistoryLine prepends "ff", the command, and any non-flag arg.
	// Flags themselves (--env) are stripped. Duration is shown in ms.
	for _, want := range []string{"ff deploy production", "(1543ms)"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}

func TestFormatHistoryLine_NonZeroExit(t *testing.T) {
	now := time.Date(2026, 9, 1, 13, 4, 5, 0, time.UTC)
	e := cli.HistoryEntry{
		Timestamp:  now,
		Command:    "bad-cmd",
		Args:       []string{"foo"},
		Exit:       2,
		DurationMS: 100,
	}
	got := formatHistoryLine(e)
	// Current implementation always shows the command + duration; exit
	// code is not yet rendered. We document the field exists & correct
	// command shows, even though exit != 0 isn't visually flagged.
	if !strings.Contains(got, "ff bad-cmd foo") {
		t.Errorf("non-zero exit entry should still render the command, got %q", got)
	}
}

func TestFormatHistoryLine_NoDuration(t *testing.T) {
	e := cli.HistoryEntry{
		Command: "echo",
		Args:    []string{"hi"},
	}
	got := formatHistoryLine(e)
	if strings.Contains(got, "ms") {
		t.Errorf("expected no duration suffix when DurationMS=0, got %q", got)
	}
}

// ── defaultActivity (TUI baseline feed) ──────────────────────────────────────

func TestDefaultActivity(t *testing.T) {
	a := defaultActivity()
	if len(a) < 3 {
		t.Errorf("expected at least 3 entries, got %d", len(a))
	}
	for i, e := range a {
		if e.Message == "" {
			t.Errorf("entry %d has empty message", i)
		}
	}
}

// ── loadLiveHistory (TUI real-history reader) ────────────────────────────────

func TestLoadLiveHistory_EmptyFileReturnsDefaults(t *testing.T) {
	t.Setenv("FF_HOME", t.TempDir())
	got := loadLiveHistory(8)
	if len(got) == 0 {
		t.Errorf("expected non-empty default history, got 0 entries")
	}
}
