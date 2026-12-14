// Package tui implements the retro-hacker / cyberpunk terminal UI theme for
// the ff CLI: a neon color palette, ASCII banner, glyph constants, and
// semantic output helpers shared by every command.
//
// All helpers respect NO_COLOR / FF_NO_COLOR / TERM=dumb and automatically
// fall back to plain text on non-color terminals and in JSON output mode.
package tui

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// ── Neon palette ─────────────────────────────────────────────────────────────

var (
	ColorNeon    = lipgloss.Color("#00FF9C") // matrix green — primary accent
	ColorCyan    = lipgloss.Color("#00E5FF") // electric cyan — info / links
	ColorMagenta = lipgloss.Color("#FF2E88") // hot pink — highlights
	ColorPurple  = lipgloss.Color("#B967FF") // violet — secondary accent
	ColorAmber   = lipgloss.Color("#FFB000") // amber — warnings
	ColorRed     = lipgloss.Color("#FF3355") // laser red — errors
	ColorText    = lipgloss.Color("#C8D3E0") // pale blue-white body text
	ColorDim     = lipgloss.Color("#5C6B7A") // muted slate — secondary text
	ColorFaint   = lipgloss.Color("#2A3540") // near-black grid lines
)

// ── Glyphs ───────────────────────────────────────────────────────────────────
//
// Status / state glyphs (OK / Fail / Warn / Info / Arrow / Bullet / Cursor)
// live in glyphs.go. This file used to declare them here; they were moved
// to the dedicated glyph catalogue so the rest of the package has a single
// place to look for unicode primitives.

// ── Color detection ──────────────────────────────────────────────────────────

var colorEnabled = detectColor(os.Stdout)

// SetOutput redirects theme detection to a different writer (used by tests).
func SetOutput(w io.Writer) { colorEnabled = detectColor(w) }

// ColorEnabled reports whether ANSI styling will be emitted.
func ColorEnabled() bool { return colorEnabled }

func detectColor(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("NO_COLOR"))); v != "" && v != "0" && v != "false" {
		return false
	}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("FF_NO_COLOR"))); v != "" && v != "0" && v != "false" {
		return false
	}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("TERM"))); v == "dumb" {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

// paint renders s with the given lipgloss style, or returns it untouched when
// colors are disabled.
func paint(style lipgloss.Style, s string) string {
	if !colorEnabled {
		return s
	}
	return style.Render(s)
}

// ── Styles ───────────────────────────────────────────────────────────────────

var (
	styleNeon    = lipgloss.NewStyle().Foreground(ColorNeon)
	styleCyan    = lipgloss.NewStyle().Foreground(ColorCyan)
	styleMagenta = lipgloss.NewStyle().Foreground(ColorMagenta)
	stylePurple  = lipgloss.NewStyle().Foreground(ColorPurple)
	styleAmber   = lipgloss.NewStyle().Foreground(ColorAmber)
	styleRed     = lipgloss.NewStyle().Foreground(ColorRed)
	styleText    = lipgloss.NewStyle().Foreground(ColorText)
	styleDim     = lipgloss.NewStyle().Foreground(ColorDim)
)

// Neon / Cyan / Magenta / Purple / Amber / Red / Dim return s wrapped in the
// corresponding palette color (plain text when styling is disabled).
func Neon(s string) string    { return paint(styleNeon, s) }
func Cyan(s string) string    { return paint(styleCyan, s) }
func Magenta(s string) string { return paint(styleMagenta, s) }
func Purple(s string) string  { return paint(stylePurple, s) }
func Amber(s string) string   { return paint(styleAmber, s) }
func Red(s string) string     { return paint(styleRed, s) }
func Green(s string) string   { return paint(styleNeon, s) } // alias: neon == "good"
func Colorize(color, s string) string {
	switch color {
	case "green":
		return paint(styleNeon, s)
	case "amber", "yellow":
		return paint(styleAmber, s)
	case "red":
		return paint(styleRed, s)
	case "dim":
		return paint(styleDim, s)
	default:
		return s
	}
}
func Dim(s string) string     { return paint(styleDim, s) }

// Bold returns s in bold neon green — used for command names and emphasis.
func Bold(s string) string {
	return paint(lipgloss.NewStyle().Foreground(ColorNeon).Bold(true), s)
}

// Code renders s as an inline code fragment (cyan, bracketed).
func Code(s string) string { return Cyan(s) }

// ── Semantic line helpers ────────────────────────────────────────────────────

// Success prints an "✔ message" line in neon green to stdout.
func Success(format string, args ...interface{}) {
	fmt.Println(Neon(GlyphOK + " " + fmt.Sprintf(format, args...)))
}

// Fail prints an "✘ message" line in laser red to stderr.
func Fail(format string, args ...interface{}) {
	fmt.Fprintln(os.Stderr, Red(GlyphFail+" "+fmt.Sprintf(format, args...)))
}

// Warn prints a "▲ message" line in amber to stdout.
func Warn(format string, args ...interface{}) {
	fmt.Println(Amber(GlyphWarn + " " + fmt.Sprintf(format, args...)))
}

// Info prints a "▸ message" line in cyan to stdout.
func Info(format string, args ...interface{}) {
	fmt.Println(Cyan(GlyphInfo + " " + fmt.Sprintf(format, args...)))
}

// Header prints a section header: `── TITLE ─────…` with neon title.
func Header(title string) {
	title = strings.ToUpper(title)
	width := 60
	line := width - len(title) - 6
	if line < 3 {
		line = 3
	}
	bar := strings.Repeat("─", line)
	if !colorEnabled {
		fmt.Printf("── %s %s\n", title, bar)
		return
	}
	fmt.Println(
		Dim("── ") +
			lipgloss.NewStyle().Foreground(ColorNeon).Bold(true).Render(title) + " " +
			Dim(bar))
}

// KVLine renders one aligned key/value row: key padded to 14 chars in dim,
// value colored by kind ("", "neon", "cyan", "magenta"). KV prints it.
func KVLine(key, value, color string) string {
	padded := fmt.Sprintf("%-14s", key)
	var v string
	switch color {
	case "neon":
		v = Neon(value)
	case "cyan":
		v = Cyan(value)
	case "magenta":
		v = Magenta(value)
	default:
		v = value
	}
	return Dim(padded) + v
}

// KV prints one aligned key/value row to stdout.
func KV(key, value, color string) {
	fmt.Println(KVLine(key, value, color))
}

// Box wraps content in a neon double-line box with an optional title,
// returning the rendered string (caller decides where to print it).
func Box(title, content string) string {
	lines := strings.Split(content, "\n")
	width := 0
	for _, l := range lines {
		if w := lipgloss.Width(l); w > width {
			width = w
		}
	}
	if t := lipgloss.Width(title); t+4 > width {
		width = t + 4
	}

	if !colorEnabled {
		var b strings.Builder
		if title != "" {
			b.WriteString(fmt.Sprintf("┌─[ %s ]", title))
			b.WriteString(strings.Repeat("─", max(0, width-len([]rune(title))-3)))
			b.WriteString("┐\n")
		} else {
			b.WriteString("┌" + strings.Repeat("─", width+2) + "┐\n")
		}
		for _, l := range lines {
			pad := strings.Repeat(" ", max(0, width-lipgloss.Width(l)))
			b.WriteString("│ " + l + pad + " │\n")
		}
		b.WriteString("└" + strings.Repeat("─", width+2) + "┘")
		return b.String()
	}

	border := lipgloss.NewStyle().Foreground(ColorNeon)
	titleStyle := lipgloss.NewStyle().Foreground(ColorMagenta).Bold(true)

	var b strings.Builder
	if title != "" {
		tw := lipgloss.Width(title)
		rest := max(0, width-tw-3)
		b.WriteString(border.Render("╓──") +
			titleStyle.Render("[ "+title+" ]") +
			border.Render(strings.Repeat("─", rest)+"╖"))
		b.WriteString("\n")
	} else {
		b.WriteString(border.Render("╓"+strings.Repeat("─", width+2)+"╖") + "\n")
	}
	for _, l := range lines {
		pad := strings.Repeat(" ", max(0, width-lipgloss.Width(l)))
		b.WriteString(border.Render("║ ") + l + pad + border.Render(" ║") + "\n")
	}
	b.WriteString(border.Render("╙" + strings.Repeat("─", width+2) + "╜"))
	return b.String()
}

// Divider prints a full-width horizontal rule in faint gray.
func Divider() {
	if !colorEnabled {
		fmt.Println(strings.Repeat("─", 60))
		return
	}
	fmt.Println(lipgloss.NewStyle().Foreground(ColorFaint).Render(strings.Repeat("─", 60)))
}

// Bullet prints an indented bullet item with a neon diamond marker.
func Bullet(format string, args ...interface{}) {
	fmt.Println("  " + Neon(GlyphBullet) + " " + fmt.Sprintf(format, args...))
}

// NextSteps prints an indented hint block prefixed with a magenta arrow.
func NextSteps(lines []string) {
	fmt.Println()
	fmt.Println(Magenta(GlyphArrow + " Next steps"))
	for _, l := range lines {
		fmt.Println(Dim("    ") + Text(l))
	}
}

// Text returns s in the standard body-text color.
func Text(s string) string { return paint(styleText, s) }
