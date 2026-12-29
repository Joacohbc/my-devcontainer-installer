package domain_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
)

const sampleChangelog = `# Changelog

Free-form introduction.

## [Unreleased]

## [2.0.0] - 2027-01-15

### Breaking

- Removed a service.
  Continuation line.

### Added

- A command.

## [1.28.0] - 2027-01-02

### Fixed

- A bug.
`

func TestParseChangelog(t *testing.T) {
	log, err := domain.ParseChangelog(sampleChangelog)
	if err != nil {
		t.Fatalf("ParseChangelog: %v", err)
	}
	if len(log.Releases) != 2 {
		t.Fatalf("releases = %+v, want 2", log.Releases)
	}
	newest, ok := log.Release("v2.0.0")
	if !ok || !newest.Breaking {
		t.Errorf("Release(v2.0.0) = %+v, %v; want a breaking release", newest, ok)
	}
	if !strings.HasPrefix(newest.Markdown, "## [2.0.0]") || !strings.Contains(newest.Markdown, "Continuation line.") || strings.Contains(newest.Markdown, "1.28.0") {
		t.Errorf("section text is wrong:\n%s", newest.Markdown)
	}
	if older, _ := log.Release("1.28.0"); older.Breaking {
		t.Error("1.28.0 must not be breaking")
	}
	if _, ok := log.Release("1.27.0"); ok {
		t.Error("1.27.0 has no section")
	}
}

func TestChangelogBetween(t *testing.T) {
	log, err := domain.ParseChangelog(sampleChangelog)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		from, to string
		want     string
	}{
		{"1.27.0", "v2.0.0", "2.0.0 1.28.0"},
		{"1.28.0", "v2.0.0", "2.0.0"},
		{"1.27.0", "v1.28.0", "1.28.0"},
		{"2.0.0", "v2.0.0", ""},
	}
	for _, c := range cases {
		var got []string
		for _, r := range log.Between(c.from, c.to) {
			got = append(got, r.Version)
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("Between(%s, %s) = %v, want %q", c.from, c.to, got, c.want)
		}
	}
}

func TestParseChangelog_RejectsInvalid(t *testing.T) {
	entry := "\n### Added\n\n- x\n\n"
	cases := []struct{ name, text, want string }{
		{"bad heading", "## 1.0.0" + entry, "invalid heading"},
		{"v prefix", "## [v1.0.0] - 2027-01-01" + entry, "invalid heading"},
		{"missing date", "## [1.0.0]" + entry, "invalid heading"},
		{"impossible date", "## [1.0.0] - 2027-02-30" + entry, "invalid date"},
		{"ascending order", "## [1.0.0] - 2027-01-01" + entry + "## [1.1.0] - 2027-01-02" + entry, "must be older"},
		{"duplicate release", "## [1.0.0] - 2027-01-01" + entry + "## [1.0.0] - 2027-01-01" + entry, "must be older"},
		{"unreleased below a release", "## [1.0.0] - 2027-01-01" + entry + "## [Unreleased]\n", "must appear once"},
		{"empty release", "## [1.0.0] - 2027-01-01\n", "has no entries"},
		{"empty category", "## [1.0.0] - 2027-01-01\n### Added\n### Fixed\n- x\n", `category "Added"`},
		{"empty unreleased category", "## [Unreleased]\n### Added\n", `category "Added"`},
		{"unknown category", "## [1.0.0] - 2027-01-01\n### Misc\n- x\n", "unknown category"},
		{"repeated category", "## [1.0.0] - 2027-01-01" + entry + entry, "is repeated"},
		{"entry outside a category", "## [1.0.0] - 2027-01-01\n- x\n", "outside a category"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := domain.ParseChangelog(c.text); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want it to mention %q", err, c.want)
			}
		})
	}
}

// The release workflow rejects an invalid changelog; this catches it in the PR.
func TestRepositoryChangelogIsValid(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", domain.ChangelogFileName))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := domain.ParseChangelog(string(data)); err != nil {
		t.Error(err)
	}
}
