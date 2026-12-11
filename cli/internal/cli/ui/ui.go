package ui

import (
	"fmt"
	"io"
	"os"
	"strings"

	"charm.land/lipgloss/v2"
)

func barLine() string { return StyleSubtle.Render(strings.Repeat("─", 64)) }

// printLine writes to the current os.Stdout (looked up per call so redirected
// output is honoured) and downsamples colours to what it supports.
func printLine(s string) { lipgloss.Fprintln(os.Stdout, s) }

func Log(s string)     { printLine(iconArrow() + " " + s) }
func Ok(s string)      { printLine(iconCheck() + "   " + s) }
func Warn(s string)    { printLine(iconBang() + "   " + s) }
func Success(s string) { printLine(StyleSuccess.Bold(true).Render(s)) }
func Bar()             { printLine(barLine()) }

// ── Printf-style helpers ───────────────────────────────────────────
func Green(format string, a ...any)  { printLine(GreenS(format, a...)) }
func Yellow(format string, a ...any) { printLine(YellowS(format, a...)) }
func Red(format string, a ...any)    { printLine(RedS(format, a...)) }
func Cyan(format string, a ...any)   { printLine(CyanS(format, a...)) }

// ── Sprint variants (return the styled string) ─────────────────────
func GreenS(format string, a ...any) string  { return StyleSuccess.Render(fmt.Sprintf(format, a...)) }
func YellowS(format string, a ...any) string { return StyleWarning.Render(fmt.Sprintf(format, a...)) }
func RedS(format string, a ...any) string    { return StyleDanger.Render(fmt.Sprintf(format, a...)) }
func CyanS(format string, a ...any) string   { return StyleInfo.Render(fmt.Sprintf(format, a...)) }

// ── Inline styling (return string) ─────────────────────────────────
func Bold(s string) string    { return StyleBold.Render(s) }
func Subtle(s string) string  { return StyleSubtle.Render(s) }
func Header(s string)         { printLine(HeaderS(s)) }
func HeaderS(s string) string { return StyleHeader.Render(s) }

// ── Repeated patterns ──────────────────────────────────────────────
func Done()      { Print(StyleSuccess.Bold(true).Render("\nDone.") + "\n\n") }
func Cancelled() { Yellow("Cancelled.") }

func NewLine()       { printLine("") }
func Print(s string) { lipgloss.Fprint(os.Stdout, s) }

// Fprintln writes a styled line to w, downsampling its colours to what w supports.
func Fprintln(w io.Writer, s string) { lipgloss.Fprintln(w, s) }
