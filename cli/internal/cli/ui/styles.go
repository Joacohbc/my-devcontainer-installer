package ui

import (
	"image/color"
	"os"
	"sync"
	"sync/atomic"

	"charm.land/lipgloss/v2"
)

// adaptiveColor picks its light or dark shade from the terminal background,
// asked the first time a colour is rendered (or a prompt opens) — never at
// start-up, so a command that prints nothing styled never queries the
// terminal. Nothing in this package may render a colour at package level.
type adaptiveColor struct {
	Light, Dark color.Color
}

func (c adaptiveColor) RGBA() (r, g, b, a uint32) {
	if darkBackground() {
		return c.Dark.RGBA()
	}
	return c.Light.RGBA()
}

// backgroundAsked records that the background was looked up, so a test can
// prove loading the package does not.
var backgroundAsked atomic.Bool

var darkBackground = sync.OnceValue(func() bool {
	backgroundAsked.Store(true)
	return detectDarkBackground(os.Getenv("NO_COLOR"), func() bool {
		return lipgloss.HasDarkBackground(os.Stdin, os.Stdout)
	})
})

// settleColours asks the terminal its background before a program takes
// over stdin: asked later, from inside a View, the reply would race the
// program's own reader for the keystrokes.
func settleColours() { darkBackground() }

// detectDarkBackground asks the terminal through query, unless NO_COLOR is
// set: then no colour is drawn, so the terminal is never asked.
func detectDarkBackground(noColor string, query func() bool) bool {
	if noColor != "" {
		return false
	}
	return query()
}

// ── Adaptive color palette (light/dark terminal) ──────────────
var (
	ColorPrimary = adaptiveColor{Light: lipgloss.Color("#0066CC"), Dark: lipgloss.Color("#33B5FF")} // blue
	ColorSuccess = adaptiveColor{Light: lipgloss.Color("#10B981"), Dark: lipgloss.Color("#4ADE80")} // green
	ColorWarning = adaptiveColor{Light: lipgloss.Color("#B45309"), Dark: lipgloss.Color("#FBBF24")} // yellow
	ColorDanger  = adaptiveColor{Light: lipgloss.Color("#DC2626"), Dark: lipgloss.Color("#F87171")} // red
	ColorInfo    = adaptiveColor{Light: lipgloss.Color("#0891B2"), Dark: lipgloss.Color("#22D3EE")} // cyan
	ColorSubtle  = adaptiveColor{Light: lipgloss.Color("#6B7280"), Dark: lipgloss.Color("#9CA3AF")} // gray
)

// ── Reusable semantic styles ────────────────────────────────
var (
	StyleSuccess = lipgloss.NewStyle().Foreground(ColorSuccess)
	StyleWarning = lipgloss.NewStyle().Foreground(ColorWarning)
	StyleDanger  = lipgloss.NewStyle().Foreground(ColorDanger)
	StyleInfo    = lipgloss.NewStyle().Foreground(ColorInfo)
	StyleSubtle  = lipgloss.NewStyle().Foreground(ColorSubtle)
	StyleBold    = lipgloss.NewStyle().Bold(true)
	StyleHeader  = lipgloss.NewStyle().Foreground(ColorInfo).Bold(true)

	// Composites (icons)
	styleArrow = lipgloss.NewStyle().Foreground(ColorPrimary).Bold(true)
	styleCheck = lipgloss.NewStyle().Foreground(ColorSuccess).Bold(true)
	styleBang  = lipgloss.NewStyle().Foreground(ColorWarning).Bold(true)
)

// ── Icons (rendered on use: rendering a colour asks the terminal) ──
func iconArrow() string { return styleArrow.Render("==>") }
func iconCheck() string { return styleCheck.Render("✓") }
func iconBang() string  { return styleBang.Render("!") }
