package domain

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	// ChangelogFileName is the changelog at the repository root, attached to
	// every release under the same name.
	ChangelogFileName = "CHANGELOG.md"

	changelogUnreleased = "Unreleased"
	changelogBreaking   = "Breaking"
)

// changelogCategories are the only headings allowed inside a release section.
var changelogCategories = []string{changelogBreaking, "Added", "Changed", "Deprecated", "Removed", "Fixed", "Security"}

var changelogReleaseHeading = regexp.MustCompile(`^## \[(\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?)\] - (\d{4}-\d{2}-\d{2})$`)

// ChangelogRelease is one version section of the changelog.
type ChangelogRelease struct {
	Version  string
	Breaking bool
	// Markdown is the whole section, heading included.
	Markdown string
}

// Changelog is a validated changelog, newest release first. The Unreleased
// section is checked but not listed, since it belongs to no version yet.
type Changelog struct {
	Releases []ChangelogRelease
}

// Release returns the section of version; a leading "v" is ignored.
func (c Changelog) Release(version string) (ChangelogRelease, bool) {
	for _, r := range c.Releases {
		if CompareVersions(r.Version, version) == 0 {
			return r, true
		}
	}
	return ChangelogRelease{}, false
}

// Between returns the releases newer than from, up to and including to.
func (c Changelog) Between(from, to string) []ChangelogRelease {
	var out []ChangelogRelease
	for _, r := range c.Releases {
		if CompareVersions(r.Version, from) > 0 && CompareVersions(r.Version, to) <= 0 {
			out = append(out, r)
		}
	}
	return out
}

type changelogParser struct {
	problems   []error
	releases   []ChangelogRelease
	section    string
	lines      []string
	categories []string
	entries    int
	breaking   bool
}

func (p *changelogParser) fail(line int, format string, args ...any) {
	p.problems = append(p.problems, fmt.Errorf("%s:%d: %s", ChangelogFileName, line, fmt.Sprintf(format, args...)))
}

// ParseChangelog reads and validates a changelog, reporting every problem found
// with its line number. Text before the first version heading is free-form.
func ParseChangelog(text string) (Changelog, error) {
	p := &changelogParser{}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, line := range lines {
		line = strings.TrimRight(line, " \t")
		number := i + 1
		switch {
		case strings.HasPrefix(line, "## "):
			p.closeSection(number)
			p.openSection(number, line)
		case p.section == "":
			continue
		case strings.HasPrefix(line, "### "):
			p.closeCategory(number)
			p.openCategory(number, strings.TrimPrefix(line, "### "))
		case strings.HasPrefix(line, "- "):
			if len(p.categories) == 0 {
				p.fail(number, "entry outside a category (### %s)", strings.Join(changelogCategories, ", "))
			}
			p.entries++
		}
		p.lines = append(p.lines, line)
	}
	p.closeSection(len(lines))
	if len(p.problems) > 0 {
		return Changelog{}, errors.Join(p.problems...)
	}
	return Changelog{Releases: p.releases}, nil
}

func (p *changelogParser) openSection(number int, line string) {
	p.lines, p.categories, p.entries, p.breaking = nil, nil, 0, false
	if line == "## ["+changelogUnreleased+"]" {
		if p.section != "" {
			p.fail(number, "[%s] must appear once, before every release", changelogUnreleased)
		}
		p.section = changelogUnreleased
		return
	}
	match := changelogReleaseHeading.FindStringSubmatch(line)
	if match == nil {
		p.fail(number, "invalid heading %q: want \"## [%s]\" or \"## [X.Y.Z] - YYYY-MM-DD\"", line, changelogUnreleased)
		p.section = line
		return
	}
	p.section = match[1]
	if _, err := time.Parse(time.DateOnly, match[2]); err != nil {
		p.fail(number, "invalid date %q", match[2])
	}
	if n := len(p.releases); n > 0 && CompareVersions(p.releases[n-1].Version, p.section) <= 0 {
		p.fail(number, "release %s must be older than %s, the one above it", p.section, p.releases[n-1].Version)
	}
}

func (p *changelogParser) closeSection(number int) {
	if p.section == "" {
		return
	}
	p.closeCategory(number)
	if p.section == changelogUnreleased {
		return
	}
	if len(p.categories) == 0 {
		p.fail(number, "section %s has no entries", p.section)
	}
	p.releases = append(p.releases, ChangelogRelease{
		Version:  p.section,
		Breaking: p.breaking,
		Markdown: strings.TrimSpace(strings.Join(p.lines, "\n")),
	})
}

func (p *changelogParser) openCategory(number int, name string) {
	if !slices.Contains(changelogCategories, name) {
		p.fail(number, "unknown category %q: want one of %s", name, strings.Join(changelogCategories, ", "))
	}
	if slices.Contains(p.categories, name) {
		p.fail(number, "category %q is repeated in section %s", name, p.section)
	}
	p.categories = append(p.categories, name)
	p.entries = 0
	p.breaking = p.breaking || name == changelogBreaking
}

func (p *changelogParser) closeCategory(number int) {
	if n := len(p.categories); n > 0 && p.entries == 0 {
		p.fail(number, "category %q of section %s has no entries", p.categories[n-1], p.section)
	}
}
