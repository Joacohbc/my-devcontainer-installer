package ui

import (
	"fmt"
	"os"
	"testing"
)

// TestMain checks, before any test renders anything, that loading the package
// did not ask the terminal its background: that query would delay every
// command, even one that prints nothing styled.
func TestMain(m *testing.M) {
	if backgroundAsked.Load() {
		fmt.Fprintln(os.Stderr, "loading package ui asked the terminal its background: a colour is rendered at package level")
		os.Exit(1)
	}
	os.Exit(m.Run())
}
