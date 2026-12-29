package tui

import (
	"io"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// forceColor sets up lipgloss's default renderer to emit ANSI escape codes
// regardless of stdout detection. Pass the *testing.T so it can register a
// cleanup that restores the prior state.
//
// Why this dance? lipgloss caches its detected color profile and refuses
// to override it unless we *explicitly* call SetColorProfile on the
// renderer (the NewRenderer(termenv.WithProfile(...)) option sets the
// profile of the underlying output but not lipgloss's cached flag).
func forceColor(t *testing.T) {
	t.Helper()
	r := lipgloss.NewRenderer(io.Discard)
	r.SetColorProfile(termenv.TrueColor)
	prev := lipgloss.DefaultRenderer()
	lipgloss.SetDefaultRenderer(r)
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() {
		lipgloss.SetDefaultRenderer(prev)
	})
}

func TestSparklineEmpty(t *testing.T) {
	if got := Sparkline(nil); got != "" {
		t.Errorf("Sparkline(nil) = %q, want empty", got)
	}
	if got := Sparkline([]int{0, 0, 0}); got != strings.Repeat(SparkBlocks[0], 3) {
		t.Errorf("Sparkline(zeros) = %q", got)
	}
}

func TestSparklineRendersBlocks(t *testing.T) {
	got := Sparkline([]int{1, 5, 9, 4})
	if len([]rune(got)) != 4 {
		t.Errorf("Sparkline length = %d runes, want 4", len([]rune(got)))
	}
}

func TestSparklineColoredEmpty(t *testing.T) {
	prev := colorEnabled
	colorEnabled = false
	defer func() { colorEnabled = prev }()
	if got := SparklineColored(nil); got != "" {
		t.Errorf("SparklineColored(nil) = %q", got)
	}
}

func TestSparklineColoredColorsEnabled(t *testing.T) {
	prev := colorEnabled
	colorEnabled = true
	defer func() { colorEnabled = prev }()
	forceColor(t)
	got := SparklineColored([]int{1, 5, 9})
	if !strings.Contains(got, "\x1b[") {
		t.Errorf("SparklineColored should emit ANSI when colors enabled, got %q", got)
	}
}

func TestProgressBarPlain(t *testing.T) {
	prev := colorEnabled
	colorEnabled = false
	defer func() { colorEnabled = prev }()

	got := ProgressBar(50, 100, 10)
	if !strings.Contains(got, "[") || !strings.Contains(got, "]") {
		t.Errorf("ProgressBar missing brackets: %q", got)
	}
	if !strings.Contains(got, "50%") {
		t.Errorf("ProgressBar missing percentage: %q", got)
	}
}

func TestProgressBarColored(t *testing.T) {
	prev := colorEnabled
	colorEnabled = true
	defer func() { colorEnabled = prev }()
	forceColor(t)
	got := ProgressBar(50, 100, 10)
	if !strings.Contains(got, "\x1b[") {
		t.Errorf("ProgressBar should emit ANSI when colors enabled: %q", got)
	}
}

func TestProgressBarZeroTotal(t *testing.T) {
	prev := colorEnabled
	colorEnabled = false
	defer func() { colorEnabled = prev }()
	got := ProgressBar(0, 0, 10)
	if !strings.Contains(got, "0%") {
		t.Errorf("ProgressBar zero total should report 0%%, got %q", got)
	}
}

func TestProgressBarOverFull(t *testing.T) {
	prev := colorEnabled
	colorEnabled = false
	defer func() { colorEnabled = prev }()
	got := ProgressBar(200, 100, 10)
	if !strings.Contains(got, "100%") {
		t.Errorf("ProgressBar >100%% should cap at 100%%, got %q", got)
	}
	if strings.Contains(got, "200%") {
		t.Errorf("ProgressBar >100%% must not report >100%%, got %q", got)
	}
}

func TestSectionPlain(t *testing.T) {
	prev := colorEnabled
	colorEnabled = false
	defer func() { colorEnabled = prev }()
	got := Section("Hello", 40, ColorNeon)
	if !strings.HasPrefix(got, "── HELLO") {
		t.Errorf("Section plain should uppercase title, got %q", got)
	}
}

func TestSectionColored(t *testing.T) {
	prev := colorEnabled
	colorEnabled = true
	defer func() { colorEnabled = prev }()
	forceColor(t)
	got := Section("Hello", 40, ColorNeon)
	if !strings.Contains(got, "\x1b[") {
		t.Errorf("Section should emit ANSI when colors enabled: %q", got)
	}
}

func TestPanelPlainBasic(t *testing.T) {
	prev := colorEnabled
	colorEnabled = false
	defer func() { colorEnabled = prev }()
	got := Panel(PanelOpts{Title: "Test", Width: 30}, "hello world")
	for _, want := range []string{"TEST", "hello world", "╭", "╰"} {
		if !strings.Contains(got, want) {
			t.Errorf("Panel missing %q in:\n%s", want, got)
		}
	}
}

func TestPanelPlainLongTitle(t *testing.T) {
	prev := colorEnabled
	colorEnabled = false
	defer func() { colorEnabled = prev }()
	got := Panel(PanelOpts{Title: "VeryLongPanelTitle", Width: 30}, "x")
	if !strings.Contains(got, "VERYLONGPANELTITLE") {
		t.Errorf("Panel long title missing:\n%s", got)
	}
}

func TestPanelPlainAllLinesSameWidth(t *testing.T) {
	prev := colorEnabled
	colorEnabled = false
	defer func() { colorEnabled = prev }()
	got := Panel(PanelOpts{Title: "T", Width: 20}, "a\nbb\nccc")
	lines := strings.Split(got, "\n")
	widths := map[int]int{}
	for _, l := range lines {
		widths[len([]rune(l))]++
	}
	if len(widths) != 1 {
		t.Errorf("Panel lines should be uniform width, got %v:\n%s", widths, got)
	}
}

func TestPanelColored(t *testing.T) {
	prev := colorEnabled
	colorEnabled = true
	defer func() { colorEnabled = prev }()
	forceColor(t)

	got := Panel(PanelOpts{
		Title: "Test", Width: 30, Border: BorderHacker,
		BorderColor: ColorNeon, TitleColor: ColorNeon,
	}, "body")
	if !strings.Contains(got, "\x1b[") {
		t.Errorf("Panel colored should emit ANSI: %q", got)
	}
}

func TestPanelDiffersWhenColored(t *testing.T) {
	body := "hello world"
	plainColor := colorEnabled
	colorEnabled = false
	plain := Panel(PanelOpts{Title: "T", Width: 30}, body)

	colorEnabled = true
	forceColor(t)
	colored := Panel(PanelOpts{Title: "T", Width: 30}, body)
	colorEnabled = plainColor

	if plain == colored {
		t.Errorf("colored and plain panels should differ")
	}
}

func TestSignalBars(t *testing.T) {
	cases := []struct {
		level int
		want  string
	}{
		{-1, Signal0}, // < 0 clamped to 0
		{0, Signal0},
		{1, Signal1},
		{2, Signal2},
		{3, Signal3},
		{4, SignalFull},
		{5, SignalFull}, // > 4 clamped
	}
	for _, c := range cases {
		got := SignalBars(c.level)
		if !strings.Contains(got, c.want) {
			t.Errorf("SignalBars(%d) = %q, want contains %q", c.level, got, c.want)
		}
	}
}

func TestItoa(t *testing.T) {
	for _, c := range []struct {
		in   int
		want string
	}{
		{0, "0"},
		{1, "1"},
		{42, "42"},
		{-7, "-7"},
		{100, "100"},
		{-100, "-100"},
	} {
		if got := itoa(c.in); got != c.want {
			t.Errorf("itoa(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestBorderCatalog(t *testing.T) {
	for _, kind := range []BorderKind{BorderHacker, BorderHeavy, BorderPhantom, BorderRounded} {
		b := Border(kind)
		if b.Top == "" || b.Bottom == "" || b.Left == "" || b.Right == "" {
			t.Errorf("Border(%d) missing primitive chars: %+v", kind, b)
		}
	}
}

func TestSplashPlain(t *testing.T) {
	prev := colorEnabled
	colorEnabled = false
	defer func() { colorEnabled = prev }()
	got := Splash("1.0.0")
	for _, want := range []string{"FUNCTIONFLY", "F U N C T I O N", "C O N T R O L", "P A N E L", "1.0.0"} {
		if !strings.Contains(got, want) {
			t.Errorf("Splash missing %q in:\n%s", want, got)
		}
	}
}

func TestSplashColored(t *testing.T) {
	prev := colorEnabled
	colorEnabled = true
	defer func() { colorEnabled = prev }()
	forceColor(t)
	got := Splash("1.0.0")
	if !strings.Contains(got, "\x1b[") {
		t.Errorf("Splash should emit ANSI: %q", got)
	}
}

func TestGlyphConstants(t *testing.T) {
	for _, g := range []string{
		GlyphOK, GlyphFail, GlyphWarn, GlyphInfo, GlyphArrow, GlyphBullet, GlyphCursor,
		CornerTL, CornerTR, CornerBL, CornerBR,
		HL, VL, HLDouble, VLDouble,
		GlyphCircuit, GlyphPower,
		ArrowUp, ArrowDown, ArrowLeft, ArrowRight,
		SignalFull, Signal3, Signal2, Signal1, Signal0,
	} {
		if g == "" {
			t.Fatal("a glyph constant is empty")
		}
	}
}

func TestMatrixRainPopulated(t *testing.T) {
	if len(MatrixRain) < 5 {
		t.Errorf("MatrixRain should have at least 5 frames, got %d", len(MatrixRain))
	}
}

func TestSparkBlocksPopulated(t *testing.T) {
	if len(SparkBlocks) < 5 {
		t.Errorf("SparkBlocks should have at least 5 levels, got %d", len(SparkBlocks))
	}
}

func TestBannerFramesPopulated(t *testing.T) {
	if len(BannerFrames) < 2 {
		t.Errorf("BannerFrames should have animation frames, got %d", len(BannerFrames))
	}
}
