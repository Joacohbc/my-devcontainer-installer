package commands

import (
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
)

const upToDateHint = "devcontainer-cli system upgrade changelog --release v2.0.0"

func TestChangelogUpToDateNamesTheInstalledRelease(t *testing.T) {
	out := captureStdout(t, func() {
		printChangelog(service.ChangelogResult{Target: "v2.0.0", UpToDate: true}, "2.0.0", "")
	})
	if !strings.Contains(out, "Already up to date (2.0.0).") || !strings.Contains(out, upToDateHint) {
		t.Errorf("up-to-date output must say how to read the installed release, got:\n%s", out)
	}
}

func TestChangelogWithChangesPrintsThemWithoutTheHint(t *testing.T) {
	result := service.ChangelogResult{Target: "v2.0.0", Releases: []domain.ChangelogRelease{
		{Version: "2.0.0", Breaking: true, Markdown: "## [2.0.0] - 2026-12-30"},
	}}
	out := captureStdout(t, func() { printChangelog(result, "1.27.0", "") })
	if !strings.Contains(out, "## [2.0.0]") || strings.Contains(out, upToDateHint) {
		t.Errorf("unexpected output:\n%s", out)
	}
}
