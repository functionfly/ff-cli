package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// ffLogo is the ANSI-shadow figlet rendition of "ff" — chunky, retro,
// terminal-native. 6 lines of two side-by-side block glyphs.
const ffLogo = `
 ███████╗███████╗
 ██╔════╝██╔════╝
 █████╗  █████╗
 ██╔══╝  ██╔══╝
 ██║     ███████╗
 ╚═╝     ╚══════╝`

// tagline is printed under the banner.
const tagline = "FUNCTIONFLY // EDGE FUNCTIONS // ZERO INFRA"

// taglineFull is the splash-page extended tagline.
const taglineFull = "FUNCTIONFLY  //  EDGE FUNCTIONS  //  ZERO INFRA  //  v" + "%VERSION%"

// heroLine is the slim "section" line printed above the tagline.
const heroLine = "▶  F U N C T I O N  F L Y   C O N T R O L   P A N E L  ◀"

// Banner returns the full-color ASCII logo with tagline. Colors degrade to
// plain text automatically on non-color terminals.
func Banner() string {
	logo := ffLogo
	tag := tagline
	if colorEnabled {
		// Per-line gradient: green → cyan → pink → magenta for a neon-scanline feel.
		lines := strings.Split(strings.TrimPrefix(logo, "\n"), "\n")
		colors := []lipgloss.Color{ColorNeon, ColorNeon, ColorCyan, ColorCyan, ColorMagenta, ColorPurple}
		styled := make([]string, 0, len(lines))
		for i, l := range lines {
			c := colors[i%len(colors)]
			styled = append(styled, lipgloss.NewStyle().Foreground(c).Bold(true).Render(l))
		}
		logo = strings.Join(styled, "\n")
		tag = lipgloss.NewStyle().Foreground(ColorPurple).Bold(true).Render(tag)
	}
	return logo + "\n" + Dim(strings.Repeat("─", lipgloss.Width(ffLogo))) + "\n" + tag
}

// PrintBanner prints the banner followed by a blank line.
func PrintBanner() {
	fmt.Println(Banner())
	fmt.Println()
}

// CompactBanner returns the single-line inline logo used in help output and
// short headers: ⟨ff⟩ FUNCTIONFLY.
func CompactBanner() string {
	if !colorEnabled {
		return "[ff] FunctionFly CLI"
	}
	return Neon("▛ff▟") + Dim(" // ") + Magenta("FUNCTIONFLY")
}

// Splash returns the full splash screen — banner + tagline + a few
// decorative scan-line accents. Used as a print-on-login / ff splash.
func Splash(version string) string {
	b := Banner()
	taglineStr := heroLine
	vStr := ""
	if version != "" {
		vStr = "\n" + Dim("build ") + Cyan(version)
	}
	if !colorEnabled {
		rule := "╠" + strings.Repeat("═", 58) + "╣"
		return b + "\n" + rule + "\n" + taglineStr + vStr + "\n" + rule
	}
	taglineStr = lipgloss.NewStyle().Foreground(ColorNeon).Bold(true).Render(taglineStr)
	rule := lipgloss.NewStyle().Foreground(ColorMagenta).Render(
		"╠" + strings.Repeat("═", 58) + "╣")
	return b + "\n" + rule + "\n" + taglineStr + vStr + "\n" + rule
}

// PrintSplash prints the full splash screen.
func PrintSplash(version string) {
	fmt.Println(Splash(version))
	fmt.Println()
}
