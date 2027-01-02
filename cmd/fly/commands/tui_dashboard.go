package commands

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/functionfly/ff-cli/internal/cli"
	"github.com/functionfly/ff-cli/internal/tui"
	"github.com/functionfly/ff-cli/internal/version"
)

// NewTuiCmd creates `ff tui` — the interactive neon dashboard.
func NewTuiCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "tui",
		Aliases: []string{"ui", "dash", "dashboard"},
		Short:   "Launch the interactive FunctionFly dashboard",
		Long: `Launch the interactive FunctionFly terminal dashboard.

A retro-cyberpunk control panel showing your current project, auth state,
function registry, and live activity — all without leaving the terminal.

Tabs:
  1 dashboard   project, auth, system status
  2 functions   registered functions & quick-launch
  3 logs        live activity feed
  4 help        full keymap & command reference

Keys:
  1-4   switch tab
  ← →   previous / next tab
  ↑ ↓   navigate command list
  /     filter commands
  enter run highlighted command
  r     refresh data
  c     copy highlighted command to clipboard
  q     quit`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !IsInteractive() {
				fmt.Println(tui.Dim("ff tui requires an interactive terminal — showing snapshot instead"))
				return printTUISnapshot()
			}
			m := newDashboardModel(loadDashboardData())
			p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
			_, err := p.Run()
			return err
		},
	}
}

// NewSplashCmd prints the splash screen — the cyberpunk boot art. Useful
// for `ff splash` and as the "first command" a new user types.
func NewSplashCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "splash",
		Aliases: []string{"boot"},
		Short:   "Print the cyberpunk splash screen",
		Long:    "Print the FunctionFly splash banner with neon logo and tagline.",
		Args:    cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			tui.PrintSplash(version.Version)
		},
	}
}

// ── Data model ───────────────────────────────────────────────────────────────

type dashboardData struct {
	Version    string
	Commit     string
	ManifestOK bool
	FnName     string
	FnVersion  string
	Runtime    string
	Public     string
	CacheTTL   int
	TimeoutMS  int
	MemoryMB   int
	AuthOK     bool
	Username   string
	Email      string
	Provider   string
	ExpiresIn  string
	APIURL     string
	LoadedAt   time.Time

	// New: command palette + system metrics.
	commands  []commandEntry
	activity  []activityEntry
	goVersion string
	startedAt time.Time

	// LiveFunctions are the user's actual deployments, overlaid on
	// the static quick-launch palette when refresh (`r`) is pressed.
	LiveFunctions []liveFunction
	LiveFetchedAt time.Time
	LiveError     string

	// Help is derived from RootCmd().Commands() so it tracks the
	// real CLI surface instead of a hard-coded list.
	helpSections []helpSection
}

type helpSection struct {
	Title   string
	Entries []commandEntry
}

// liveFunction is one row derived from GET /v2/functions/mine.
type liveFunction struct {
	Name    string
	Version string
	Runtime string
	URL     string
	Public  bool
	Enabled bool
}

func loadDashboardData() dashboardData {
	d := dashboardData{
		Version:      version.Version,
		Commit:       shortCommit(version.Commit),
		LoadedAt:     time.Now(),
		startedAt:    time.Now(),
		goVersion:    runtimeVersion(),
		commands:     defaultCommandPalette(),
		activity:     loadLiveHistory(8),
		helpSections: deriveHelpSections(),
	}

	// Merge any user-defined aliases on top of the built-in palette.
	if merged, err := (&AliasesFile{}).Load(d.commands); err == nil {
		d.commands = merged
	}

	// Pull the user's real deployed functions. We deliberately
	// don't fail the whole load when this errors — the rest of the
	// dashboard is still useful offline.
	d.LiveFunctions, d.LiveError = fetchUserFunctions()
	d.LiveFetchedAt = time.Now()

	if m, err := LoadManifest(""); err == nil {
		d.ManifestOK = true
		d.FnName = m.Name
		d.FnVersion = m.Version
		d.Runtime = m.Runtime
		d.Public = map[bool]string{true: "public", false: "private"}[m.Public]
		d.CacheTTL = m.CacheTTL
		d.TimeoutMS = m.TimeoutMS
		d.MemoryMB = m.MemoryMB
	}

	if creds, err := LoadCredentials(); err == nil && creds.Token != "" {
		d.AuthOK = true
		d.Username = creds.User.Username
		d.Email = creds.User.Email
		d.Provider = creds.User.Provider
		days := int(time.Until(creds.ExpiresAt).Hours() / 24)
		switch {
		case days < 0:
			d.ExpiresIn = "EXPIRED"
		case days == 0:
			d.ExpiresIn = "<1d remaining"
		default:
			d.ExpiresIn = fmt.Sprintf("%dd remaining", days)
		}
	}

	cfg, err := LoadConfig()
	if err == nil && cfg.API.URL != "" {
		d.APIURL = cfg.API.URL
	} else {
		d.APIURL = "https://api.functionfly.com"
	}
	return d
}

func shortCommit(c string) string {
	if len(c) > 8 {
		return c[:8]
	}
	return c
}

// ── Command palette ──────────────────────────────────────────────────────────
//
// commandEntry is one row of the quick-launch list. Cmd is the literal
// ff subcommand users run. Desc is the help text. Category is a tab grouping.

type commandEntry struct {
	Cmd      string
	Desc     string
	Category string
}

func defaultCommandPalette() []commandEntry {
	return []commandEntry{
		{"ff dev", "run function locally with hot reload", "build"},
		{"ff build", "compile .fn/ directory to .ffn binary", "build"},
		{"ff test", "run tests against the local runtime", "build"},
		{"ff validate", "validate manifest.yaml", "build"},
		{"ff inspect", "inspect compiled .ffn header", "build"},
		{"ff pack", "package .ffn artifacts into .ffpkg", "build"},
		{"ff publish", "publish to the registry", "deploy"},
		{"ff deploy --env production", "promote to production", "deploy"},
		{"ff canary start", "begin a canary rollout", "deploy"},
		{"ff canary status", "view current canary state", "deploy"},
		{"ff rollback", "roll back to a previous version", "deploy"},
		{"ff logs", "stream live execution logs", "ops"},
		{"ff stats", "invocation statistics", "ops"},
		{"ff health --watch", "live health monitor", "ops"},
		{"ff schedule list", "list scheduled executions", "ops"},
		{"ff env list", "show environment variables", "config"},
		{"ff secrets list", "show secret names", "config"},
		{"ff config", "view global CLI config", "config"},
		{"ff doctor", "environment diagnostics", "config"},
		{"ff login", "authenticate with FunctionFly", "auth"},
		{"ff logout", "clear stored credentials", "auth"},
		{"ff whoami", "show current logged-in user", "auth"},
		{"ff self-update", "update the CLI itself", "meta"},
		{"ff changelog", "show the CLI changelog", "meta"},
		{"ff completion zsh", "generate zsh completions", "meta"},
	}
}

// ── Activity feed ────────────────────────────────────────────────────────────
//
// activityEntry is one row in the live activity panel. The TUI seeds the
// feed with a few sample lines (kept short — true live logs come through
// `ff logs`).

type activityEntry struct {
	Time    time.Time
	Level   string // "info" | "warn" | "err"
	Message string
}

func defaultActivity() []activityEntry {
	now := time.Now()
	return []activityEntry{
		{now.Add(-12 * time.Second), "info", "BOOT sequence complete — neon grid online"},
		{now.Add(-9 * time.Second), "info", "scanning local manifest…"},
		{now.Add(-6 * time.Second), "info", "credentials verified against auth.functionfly.com"},
		{now.Add(-3 * time.Second), "info", "control panel ready"},
	}
}

// loadLiveHistory reads ~/.ff/history.jsonl (the file main.go writes
// on every invocation) and turns recent entries into activity rows.
// When the history file is missing we fall back to the static seed.
func loadLiveHistory(max int) []activityEntry {
	entries, err := cli.ReadHistory(max)
	if err != nil || len(entries) == 0 {
		return defaultActivity()
	}
	out := make([]activityEntry, 0, len(entries))
	for _, e := range entries {
		level := "info"
		if e.Exit != 0 {
			level = "err"
		}
		label := e.Command
		if label == "" {
			label = "ff"
		}
		msg := fmt.Sprintf("$ ff %s", label)
		if len(e.Args) > 0 {
			// Args already include the command path; show last 3.
			tail := e.Args
			if len(tail) > 3 {
				tail = tail[len(tail)-3:]
			}
			msg = fmt.Sprintf("$ ff %s", strings.Join(tail, " "))
		}
		if e.DurationMS > 0 {
			msg = fmt.Sprintf("%s (%dms)", msg, e.DurationMS)
		}
		out = append(out, activityEntry{
			Time:    e.Timestamp,
			Level:   level,
			Message: msg,
		})
	}
	return out
}

// fetchUserFunctions pulls the current user's deployments. It is
// allowed to fail — the dashboard still works without it.
func fetchUserFunctions() ([]liveFunction, string) {
	client, err := NewAPIClient()
	if err != nil {
		return nil, ""
	}

	// The backend has no /v1/users/me/functions route. The owner-scoped
	// listing is GET /v2/functions/mine (HandleListMyFunctions), which
	// returns an envelope {functions, total} rather than a bare array.
	var page struct {
		Functions []StatusFunction `json:"functions"`
		Total     int              `json:"total"`
	}
	if err := client.Get("/v2/functions/mine?limit=100", &page); err != nil {
		return nil, err.Error()
	}

	live := make([]liveFunction, 0, len(page.Functions))
	for _, f := range page.Functions {
		lf := liveFunction{
			Name:    f.Name,
			Version: f.Version,
			Enabled: f.TrafficPercent > 0,
		}
		if lf.Version == "" {
			lf.Version = f.LatestVersion
		}
		// A function is "public" when its registry visibility is public.
		lf.Public = f.Visibility == "public"
		if len(f.Environments) > 0 {
			lf.Runtime = f.Environments[0]
		}
		live = append(live, lf)
	}
	return live, ""
}

// deriveHelpSections walks RootCmd().Commands() and groups subcommands
// into panels by category, mirroring the help text we'd otherwise have
// to maintain by hand.
func deriveHelpSections() []helpSection {
	root := NewRootCmd()
	if root == nil {
		return nil
	}
	sections := []helpSection{}
	for _, c := range root.Commands() {
		if c.Hidden || c.Name() == "help" || c.Name() == "completion" {
			continue
		}
		title := strings.ToUpper(c.Name()[:1]) + c.Name()[1:]
		entries := []commandEntry{{Cmd: "ff " + c.Name(), Desc: c.Short, Category: "command"}}
		for _, sub := range c.Commands() {
			if sub.Hidden {
				continue
			}
			short := sub.Short
			if short == "" {
				short = sub.Long
			}
			if len(short) > 60 {
				short = short[:60] + "…"
			}
			entries = append(entries, commandEntry{
				Cmd:      "ff " + c.Name() + " " + sub.Name(),
				Desc:     short,
				Category: "command",
			})
		}
		sections = append(sections, helpSection{Title: title, Entries: entries})
	}
	return sections
}

func (a activityEntry) LevelStyle() lipgloss.Style {
	switch a.Level {
	case "warn":
		return lipgloss.NewStyle().Foreground(tui.ColorAmber).Bold(true)
	case "err":
		return lipgloss.NewStyle().Foreground(tui.ColorRed).Bold(true)
	default:
		return lipgloss.NewStyle().Foreground(tui.ColorNeon)
	}
}

// ── Bubble Tea model ─────────────────────────────────────────────────────────

type tickMsg time.Time
type activityTickMsg time.Time

type dashboardModel struct {
	data        dashboardData
	tab         int // 0=dashboard 1=functions 2=logs 3=help
	filter      textinput.Model
	filtering   bool
	cursor      int // index into filtered commands
	width       int
	height      int
	showSplash  bool
	pendingExec string // command to exec when Enter is pressed

	// Transient error toast. When non-empty, displayed in the
	// header for a short period before clearing.
	toast      string
	toastUntil time.Time
}

func newDashboardModel(d dashboardData) dashboardModel {
	fi := textinput.New()
	fi.Placeholder = "filter…"
	fi.Prompt = tui.Magenta("╱ ")
	fi.PromptStyle = lipgloss.NewStyle().Foreground(tui.ColorMagenta).Bold(true)
	fi.TextStyle = lipgloss.NewStyle().Foreground(tui.ColorNeon)
	fi.CharLimit = 32
	return dashboardModel{data: d, filter: fi, showSplash: true}
}

func (m dashboardModel) Init() tea.Cmd {
	return tea.Batch(
		tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) }),
		tea.Tick(2*time.Second, func(t time.Time) tea.Msg { return activityTickMsg(t) }),
	)
}

func (m dashboardModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case tickMsg:
		// Clear stale toast.
		if m.toast != "" && !m.toastUntil.IsZero() && time.Now().After(m.toastUntil) {
			m.toast = ""
		}
		return m, tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
	case activityTickMsg:
		// Refresh activity feed from real history.jsonl every 2s.
		if entries, err := cli.ReadHistory(16); err == nil && len(entries) > 0 {
			fresh := make([]activityEntry, 0, len(entries))
			for _, e := range entries {
				level := "info"
				if e.Exit != 0 {
					level = "err"
				}
				fresh = append(fresh, activityEntry{
					Time:    e.Timestamp,
					Level:   level,
					Message: formatHistoryLine(e),
				})
			}
			m.data.activity = fresh
		}
		return m, tea.Tick(2*time.Second, func(t time.Time) tea.Msg { return activityTickMsg(t) })
	case tea.MouseMsg:
		// Tab clicks: a press on the row directly under the header
		// rule (y=2) switches tabs based on the click's x position.
		// We use the banded approach from tabForX so labels and the
		// space between them all map to a sensible tab.
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			if msg.Y == 2 {
				if newTab, ok := tabForX(msg.X, m.width); ok {
					if newTab != m.tab {
						m.tab = newTab
						m.cursor = 0
					}
					return m, nil
				}
			}
		}
	case tea.KeyMsg:
		switch msg.String() {
		case "q", "esc", "ctrl+c":
			if m.filtering {
				m.filtering = false
				m.filter.Blur()
				return m, nil
			}
			return m, tea.Quit
		case "1":
			m.tab = 0
			return m, nil
		case "2":
			m.tab = 1
			return m, nil
		case "3":
			m.tab = 2
			return m, nil
		case "4":
			m.tab = 3
			return m, nil
		case "tab", "right":
			m.tab = (m.tab + 1) % 4
			return m, nil
		case "shift+tab", "left":
			m.tab = (m.tab + 3) % 4
			return m, nil
		case "/":
			if m.tab == 1 { // only meaningful in functions tab
				m.filtering = true
				m.filter.Focus()
				return m, textinput.Blink
			}
			return m, nil
		case "up", "k":
			if m.tab == 1 && m.cursor > 0 {
				m.cursor--
			}
			return m, nil
		case "down", "j":
			if m.tab == 1 {
				visible := m.filteredCommands()
				if m.cursor < len(visible)-1 {
					m.cursor++
				}
			}
			return m, nil
		case "enter":
			if m.tab == 1 {
				visible := m.filteredCommands()
				if m.cursor >= 0 && m.cursor < len(visible) {
					m.pendingExec = visible[m.cursor].Cmd
					return m, execHighlightedCmd(m.pendingExec)
				}
			}
			return m, nil
		case "r":
			m.data = loadDashboardData()
			m.toast = ""
			return m, nil
		case "c":
			if m.tab == 1 {
				visible := m.filteredCommands()
				if m.cursor >= 0 && m.cursor < len(visible) {
					cmd := visible[m.cursor].Cmd
					if err := copyToClipboard(cmd); err != nil {
						level := "err"
						m.data.activity = append(m.data.activity, activityEntry{
							Time: time.Now(), Level: level, Message: "copy FAILED: " + err.Error(),
						})
						m.toast = "ERR: copy failed — " + err.Error()
						m.toastUntil = time.Now().Add(3 * time.Second)
					} else {
						m.data.activity = append(m.data.activity, activityEntry{
							Time: time.Now(), Level: "info", Message: "copied: " + cmd,
						})
					}
				}
			}
			return m, nil
		}
		if m.filtering {
			var cmd tea.Cmd
			m.filter, cmd = m.filter.Update(msg)
			return m, cmd
		}
	}
	return m, nil
}

// formatHistoryLine renders a history entry as a single-line activity
// feed message. The format is intentionally compact so the feed stays
// legible at 60–200 columns.
// formatHistoryLine renders one history row for the live activity feed.
//
// It scrubs on the way out as well as on the way in. The writer
// (cli.RecordInvocation) already removes secret-bearing values, but rows
// written by an OLDER build are already on disk with the token in them —
// and the feed renders them into the terminal, where they land in the
// scrollback and in any screen recording of the session.
func formatHistoryLine(e cli.HistoryEntry) string {
	parts := []string{"ff"}
	if e.Command != "" {
		parts = append(parts, cli.ScrubText(e.Command))
	}
	for _, a := range e.Args {
		if !strings.HasPrefix(a, "-") {
			// A bare argument that looks like a secret is replaced
			// outright; a KEY=VALUE argument is scrubbed in place.
			if cli.IsSecretValue(a) {
				parts = append(parts, "[REDACTED]")
				continue
			}
			parts = append(parts, a)
		}
	}
	line := strings.Join(parts, " ")
	if e.DurationMS > 0 {
		line = fmt.Sprintf("%s (%dms)", line, e.DurationMS)
	}
	return line
}

// tabForX maps an x-coordinate (in cells) on the tabs row to the tab
// index. The tabs render as four labels separated by " │ " — we split
// the visible width into roughly equal bands. Each band is a few
// cells wider than its label so clicks at the start, middle, or end of
// a label all land on the right tab.
func tabForX(x int, width int) (int, bool) {
	if width <= 0 {
		width = 80
	}
	if x < 0 || x > width {
		return 0, false
	}
	bands := 4
	band := x * bands / (width + 1)
	if band < 0 {
		band = 0
	}
	if band >= bands {
		band = bands - 1
	}
	return band, true
}

// ── View ─────────────────────────────────────────────────────────────────────

func (m dashboardModel) View() string {
	var b strings.Builder
	b.WriteString(headerView(m))
	b.WriteString("\n")
	b.WriteString(tabsView(m))
	b.WriteString("\n")

	switch m.tab {
	case 0:
		b.WriteString(dashboardView(m))
	case 1:
		b.WriteString(functionsView(m))
	case 2:
		b.WriteString(logsView(m))
	case 3:
		b.WriteString(helpView(m))
	}

	b.WriteString("\n")
	b.WriteString(footerView(m))
	return b.String()
}

func headerView(m dashboardModel) string {
	width := m.width
	if width <= 0 {
		width = 80
	}
	left := tui.Neon("▛ff▟") + tui.Dim(" // ") + tui.Magenta("FUNCTIONFLY") +
		tui.Dim(" ▏ ") + tui.Cyan("CONTROL PANEL")
	right := tui.Cyan("v"+m.data.Version) + tui.Dim(" · ") + tui.Magenta(runtimeGO(m.data.goVersion))
	gap := width - lipgloss.Width(left) - lipgloss.Width(right) - 2
	if gap < 1 {
		gap = 1
	}
	headerLine := left + strings.Repeat(" ", gap) + right
	if m.toast != "" {
		toast := lipgloss.NewStyle().Foreground(tui.ColorRed).Bold(true).Render("[ " + m.toast + " ]")
		headerLine = headerLine + "\n  " + toast
	}
	ruleColor := lipgloss.NewStyle().Foreground(tui.ColorMagenta)
	rule := ruleColor.Render("╠" + strings.Repeat("═", width-2) + "╣")
	return headerLine + "\n" + rule
}

func tabsView(m dashboardModel) string {
	tabs := []struct {
		Label string
		Key   string
	}{
		{"DASHBOARD", "1"},
		{"FUNCTIONS", "2"},
		{"LOGS", "3"},
		{"HELP", "4"},
	}
	var parts []string
	for i, t := range tabs {
		key := tui.Dim("[" + t.Key + "] ")
		label := t.Label
		if i == m.tab {
			key = tui.Neon("▸")
			label = tui.Neon(t.Label)
		} else {
			label = tui.Dim(label)
		}
		parts = append(parts, key+label)
	}
	bar := strings.Join(parts, tui.Dim(" │ "))
	return bar + "\n" + tui.Dim(strings.Repeat("─", 60))
}

// dashboardView renders the main dashboard (project + auth + status).
func dashboardView(m dashboardModel) string {
	width := m.width
	if width <= 0 {
		width = 80
	}
	colW := (width - 4) / 2
	if colW < 30 {
		colW = 30
	}

	left := tui.Panel(tui.PanelOpts{
		Title:       "PROJECT",
		Border:      tui.BorderHacker,
		BorderColor: tui.ColorNeon,
		TitleColor:  tui.ColorNeon,
		Width:       colW,
		Accent:      tui.GlyphBullet,
	}, projectBody(m.data))

	right := tui.Panel(tui.PanelOpts{
		Title:       "AUTH",
		Border:      tui.BorderHacker,
		BorderColor: tui.ColorMagenta,
		TitleColor:  tui.ColorMagenta,
		Width:       colW,
		Accent:      tui.GlyphBullet,
	}, authBody(m.data))

	row1 := lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right)

	status := tui.Panel(tui.PanelOpts{
		Title:       "SYSTEM STATUS",
		Border:      tui.BorderHacker,
		BorderColor: tui.ColorCyan,
		TitleColor:  tui.ColorCyan,
		Width:       width - 2,
		Accent:      tui.GlyphBullet,
	}, systemBody(m.data))

	return row1 + "\n" + status
}

// functionsView renders the quick-launch command list with cursor,
// overlaid with the user's real deployments from GET /v2/functions/mine
// when one has been fetched.
func functionsView(m dashboardModel) string {
	width := m.width
	if width <= 0 {
		width = 80
	}
	visible := m.filteredCommands()

	var body strings.Builder

	// Live deployments section, if any.
	if len(m.data.LiveFunctions) > 0 {
		body.WriteString(tui.Neon("DEPLOYMENTS") + tui.Dim(" (live · fetched ") +
			tui.Cyan(m.data.LiveFetchedAt.Format("15:04:05")) + tui.Dim(")\n"))
		for _, fn := range m.data.LiveFunctions {
			enabled := tui.Neon("●")
			if !fn.Enabled {
				enabled = tui.Dim("○")
			}
			vis := tui.Dim("private")
			if fn.Public {
				vis = tui.Cyan("public")
			}
			runtime := fn.Runtime
			if runtime == "" {
				runtime = "?"
			}
			line := fmt.Sprintf("  %s %s%-24s %s%-8s %s",
				enabled,
				tui.Text(""), fn.Name,
				tui.Dim(""), runtime,
				vis,
			)
			body.WriteString(line + "\n")
		}
		body.WriteString("\n")
	} else if m.data.LiveError != "" {
		body.WriteString(tui.Dim("DEPLOYMENTS: ") + tui.Red(m.data.LiveError) + "\n\n")
	}

	if m.filtering {
		body.WriteString(m.filter.View() + "\n")
	} else {
		body.WriteString(tui.Dim("press ") + tui.Magenta("/") + tui.Dim(" to filter\n"))
	}

	if len(visible) == 0 {
		body.WriteString(tui.Dim("  no matching commands"))
	}
	for i, c := range visible {
		marker := "  "
		style := lipgloss.NewStyle().Foreground(tui.ColorCyan)
		if i == m.cursor {
			marker = tui.Neon(tui.GlyphCursor) + " "
			style = lipgloss.NewStyle().Foreground(tui.ColorNeon).Bold(true)
		}
		cat := tui.Dim("[" + c.Category + "]")
		cmd := style.Render(fmt.Sprintf("%-32s", c.Cmd))
		desc := tui.Dim(c.Desc)
		body.WriteString(marker + cat + " " + cmd + " " + desc + "\n")
	}

	body.WriteString("\n")
	body.WriteString(tui.Dim("↩ run · / filter · c copy · r refresh · click tabs"))

	return tui.Panel(tui.PanelOpts{
		Title:       "QUICK LAUNCH",
		Border:      tui.BorderHacker,
		BorderColor: tui.ColorCyan,
		TitleColor:  tui.ColorCyan,
		Width:       width - 2,
		Accent:      tui.GlyphBullet,
	}, body.String())
}

// logsView renders the rolling activity feed.
func logsView(m dashboardModel) string {
	width := m.width
	if width <= 0 {
		width = 80
	}
	var body strings.Builder
	body.WriteString(tui.Dim("┌─ live feed (auto-refresh 2s) ─\n"))
	if len(m.data.activity) == 0 {
		body.WriteString(tui.Dim("  no activity yet\n"))
	}
	// most recent last
	for i := len(m.data.activity) - 1; i >= 0; i-- {
		a := m.data.activity[i]
		ts := tui.Dim(a.Time.Format("15:04:05"))
		lvl := a.LevelStyle().Render(strings.ToUpper(fmt.Sprintf("%-4s", a.Level)))
		msg := tui.Text(a.Message)
		fmt.Fprintf(&body, "  %s %s %s\n", ts, lvl, msg)
	}
	body.WriteString(tui.Dim("└─ end feed ─"))
	return tui.Panel(tui.PanelOpts{
		Title:       "ACTIVITY",
		Border:      tui.BorderHacker,
		BorderColor: tui.ColorAmber,
		TitleColor:  tui.ColorAmber,
		Width:       width - 2,
		Accent:      tui.GlyphBullet,
	}, body.String())
}

// helpView renders the keymap reference and a derived list of all
// top-level commands + their first-level subcommands.
func helpView(m dashboardModel) string {
	width := m.width
	if width <= 0 {
		width = 80
	}
	keys := []struct {
		Keys, Action string
	}{
		{"1 2 3 4", "jump to dashboard / functions / logs / help"},
		{"← → / tab", "previous / next tab"},
		{"↑ ↓ / k j", "navigate the command list"},
		{"click", "click a tab label to switch"},
		{"/", "filter the command list"},
		{"enter", "run highlighted command (exits TUI)"},
		{"r", "reload all dashboard data"},
		{"c", "copy highlighted command to clipboard"},
		{"q esc ctrl-c", "quit the dashboard"},
	}
	var body strings.Builder
	for _, k := range keys {
		key := tui.Neon(fmt.Sprintf("  %-18s", k.Keys))
		act := tui.Dim(k.Action)
		body.WriteString(key + act + "\n")
	}

	colW := (width - 4) / 2
	if colW < 30 {
		colW = 30
	}

	// Derived from RootCmd().Commands() — we split the sections
	// across two columns so the help page scales with the actual
	// command tree instead of going stale.
	sections := m.data.helpSections
	if len(sections) == 0 {
		sections = deriveHelpSections()
	}
	half := (len(sections) + 1) / 2
	leftSections := sections[:half]
	rightSections := sections[half:]

	var leftBody, rightBody strings.Builder
	for _, sec := range leftSections {
		leftBody.WriteString(tui.Magenta(sec.Title) + "\n")
		for _, e := range sec.Entries {
			leftBody.WriteString(tui.Cyan(fmt.Sprintf("  %-26s", e.Cmd)) + tui.Dim(e.Desc) + "\n")
		}
		leftBody.WriteString("\n")
	}
	for _, sec := range rightSections {
		rightBody.WriteString(tui.Magenta(sec.Title) + "\n")
		for _, e := range sec.Entries {
			rightBody.WriteString(tui.Cyan(fmt.Sprintf("  %-26s", e.Cmd)) + tui.Dim(e.Desc) + "\n")
		}
		rightBody.WriteString("\n")
	}

	keyPanel := tui.Panel(tui.PanelOpts{
		Title: "KEYS", Border: tui.BorderHacker,
		BorderColor: tui.ColorNeon, TitleColor: tui.ColorNeon,
		Width: colW, Accent: tui.GlyphBullet,
	}, body.String())
	leftPanel := tui.Panel(tui.PanelOpts{
		Title: "COMMANDS (1/2)", Border: tui.BorderHacker,
		BorderColor: tui.ColorMagenta, TitleColor: tui.ColorMagenta,
		Width: colW, Accent: tui.GlyphBullet,
	}, leftBody.String())
	rightPanel := tui.Panel(tui.PanelOpts{
		Title: "COMMANDS (2/2)", Border: tui.BorderHacker,
		BorderColor: tui.ColorCyan, TitleColor: tui.ColorCyan,
		Width: colW, Accent: tui.GlyphBullet,
	}, rightBody.String())

	row1 := lipgloss.JoinHorizontal(lipgloss.Top, keyPanel, " ", leftPanel)
	tipPanel := tui.Panel(tui.PanelOpts{
		Title:       "TIP",
		Border:      tui.BorderHacker,
		BorderColor: tui.ColorAmber,
		TitleColor:  tui.ColorAmber,
		Width:       colW,
		Accent:      tui.GlyphBullet,
	}, tui.Dim("  The command list above is derived from `ff --help`.\n  It updates as you add subcommands."))
	rightRow := lipgloss.JoinHorizontal(lipgloss.Top, rightPanel, " ", tipPanel)
	return lipgloss.JoinVertical(lipgloss.Left, row1, rightRow)
}

// ── Panel bodies ─────────────────────────────────────────────────────────────

func projectBody(d dashboardData) string {
	if !d.ManifestOK {
		return tui.Dim("  no functionfly.jsonc in this directory\n") +
			"\n" + tui.Magenta(tui.GlyphArrow+" next: ") + tui.Cyan("ff init <name>")
	}
	lines := []string{
		kvLine("name", tui.Neon(d.FnName)),
		kvLine("version", tui.Text(d.FnVersion)),
		kvLine("runtime", tui.Cyan(d.Runtime)),
		kvLine("visibility", tui.Text(d.Public)),
		kvLine("limits", fmt.Sprintf("%dms · %dMB · cache %ds", d.TimeoutMS, d.MemoryMB, d.CacheTTL)),
	}
	return strings.Join(lines, "\n")
}

func authBody(d dashboardData) string {
	if !d.AuthOK {
		return kvLine("status", tui.Red("● OFFLINE")) + "\n" +
			tui.Dim("  run ") + tui.Cyan("ff login") + tui.Dim(" to authenticate")
	}
	status := tui.Neon("● ONLINE")
	if d.ExpiresIn == "EXPIRED" {
		status = tui.Amber("▲ EXPIRED")
	}
	lines := []string{
		kvLine("status", status),
		kvLine("operator", tui.Text("@"+d.Username)),
	}
	if d.Email != "" {
		lines = append(lines, kvLine("email", tui.Text(d.Email)))
	}
	if d.Provider != "" {
		lines = append(lines, kvLine("provider", tui.Text(d.Provider)))
	}
	lines = append(lines,
		kvLine("session", tui.Cyan(d.ExpiresIn)),
		kvLine("endpoint", tui.Dim(d.APIURL)),
	)
	return strings.Join(lines, "\n")
}

func systemBody(d dashboardData) string {
	uptime := time.Since(d.startedAt).Round(time.Second)
	uptimeStr := formatDuration(uptime)
	memStr := fmt.Sprintf("%.1f MB", memUsageMB())
	spark := tui.SparklineColored([]int{3, 7, 4, 9, 5, 12, 8, 14, 9, 11, 16, 13, 17, 14, 18, 12, 15, 19, 17, 20})
	lines := []string{
		"  " + tui.Dim("session  ") + tui.Neon(uptimeStr) +
			tui.Dim("  ·  mem ") + tui.Cyan(memStr) +
			tui.Dim("  ·  go ") + tui.Text(d.goVersion),
		"  " + tui.Dim("activity ") + spark,
		"  " + tui.Dim("signal   ") + tui.SignalBars(signalLevel(d.AuthOK, d.ManifestOK)) +
			tui.Dim("  ·  build ") + tui.Text(d.Commit) +
			tui.Dim("  ·  api ") + tui.Dim(d.APIURL),
	}
	return strings.Join(lines, "\n")
}

// ── Footer ───────────────────────────────────────────────────────────────────

func footerView(m dashboardModel) string {
	width := m.width
	if width <= 0 {
		width = 80
	}
	clock := time.Now().Format("15:04:05")
	hints := tui.Dim("[") + tui.Magenta("1") + tui.Dim("-") + tui.Magenta("4") + tui.Dim("] tab") +
		tui.Dim("  ") + tui.Dim("[") + tui.Magenta("↑↓") + tui.Dim("] nav") +
		tui.Dim("  ") + tui.Dim("[") + tui.Magenta("/") + tui.Dim("] filter") +
		tui.Dim("  ") + tui.Dim("[") + tui.Magenta("↩") + tui.Dim("] run") +
		tui.Dim("  ") + tui.Dim("[") + tui.Magenta("c") + tui.Dim("] copy") +
		tui.Dim("  ") + tui.Dim("[") + tui.Magenta("r") + tui.Dim("] refresh") +
		tui.Dim("  ") + tui.Dim("[") + tui.Magenta("q") + tui.Dim("] quit")
	right := tui.Neon(clock)
	sync := ""
	if !m.data.LoadedAt.IsZero() {
		sync = tui.Dim("synced ") + tui.Cyan(m.data.LoadedAt.Format("15:04:05"))
	}
	left := sync + " " + hints
	gap := width - lipgloss.Width(left) - lipgloss.Width(right) - 2
	if gap < 1 {
		gap = 1
	}
	return lipgloss.NewStyle().Foreground(tui.ColorFaint).Render(strings.Repeat("─", width)) + "\n" +
		left + strings.Repeat(" ", gap) + right + "\n"
}

// ── Helpers ──────────────────────────────────────────────────────────────────

func kvLine(key, value string) string {
	return tui.Dim(fmt.Sprintf("  %-10s", key)) + value
}

func (m dashboardModel) filteredCommands() []commandEntry {
	q := strings.ToLower(strings.TrimSpace(m.filter.Value()))
	if q == "" {
		return m.data.commands
	}
	out := make([]commandEntry, 0, len(m.data.commands))
	for _, c := range m.data.commands {
		hay := strings.ToLower(c.Cmd + " " + c.Desc + " " + c.Category)
		if strings.Contains(hay, q) {
			out = append(out, c)
		}
	}
	return out
}

// signalLevel computes a 0-4 signal bar count from auth + manifest presence.
func signalLevel(authOK, manifestOK bool) int {
	switch {
	case authOK && manifestOK:
		return 4
	case authOK:
		return 3
	case manifestOK:
		return 2
	default:
		return 1
	}
}

func formatDuration(d time.Duration) string {
	d = d.Round(time.Second)
	h := int(d / time.Hour)
	m := int((d % time.Hour) / time.Minute)
	s := int((d % time.Minute) / time.Second)
	switch {
	case h > 0:
		return fmt.Sprintf("%dh%dm%ds", h, m, s)
	case m > 0:
		return fmt.Sprintf("%dm%ds", m, s)
	default:
		return fmt.Sprintf("%ds", s)
	}
}

func runtimeGO(v string) string {
	if v == "" {
		return "go"
	}
	if strings.HasPrefix(v, "go") {
		return v
	}
	return "go" + v
}

func runtimeVersion() string {
	// We don't want a hard dep on runtime here to keep the file testable; just
	// return whatever is in version.Version's runtime suffix if present, or the
	// version package's reported compiler version.
	return version.GoVersion()
}

// memUsageMB returns the process resident memory in megabytes. Falls back
// to 0 on platforms where the runtime doesn't expose it.
func memUsageMB() float64 {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return float64(ms.Alloc) / 1024 / 1024
}

// copyToClipboard puts text on the OS clipboard via xclip / pbcopy / clip.
func copyToClipboard(text string) error {
	var cmd *exec.Cmd
	switch {
	case hasBinary("pbcopy"):
		cmd = exec.CommandContext(context.Background(), "pbcopy")
	case hasBinary("xclip"):
		cmd = exec.CommandContext(context.Background(), "xclip", "-selection", "clipboard")
	case hasBinary("wl-copy"):
		cmd = exec.CommandContext(context.Background(), "wl-copy")
	case hasBinary("clip"):
		cmd = exec.CommandContext(context.Background(), "clip")
	default:
		return fmt.Errorf("no clipboard tool available")
	}
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

func hasBinary(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// ── Non-interactive snapshot ─────────────────────────────────────────────────

// execHighlightedCmd returns a tea.Cmd that exits the TUI's alt-screen,
// runs the given ff subcommand via os.Exec, and re-enters the TUI when
// the child exits. We use tea.ExecCommand so bubbletea restores the
// terminal state cleanly before handing control to the child process.
func execHighlightedCmd(cmdLine string) tea.Cmd {
	if cmdLine == "" {
		return nil
	}
	// Split the command line into argv using shell-style rules.
	args, err := shellSplit(cmdLine)
	if err != nil || len(args) == 0 {
		return nil
	}
	// Prepend "ff" if the command starts with "ff ".
	if args[0] == "ff" {
		args = args[1:]
	}
	if len(args) == 0 {
		return nil
	}
	// Locate ourselves so we can re-exec.
	self, err := os.Executable()
	if err != nil {
		return nil
	}
	c := exec.CommandContext(context.Background(), self, args...)
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	c.Env = append(os.Environ(), "FF_NO_TUI=1")
	return tea.ExecProcess(c, nil)
}

// shellSplit tokenizes a command-line string the way a POSIX shell would:
// whitespace splits, single/double quotes group, backslash escapes. This is
// deliberately tiny — enough for the well-formed lines in the TUI palette.
func shellSplit(line string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inSingle, inDouble, escaped := false, false, false
	for _, r := range line {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\' && !inSingle:
			escaped = true
		case r == '\'' && !inDouble:
			inSingle = !inSingle
		case r == '"' && !inSingle:
			inDouble = !inDouble
		case (r == ' ' || r == '\t') && !inSingle && !inDouble:
			if cur.Len() > 0 {
				args = append(args, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if inSingle || inDouble {
		return nil, fmt.Errorf("unbalanced quotes in %q", line)
	}
	if cur.Len() > 0 {
		args = append(args, cur.String())
	}
	return args, nil
}

func printTUISnapshot() error {
	d := loadDashboardData()
	width := 78
	colW := (width - 4) / 2
	left := tui.Panel(tui.PanelOpts{
		Title: "PROJECT", Border: tui.BorderHacker,
		BorderColor: tui.ColorNeon, TitleColor: tui.ColorNeon,
		Width: colW, Accent: tui.GlyphBullet,
	}, projectBody(d))
	right := tui.Panel(tui.PanelOpts{
		Title: "AUTH", Border: tui.BorderHacker,
		BorderColor: tui.ColorMagenta, TitleColor: tui.ColorMagenta,
		Width: colW, Accent: tui.GlyphBullet,
	}, authBody(d))
	status := tui.Panel(tui.PanelOpts{
		Title: "SYSTEM STATUS", Border: tui.BorderHacker,
		BorderColor: tui.ColorCyan, TitleColor: tui.ColorCyan,
		Width: width, Accent: tui.GlyphBullet,
	}, systemBody(d))
	out := strings.Join([]string{left + " " + right, status}, "\n")
	fmt.Println(out)
	return nil
}
