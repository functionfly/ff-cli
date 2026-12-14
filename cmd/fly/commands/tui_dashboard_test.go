package commands

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/bubbles/textinput"

	"github.com/functionfly/ff-cli/internal/tui"
)

// TestDashboardViewRendersAllTabs verifies the dashboard View() does not
// panic at any tab for a few representative terminal widths, and that
// each tab produces non-empty output.
func TestDashboardViewRendersAllTabs(t *testing.T) {
	for _, width := range []int{60, 80, 120, 200} {
		for tab := 0; tab < 4; tab++ {
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("panic at width=%d tab=%d: %v", width, tab, r)
					}
				}()
				m := newDashboardModel(loadDashboardData())
				m.width = width
				m.height = 40
				m.tab = tab
				m.filter = textinput.New()
				view := m.View()
				if view == "" {
					t.Errorf("empty view at width=%d tab=%d", width, tab)
				}
			}()
		}
	}
}

func TestDashboardFiltering(t *testing.T) {
	m := newDashboardModel(loadDashboardData())
	m.width = 100
	m.height = 30
	m.tab = 1
	m.filter = textinput.New()
	m.filter.SetValue("deploy")
	m.cursor = 0

	view := m.View()
	if view == "" {
		t.Errorf("filtered view empty")
	}
}

func TestDashboardUpdateWindowSize(t *testing.T) {
	m := newDashboardModel(loadDashboardData())
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if updated == nil {
		t.Errorf("Update returned nil model")
	}
}

func TestDashboardTickContinues(t *testing.T) {
	m := newDashboardModel(loadDashboardData())
	updated, cmd := m.Update(tickMsg(time.Now()))
	if updated == nil {
		t.Errorf("Update returned nil model on tick")
	}
	if cmd == nil {
		t.Errorf("Update returned nil cmd on tick")
	}
}

func TestDashboardQuit(t *testing.T) {
	m := newDashboardModel(loadDashboardData())
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if cmd == nil {
		t.Errorf("Update on q should return quit cmd")
	}
}

// TestPrintTUISnapshotDoesNotPanic verifies the non-interactive snapshot
// path doesn't crash.
func TestPrintTUISnapshotDoesNotPanic(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("printTUISnapshot panicked: %v", r)
		}
	}()
	if err := printTUISnapshot(); err != nil {
		t.Errorf("printTUISnapshot error: %v", err)
	}
}

func TestSignalLevel(t *testing.T) {
	cases := []struct {
		auth, manifest bool
		want           int
	}{
		{true, true, 4},
		{true, false, 3},
		{false, true, 2},
		{false, false, 1},
	}
	for _, c := range cases {
		if got := signalLevel(c.auth, c.manifest); got != c.want {
			t.Errorf("signalLevel(%v, %v) = %d, want %d", c.auth, c.manifest, got, c.want)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		in   time.Duration
		want string
	}{
		{0, "0s"},
		{5 * time.Second, "5s"},
		{65 * time.Second, "1m5s"},
		{3600 * time.Second, "1h0m0s"},
		{3665 * time.Second, "1h1m5s"},
	}
	for _, c := range cases {
		if got := formatDuration(c.in); got != c.want {
			t.Errorf("formatDuration(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCommandPaletteNonEmpty(t *testing.T) {
	cmds := defaultCommandPalette()
	if len(cmds) < 10 {
		t.Errorf("defaultCommandPalette should have >=10 entries, got %d", len(cmds))
	}
	for _, c := range cmds {
		if c.Cmd == "" || c.Desc == "" || c.Category == "" {
			t.Errorf("incomplete command entry: %+v", c)
		}
	}
}

func TestFilteredCommands(t *testing.T) {
	m := newDashboardModel(loadDashboardData())
	m.filter = textinput.New()

	all := m.filteredCommands()
	if len(all) != len(m.data.commands) {
		t.Errorf("empty filter should return all, got %d want %d", len(all), len(m.data.commands))
	}

	m.filter.SetValue("deploy")
	deploy := m.filteredCommands()
	if len(deploy) == 0 || len(deploy) >= len(all) {
		t.Errorf("deploy filter should narrow: got %d of %d", len(deploy), len(all))
	}
	for _, c := range deploy {
		if !strings.Contains(c.Cmd, "deploy") && !strings.Contains(c.Desc, "deploy") && !strings.Contains(c.Category, "deploy") {
			t.Errorf("filtered result %q doesn't match 'deploy'", c.Cmd)
		}
	}

	m.filter.SetValue("xyzzy")
	none := m.filteredCommands()
	if len(none) != 0 {
		t.Errorf("nonexistent filter should be empty, got %d", len(none))
	}
}

func TestActivityFeedSeeded(t *testing.T) {
	d := loadDashboardData()
	if len(d.activity) < 3 {
		t.Errorf("activity feed should be seeded with ≥3 entries, got %d", len(d.activity))
	}
}

func TestSplashAvailable(t *testing.T) {
	got := tui.Splash("test-version")
	if got == "" {
		t.Errorf("Splash returned empty")
	}
}
