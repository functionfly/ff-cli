package tui

// ── Extended glyph catalogue ──────────────────────────────────────────────────
//
// The cyberpunk aesthetic lives or dies on the symbol vocabulary. Every
// glyph here is chosen to render correctly in modern terminals (UTF-8 +
// Unicode block-drawing / box-drawing / geometric shapes) and degrade
// gracefully in legacy / non-UTF environments where needed.

// Status / state glyphs (single-character feedback icons).
const (
	GlyphOK     = "✔" // SUCCESS — neon
	GlyphFail   = "✘" // FAILURE — laser red
	GlyphWarn   = "▲" // WARNING — amber
	GlyphInfo   = "▸" // INFO — cyan
	GlyphArrow  = "→" // NEXT-STEP arrow — magenta
	GlyphBullet = "◆" // BULLET marker — neon diamond
	GlyphCursor = "▌" // CURSOR block — used in inputs
)

// Edge / bracket glyphs — used in panel borders and brackets.
const (
	BracketOpen   = "▰▱"
	BracketClose  = "▱▰"
	BraceLeft     = "❮"
	BraceRight    = "❯"
	CornerTL      = "╭"
	CornerTR      = "╮"
	CornerBL      = "╰"
	CornerBR      = "╯"
	CornerTLHeavy = "┏"
	CornerTRHeavy = "┓"
	CornerBLHeavy = "┗"
	CornerBRHeavy = "┛"
	HL            = "─"
	VL            = "│"
	HLDouble      = "═"
	VLDouble      = "║"
)

// Decorative ASCII glyphs for cyberpunk accents.
const (
	GlyphCircuit  = "⏚"  // earth-ground symbol — used in headers
	GlyphPower    = "⏻"  // power symbol — used in status
	GlyphAntenna  = "⏚"  // alternate circuit
	GlyphScan     = "◢◣" // scanline accent
	GlyphDiamond  = "◇"
	GlyphDiamondF = "◆"
	GlyphDiamondS = "▰"
	GlyphSquareS  = "▱"
	GlyphBarFull  = "█"
	GlyphBar7     = "▉"
	GlyphBar3     = "▎"
	GlyphBar1     = "▏"
	GlyphBarEmpty = "░"
)

// Arrow / pointer glyphs (used in menus and key hints).
const (
	ArrowUp    = "↑"
	ArrowDown  = "↓"
	ArrowLeft  = "←"
	ArrowRight = "→"
	ArrowNE    = "↗"
	ArrowSE    = "↘"
	ArrowNW    = "↖"
	ArrowSW    = "↙"
)

// Network / signal glyphs.
const (
	SignalFull = "▰▰▰▰"
	Signal3    = "▰▰▰▱"
	Signal2    = "▰▰▱▱"
	Signal1    = "▰▱▱▱"
	Signal0    = "▱▱▱▱"
)

// Matrix-rain glyphs — sampled for the splash animation.
var MatrixRain = []string{"ｱ", "ｲ", "ｳ", "ｴ", "ｵ", "ｶ", "ｷ", "ｸ", "ｹ", "ｺ", "ｻ", "ｼ", "ｽ", "ｾ", "ｿ", "ﾀ", "ﾁ", "ﾂ", "ﾃ", "ﾄ"}

// Sparkline blocks — used by inline sparkline component.
var SparkBlocks = []string{"▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"}

// BannerFrames is a small ASCII-art loop used to "boot" the CLI — a
// cyberpunk terminal POST sequence.
var BannerFrames = []string{
	`
 ███████╗███████╗
 ██╔════╝██╔════╝
 █████╗  █████╗
 ██╔══╝  ██╔══╝
 ██║     ███████╗
 ╚═╝     ╚══════╝`,
	`
 ███████╗███████╗
 ██╔════╝██╔════╝▒
 █████╗  █████╗▒▒
 ██╔══╝  ██╔══╝▒▒▒
 ██║     ███████╗▒
 ╚═╝     ╚══════╝`,
	`
 ███████╗███████╗▒
 ██╔════╝██╔════╝▒▒
 █████╗  █████╗▒▒▒
 ██╔══╝  ██╔══╝▒▒▒▒
 ██║     ███████╗▒▒
 ╚═╝     ╚══════╝`,
	`
 ███████╗███████╗▒▒
 ██╔════╝██╔════╝▒▒▒
 █████╗  █████╗▒▒▒▒
 ██╔══╝  ██╔══╝▒▒▒▒▒
 ██║     ███████╗▒▒▒
 ╚═╝     ╚══════╝`,
}
