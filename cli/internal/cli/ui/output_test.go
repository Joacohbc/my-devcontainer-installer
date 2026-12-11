package ui

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

// lipgloss v2 renders colour unconditionally; the print helpers must strip it
// when the output is not a terminal, as lipgloss v1 did on its own.
func TestPrintHelpersStripColourOffTerminal(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdout
	os.Stdout = w
	Green("ok %d", 1)
	Log("step")
	Print(Bold("bold") + "\n")
	os.Stdout = orig
	_ = w.Close()
	out, _ := io.ReadAll(r)

	if strings.Contains(string(out), "\x1b[") {
		t.Errorf("stdout to a pipe carries escape codes: %q", out)
	}
	if !strings.Contains(string(out), "ok 1") || !strings.Contains(string(out), "bold") {
		t.Errorf("stdout lost its text: %q", out)
	}

	var buf bytes.Buffer
	Fprintln(&buf, YellowS("warn"))
	if strings.Contains(buf.String(), "\x1b[") {
		t.Errorf("Fprintln to a buffer carries escape codes: %q", buf.String())
	}
}

func TestDetectDarkBackgroundSkipsTheQueryUnderNoColor(t *testing.T) {
	asked := false
	query := func() bool { asked = true; return true }
	if detectDarkBackground("1", query) || asked {
		t.Errorf("with NO_COLOR set: dark=true or terminal asked (%v)", asked)
	}
	if !detectDarkBackground("", query) || !asked {
		t.Error("without NO_COLOR the terminal's answer is not used")
	}
}
