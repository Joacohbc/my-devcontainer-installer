package service

import (
	"fmt"
	"os"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
)

const (
	maxChangelogBytes = 5 * 1024 * 1024
	devVersion        = "dev"
)

// ChangelogService reads and validates the changelog attached to a release, or
// a local copy of it. The fetch functions default to GitHub.
type ChangelogService struct {
	ListReleases func() ([]Release, error)
	Download     func(url string) (string, error)
}

// ChangelogRequest selects what to read. File validates a local changelog
// instead of a published one; Release narrows the result to one version.
type ChangelogRequest struct {
	Current    string
	Release    string
	File       string
	PreRelease bool
}

// ChangelogResult holds the sections to show, newest first. Target is empty when
// a local file was validated without naming a release.
type ChangelogResult struct {
	Target   string
	UpToDate bool
	Releases []domain.ChangelogRelease
}

// Read validates the requested changelog and returns its relevant sections. It
// fails when the changelog is missing, malformed, or lacks the target release.
func (s ChangelogService) Read(req ChangelogRequest) (ChangelogResult, error) {
	if req.File != "" {
		return readLocalChangelog(req)
	}
	target, err := s.target(req)
	if err != nil {
		return ChangelogResult{}, err
	}
	if req.Release == "" && req.Current != devVersion && compareVersions(req.Current, target.Tag) >= 0 {
		return ChangelogResult{Target: target.Tag, UpToDate: true}, nil
	}
	changelog, err := s.fetch(target)
	if err != nil {
		return ChangelogResult{}, err
	}
	section, err := requireRelease(changelog, target.Tag)
	if err != nil {
		return ChangelogResult{}, err
	}
	if req.Release != "" || req.Current == devVersion {
		return ChangelogResult{Target: target.Tag, Releases: []domain.ChangelogRelease{section}}, nil
	}
	return ChangelogResult{Target: target.Tag, Releases: changelog.Between(req.Current, target.Tag)}, nil
}

func readLocalChangelog(req ChangelogRequest) (ChangelogResult, error) {
	data, err := os.ReadFile(req.File)
	if err != nil {
		return ChangelogResult{}, err
	}
	changelog, err := domain.ParseChangelog(string(data))
	if err != nil {
		return ChangelogResult{}, err
	}
	if req.Release == "" {
		return ChangelogResult{}, nil
	}
	section, err := requireRelease(changelog, req.Release)
	if err != nil {
		return ChangelogResult{}, err
	}
	return ChangelogResult{Target: req.Release, Releases: []domain.ChangelogRelease{section}}, nil
}

func requireRelease(changelog domain.Changelog, version string) (domain.ChangelogRelease, error) {
	section, ok := changelog.Release(version)
	if !ok {
		return domain.ChangelogRelease{}, fmt.Errorf("%s has no section for release %s", domain.ChangelogFileName, version)
	}
	return section, nil
}

func (s ChangelogService) target(req ChangelogRequest) (*Release, error) {
	list := s.ListReleases
	if list == nil {
		list = UpgradeService{}.ListReleases
	}
	releases, err := list()
	if err != nil {
		return nil, err
	}
	if req.Release != "" {
		for i := range releases {
			if !releases[i].Draft && compareVersions(releases[i].Tag, req.Release) == 0 {
				return &releases[i], nil
			}
		}
		return nil, fmt.Errorf("release %s not found among the %d most recent ones", req.Release, len(releases))
	}
	top, stable := pickTargets(releases)
	target := UpgradeService{}.ResolveTarget(top, stable, req.PreRelease)
	if target == nil {
		return nil, fmt.Errorf("no releases found")
	}
	return target, nil
}

func (s ChangelogService) fetch(rel *Release) (domain.Changelog, error) {
	assetURL := ""
	for _, a := range rel.Assets {
		if a.Name == domain.ChangelogFileName {
			assetURL = a.DownloadURL
		}
	}
	if assetURL == "" {
		return domain.Changelog{}, fmt.Errorf("release %s has no %s; its notes are at https://github.com/%s/releases/tag/%s", rel.Tag, domain.ChangelogFileName, selfUpdateRepo, rel.Tag)
	}
	download := s.Download
	if download == nil {
		download = downloadText
	}
	text, err := download(assetURL)
	if err != nil {
		return domain.Changelog{}, err
	}
	changelog, err := domain.ParseChangelog(text)
	if err != nil {
		return domain.Changelog{}, fmt.Errorf("release %s has an invalid changelog: %w", rel.Tag, err)
	}
	return changelog, nil
}

func downloadText(rawURL string) (string, error) {
	status, body, err := httpGet(rawURL, false, maxChangelogBytes)
	if err != nil {
		return "", err
	}
	if status != 200 {
		return "", fmt.Errorf("download failed: HTTP %d %s", status, rawURL)
	}
	return string(body), nil
}
