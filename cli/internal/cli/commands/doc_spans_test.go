package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// retiredCommands may still be named in prose: the decision log and migration
// notes record what they were replaced by. Anything else must exist.
var retiredCommands = []string{
	"agent destroy --all",
	"agent list",
	"agent ssh",
	"config shared",
	"image update",
	"config alias unset",
	"config builder",
	"config clean",
	"config skill",
	"config upgrade-cli",
	"config volume",
	"inspect ls",
	"route ls",
	"route rm",
}

func isRetired(span string) bool {
	for _, retired := range retiredCommands {
		if span == retired || strings.HasPrefix(span, retired+" ") {
			return true
		}
	}
	return false
}

// TestDocumentedSpansNameRealCommands checks inline `code` spans in prose that
// start with a command group ("`image update`", "`access ssh --setup`"), which
// TestDocumentedInvocationsExist misses because they carry no
// 'devcontainer-cli' prefix. A renamed command otherwise survives in the docs.
func TestDocumentedSpansNameRealCommands(t *testing.T) {
	root := NewRootCommand("test")
	for _, path := range markdownSources(t) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(docsRepoRoot, path)
		for _, span := range proseSpans(string(data)) {
			fields := strings.Fields(span.text)
			if len(fields) < 2 || subcommand(root, fields[0]) == nil || !commandWordRe.MatchString(fields[1]) {
				continue
			}
			if isRetired(strings.Join(fields, " ")) {
				continue
			}
			if problem := checkInvocation(root, " "+span.text); problem != "" {
				t.Errorf("%s:%d: `%s`: %s", rel, span.number, span.text, problem)
			}
		}
	}
}

// proseSpans returns the inline code spans of prose lines, skipping fenced and
// indented code, which TestDocumentedInvocationsExist already covers.
func proseSpans(markdown string) []numberedLine {
	var out []numberedLine
	fenced := false
	for i, line := range strings.Split(markdown, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced || strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t") {
			continue
		}
		parts := strings.Split(line, "`")
		for j := 1; j < len(parts); j += 2 {
			out = append(out, numberedLine{i + 1, parts[j]})
		}
	}
	return out
}

func TestProseSpansFindsAStaleCommand(t *testing.T) {
	root := NewRootCommand("test")
	spans := proseSpans("Run `image frobnicate` then `access ssh --setup`.\n```\nimage nope\n```\n")
	if len(spans) != 2 {
		t.Fatalf("spans = %v", spans)
	}
	if checkInvocation(root, " "+spans[0].text) == "" {
		t.Error("a non-existent command passed the check")
	}
	if p := checkInvocation(root, " "+spans[1].text); p != "" {
		t.Errorf("a real command failed: %s", p)
	}
}
