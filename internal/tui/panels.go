package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// ── Panel border catalogue ───────────────────────────────────────────────────
//
// Three retro-hacker border styles used throughout the TUI:
//
//   BorderHacker   — sharp single-line, the workhorse "control panel"
//   BorderHeavy    — bold double-line, used for hero panels & splash
//   BorderPhantom  — ghost dotted, used for secondary / disabled panels
//
// Each border is paired with a foreground color so a panel can be themed
// without rebuilding the whole lipgloss tree at the call site.

type BorderKind int

const (
	BorderHacker BorderKind = iota
	BorderHeavy
	BorderPhantom
	BorderRounded
)

// Border returns a lipgloss.Border matching the requested style.
func Border(kind BorderKind) lipgloss.Border {
	switch kind {
	case BorderHeavy:
		return lipgloss.Border{
			Top:         "━",
			Bottom:      "━",
			Left:        "┃",
			Right:       "┃",
			TopLeft:     "┏",
			TopRight:    "┓",
			BottomLeft:  "┗",
			BottomRight: "┛",
		}
	case BorderPhantom:
		return lipgloss.Border{
			Top:         "┈",
			Bottom:      "┈",
			Left:        "┊",
			Right:       "┊",
			TopLeft:     "┌",
			TopRight:    "┐",
			BottomLeft:  "└",
			BottomRight: "┘",
		}
	case BorderRounded:
		return lipgloss.RoundedBorder()
	default: // BorderHacker
		return lipgloss.Border{
			Top:         "─",
			Bottom:      "─",
			Left:        "│",
			Right:       "│",
			TopLeft:     "╭",
			TopRight:    "╮",
			BottomLeft:  "╰",
			BottomRight: "╯",
		}
	}
}

// ── PanelOpts ────────────────────────────────────────────────────────────────
//
// PanelOpts describes a single bordered panel. Title is rendered into the
// top border as `╭─[ TITLE ]─────╮`. Width of 0 means "fit to content".
// Padding is applied uniformly (v,h).

type PanelOpts struct {
	Title       string
	Border      BorderKind
	BorderColor lipgloss.Color
	TitleColor  lipgloss.Color
	Width       int
	Height      int
	Padding     [2]int // vertical, horizontal
	Accent      string // glyph drawn inside the title bar (e.g. "◆")
}

// Panel returns a rendered panel string. Honors colorEnabled.
func Panel(opts PanelOpts, body string) string {
	if !colorEnabled {
		// Plain-text fallback: round-trip the same shape with ASCII only.
		return panelPlain(opts, body)
	}

	style := lipgloss.NewStyle().
		Border(Border(opts.Border)).
		BorderForeground(opts.BorderColor).
		Padding(opts.Padding[0], opts.Padding[1])

	if opts.Width > 0 {
		style = style.Width(opts.Width)
	}
	if opts.Height > 0 {
		style = style.Height(opts.Height)
	}

	titleStr := formatTitle(opts.Title, opts.Accent, opts.TitleColor)
	return style.Render(titleStr + "\n" + body)
}

// formatTitle builds `◆ TITLE ` with color, or ` TITLE ` plain.
func formatTitle(title, accent string, c lipgloss.Color) string {
	if title == "" {
		return ""
	}
	titleStyle := lipgloss.NewStyle().Foreground(c).Bold(true)
	if accent != "" {
		return lipgloss.NewStyle().Foreground(ColorMagenta).Render(" "+accent+" ") +
			titleStyle.Render(strings.ToUpper(title))
	}
	return titleStyle.Render(strings.ToUpper(title))
}

func panelPlain(opts PanelOpts, body string) string {
	width := opts.Width
	if width < 4 {
		width = 4
	}
	// compute from body if not specified
	if opts.Width == 0 {
		width = 0
		for _, l := range strings.Split(body, "\n") {
			if w := lipgloss.Width(l); w+4 > width {
				width = w + 4
			}
		}
		if t := len(opts.Title) + 6; t > width {
			width = t
		}
	}
	if width < 4 {
		width = 4
	}

	var b strings.Builder
	title := " " + strings.ToUpper(opts.Title) + " "
	if opts.Accent != "" {
		title = " " + opts.Accent + " " + title
	}
	inner := width - 2             // width minus corners
	rest := inner - len(title) - 1 // one prefix dash before the title
	if rest < 1 {
		// title too long for the panel — truncate it
		max := inner - 3
		if max < 1 {
			max = 1
		}
		title = title[:max]
		rest = inner - len(title) - 1
		if rest < 0 {
			rest = 0
		}
	}
	b.WriteString("╭")
	b.WriteString("─")
	b.WriteString(title)
	b.WriteString(strings.Repeat("─", rest))
	b.WriteString("╮")
	for _, l := range strings.Split(body, "\n") {
		// Compute pad against the *inner* width so we don't overflow.
		contentWidth := inner - 2 // subtract the two spaces inside the bars
		used := lipgloss.Width(l)
		padLen := contentWidth - used
		if padLen < 0 {
			padLen = 0
		}
		b.WriteString("\n│ " + l + strings.Repeat(" ", padLen) + " │")
	}
	b.WriteString("\n╰")
	b.WriteString(strings.Repeat("─", inner))
	b.WriteString("╯")
	return b.String()
}

// ── Section header ───────────────────────────────────────────────────────────
//
// `── TITLE ─────…` style section header. Used inside larger views to break
// up long bodies. Width=0 means "use the caller's terminal width".

func Section(title string, width int, color lipgloss.Color) string {
	if width < 20 {
		width = 60
	}
	bar := width - len(title) - 6
	if bar < 3 {
		bar = 3
	}
	if !colorEnabled {
		return "── " + strings.ToUpper(title) + " " + strings.Repeat("─", bar)
	}
	dimStyle := lipgloss.NewStyle().Foreground(ColorDim)
	titleStyle := lipgloss.NewStyle().Foreground(color).Bold(true)
	return dimStyle.Render("── ") +
		titleStyle.Render(strings.ToUpper(title)) +
		" " +
		dimStyle.Render(strings.Repeat("─", bar))
}

// ── Sparkline ────────────────────────────────────────────────────────────────
//
// Sparkline turns a slice of non-negative ints into an inline unicode
// sparkline using SparkBlocks. Empty input returns an empty string.

func Sparkline(values []int) string {
	if len(values) == 0 {
		return ""
	}
	max := 0
	for _, v := range values {
		if v > max {
			max = v
		}
	}
	if max == 0 {
		return strings.Repeat(SparkBlocks[0], len(values))
	}
	var b strings.Builder
	for _, v := range values {
		idx := (v * (len(SparkBlocks) - 1)) / max
		if idx < 0 {
			idx = 0
		}
		if idx >= len(SparkBlocks) {
			idx = len(SparkBlocks) - 1
		}
		b.WriteString(SparkBlocks[idx])
	}
	return b.String()
}

// SparklineColored renders a sparkline with a green→amber→red gradient
// based on each value's relative position (good = green, warn = amber).
func SparklineColored(values []int) string {
	if len(values) == 0 || !colorEnabled {
		return Sparkline(values)
	}
	max := 0
	for _, v := range values {
		if v > max {
			max = v
		}
	}
	if max == 0 {
		return Dim(strings.Repeat(SparkBlocks[0], len(values)))
	}
	var b strings.Builder
	for _, v := range values {
		idx := (v * (len(SparkBlocks) - 1)) / max
		if idx < 0 {
			idx = 0
		}
		if idx >= len(SparkBlocks) {
			idx = len(SparkBlocks) - 1
		}
		var c lipgloss.Color
		switch {
		case idx >= len(SparkBlocks)-2:
			c = ColorRed
		case idx >= len(SparkBlocks)/2:
			c = ColorAmber
		default:
			c = ColorNeon
		}
		b.WriteString(lipgloss.NewStyle().Foreground(c).Render(SparkBlocks[idx]))
	}
	return b.String()
}

// ── ProgressBar ──────────────────────────────────────────────────────────────
//
// ProgressBar renders `[████░░░░] 42%` with a colored fill. width is the
// total width of the bar (not counting brackets).

func ProgressBar(current, total, width int) string {
	if width < 4 {
		width = 10
	}
	if total <= 0 {
		total = 1
	}
	pct := current * 100 / total
	if pct > 100 {
		pct = 100
	}
	if pct < 0 {
		pct = 0
	}
	filled := (current * width) / total
	if filled > width {
		filled = width
	}
	if filled < 0 {
		filled = 0
	}
	bar := strings.Repeat(GlyphBarFull, filled) +
		strings.Repeat(GlyphBarEmpty, width-filled)

	if !colorEnabled {
		return "[" + bar + "] " + itoa(pct) + "%"
	}
	fillStyle := lipgloss.NewStyle().Foreground(ColorNeon)
	emptyStyle := lipgloss.NewStyle().Foreground(ColorFaint)
	pctStyle := lipgloss.NewStyle().Foreground(ColorCyan).Bold(true)
	return "[" + fillStyle.Render(strings.Repeat(GlyphBarFull, filled)) +
		emptyStyle.Render(strings.Repeat(GlyphBarEmpty, width-filled)) +
		"] " + pctStyle.Render(itoa(pct)+"%")
}

// itoa is a tiny zero-alloc int-to-string used by sparkline/progress helpers.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	negative := false
	if n < 0 {
		negative = true
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if negative {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// ── Signal strength bars ─────────────────────────────────────────────────────

func SignalBars(level int) string {
	// level 0-4
	switch {
	case level <= 0:
		return Dim(Signal0)
	case level == 1:
		return Amber(Signal1)
	case level == 2:
		return Cyan(Signal2)
	case level == 3:
		return Neon(Signal3)
	default:
		return Neon(SignalFull)
	}
}
