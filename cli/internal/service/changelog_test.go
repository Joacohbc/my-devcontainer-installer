package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testChangelog = `# Changelog

## [2.0.0] - 2027-01-15

### Breaking

- Two.

## [1.28.0] - 2027-01-02

### Added

- One.
`

func changelogService(text string) ChangelogService {
	asset := []ReleaseAsset{{Name: "CHANGELOG.md", DownloadURL: "https://github.com/x"}}
	return ChangelogService{
		ListReleases: func() ([]Release, error) {
			return []Release{
				{Tag: "v2.1.0-vt.1", Prerelease: true, Assets: asset},
				{Tag: "v2.0.0", Assets: asset},
				{Tag: "v1.28.0", Assets: asset},
				{Tag: "v1.27.0"},
			}, nil
		},
		Download: func(string) (string, error) { return text, nil },
	}
}

func TestChangelogRead(t *testing.T) {
	cases := []struct {
		name     string
		req      ChangelogRequest
		want     string
		upToDate bool
		wantErr  string
	}{
		{name: "everything since the installed version", req: ChangelogRequest{Current: "1.27.0"}, want: "2.0.0 1.28.0"},
		{name: "only what is newer", req: ChangelogRequest{Current: "1.28.0"}, want: "2.0.0"},
		{name: "up to date", req: ChangelogRequest{Current: "2.0.0"}, upToDate: true},
		{name: "dev build shows the target", req: ChangelogRequest{Current: "dev"}, want: "2.0.0"},
		{name: "one release", req: ChangelogRequest{Current: "2.0.0", Release: "1.28.0"}, want: "1.28.0"},
		{name: "release without a changelog", req: ChangelogRequest{Current: "2.0.0", Release: "v1.27.0"}, wantErr: "has no CHANGELOG.md"},
		{name: "unknown release", req: ChangelogRequest{Current: "2.0.0", Release: "9.9.9"}, wantErr: "not found"},
		{name: "pre-release missing its section", req: ChangelogRequest{Current: "2.0.0", PreRelease: true}, wantErr: "no section for release v2.1.0-vt.1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := changelogService(testChangelog).Read(c.req)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, r := range res.Releases {
				got = append(got, r.Version)
			}
			if strings.Join(got, " ") != c.want || res.UpToDate != c.upToDate {
				t.Errorf("got %v upToDate=%v, want %q upToDate=%v", got, res.UpToDate, c.want, c.upToDate)
			}
		})
	}
}

func TestChangelogRead_InvalidPublishedChangelog(t *testing.T) {
	_, err := changelogService("## nope\n").Read(ChangelogRequest{Current: "1.27.0"})
	if err == nil || !strings.Contains(err.Error(), "invalid changelog") {
		t.Errorf("err = %v, want an invalid changelog error", err)
	}
}

func TestChangelogRead_LocalFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "CHANGELOG.md")
	if err := os.WriteFile(file, []byte(testChangelog), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (ChangelogService{}).Read(ChangelogRequest{File: file}); err != nil {
		t.Errorf("valid file: %v", err)
	}
	res, err := (ChangelogService{}).Read(ChangelogRequest{File: file, Release: "v2.0.0"})
	if err != nil || len(res.Releases) != 1 {
		t.Errorf("Read = %+v, %v; want the 2.0.0 section", res, err)
	}
	if _, err := (ChangelogService{}).Read(ChangelogRequest{File: file, Release: "v3.0.0"}); err == nil {
		t.Error("a release without a section must fail")
	}
}
