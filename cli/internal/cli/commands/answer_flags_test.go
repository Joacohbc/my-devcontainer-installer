package commands

import (
	"slices"
	"strings"
	"testing"
)

// The review names the flags that will override its answers: only those that
// set something the wizard asks, in a stable order.
func TestAnswerFlagsGivenListsOnlyAnswerFlags(t *testing.T) {
	cmd := newInitCommand()
	if err := cmd.ParseFlags([]string{"--ports", "8080:80", "--force-prompt", "--profile", "nodejs"}); err != nil {
		t.Fatalf("ParseFlags: %v", err)
	}
	if got, want := answerFlagsGiven(cmd), []string{flagProfile, flagPorts}; !slices.Equal(got, want) {
		t.Errorf("answerFlagsGiven = %v, want %v", got, want)
	}
}

// --force-prompt opens the wizard, which --no-interactive forbids: the run
// fails at once instead of prompting anyway.
func TestInitRejectsForcePromptWithNoInteractive(t *testing.T) {
	cmd := newInitCommand()
	if cmd.Flags().Lookup(flagNoInteractive) == nil {
		cmd.Flags().Bool(flagNoInteractive, false, "")
	}
	if err := cmd.ParseFlags([]string{"--force-prompt", "--no-interactive"}); err != nil {
		t.Fatalf("ParseFlags: %v", err)
	}
	_, err := parseGenFlags(cmd)
	if err == nil || !strings.Contains(err.Error(), "--force-prompt") || !strings.Contains(err.Error(), "--no-interactive") {
		t.Fatalf("err = %v, want one naming --force-prompt and --no-interactive", err)
	}
}
