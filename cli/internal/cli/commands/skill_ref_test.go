package commands

import (
	"strings"
	"testing"
)

func TestSkillRefFieldValidatesAndPreviewsTheRef(t *testing.T) {
	f := skillRefField()
	if err := f.Validate("  owner/repo "); err != nil {
		t.Errorf("valid shorthand refused: %v", err)
	}
	if err := f.Validate("owner"); err == nil {
		t.Error("ref without a repository accepted")
	}
	if got := f.Preview("owner/repo"); len(got) != 1 || !strings.Contains(got[0], "github.com/owner/repo") {
		t.Errorf("preview of owner/repo = %v, want the GitHub repository", got)
	}
	if got := f.Preview("owner"); got != nil {
		t.Errorf("preview of an invalid ref = %v, want none", got)
	}
}
