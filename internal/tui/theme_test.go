package tui

import (
	"strings"
	"testing"
)

func TestPlainModeWhenColorsDisabled(t *testing.T) {
	SetOutput(nil) // non-*os.File forces styling off
	defer func() { colorEnabled = detectColor(nil) }()

	if got := Neon("x"); got != "x" {
		t.Fatalf("Neon with colors disabled = %q, want %q", got, "x")
	}
	if ColorEnabled() {
		t.Fatal("colors should be disabled for nil output")
	}
}

func TestGlyphsPresent(t *testing.T) {
	for _, g := range []string{GlyphOK, GlyphFail, GlyphWarn, GlyphInfo, GlyphArrow, GlyphBullet} {
		if g == "" {
			t.Fatal("glyph constant is empty")
		}
	}
}

func TestBannerContainsLogoAndTagline(t *testing.T) {
	prev := colorEnabled
	colorEnabled = false
	defer func() { colorEnabled = prev }()

	b := Banner()
	for _, want := range []string{"█████", "FUNCTIONFLY"} {
		if !strings.Contains(b, want) {
			t.Fatalf("Banner missing %q", want)
		}
	}
}

func TestBoxPlainMode(t *testing.T) {
	prev := colorEnabled
	colorEnabled = false
	defer func() { colorEnabled = prev }()

	got := Box("T", "hello")
	for _, want := range []string{"┌─[ T ]", "│ hello", "└"} {
		if !strings.Contains(got, want) {
			t.Fatalf("Box missing %q in:\n%s", want, got)
		}
	}
}

func TestBoxTitleWiderThanContent(t *testing.T) {
	prev := colorEnabled
	colorEnabled = false
	defer func() { colorEnabled = prev }()

	got := Box("a-very-long-title-indeed", "x")
	lines := strings.Split(got, "\n")
	if len(lines) < 3 {
		t.Fatalf("expected 3+ lines, got %d:\n%s", len(lines), got)
	}
	// Content line must be padded so all lines share the same width.
	widths := map[int]int{}
	for _, l := range lines {
		widths[len([]rune(l))]++
	}
	if len(widths) != 1 {
		t.Errorf("box lines should be uniform width, got %v:\n%s", widths, got)
	}
}

func TestCompactBanner(t *testing.T) {
	prev := colorEnabled
	colorEnabled = false
	defer func() { colorEnabled = prev }()

	if got := CompactBanner(); got != "[ff] FunctionFly CLI" {
		t.Errorf("plain CompactBanner = %q", got)
	}
}

func TestKVLinePlain(t *testing.T) {
	prev := colorEnabled
	colorEnabled = false
	defer func() { colorEnabled = prev }()

	got := KVLine("runtime", "node20", "cyan")
	if !strings.HasPrefix(got, "runtime") || !strings.HasSuffix(got, "node20") {
		t.Errorf("KVLine = %q", got)
	}
	if len(got) != 14+6 {
		t.Errorf("key should be padded to 14 chars, total %d", len(got))
	}
}

func TestBoxWidthExceedsLongestLine(t *testing.T) {
	prev := colorEnabled
	colorEnabled = false
	defer func() { colorEnabled = prev }()

	got := Box("T", "short\na-much-longer-line-here")
	for _, want := range []string{"short", "a-much-longer-line-here"} {
		if !strings.Contains(got, want) {
			t.Errorf("box missing line %q:\n%s", want, got)
		}
	}
}
