package service

import (
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/project"
)

// GenerateRequest carries the options of the two gates a generation passes.
type GenerateRequest struct {
	Validate ValidateOptions
	Write    WriteOptions
}

// GenerateResult is what a generation produced, for the caller's build and
// next-step decisions.
type GenerateResult struct {
	Plan        GeneratePlan
	Paths       project.Paths
	PostScripts []string
}

// Generate is the single generation pipeline (D39) behind the wizard,
// 'workspace init --no-interactive', 'agent create' and 'workspace auto-init':
// validate, prepare the build dir, plan the image, write the generated files,
// save the config and register the project. Registration happens before any
// build, which garbage-collects images no registered project references.
func (s GenerateService) Generate(cwd string, config *types.DevcontainerConfig, req GenerateRequest) (GenerateResult, error) {
	if err := s.Validate(cwd, config, req.Validate); err != nil {
		return GenerateResult{}, err
	}
	paths := project.ProjectPaths(cwd, config.Workspace)
	copyContents, postScripts, err := s.PrepareBuildDir(config, paths)
	if err != nil {
		return GenerateResult{}, err
	}
	plan, err := s.Plan(config, copyContents)
	if err != nil {
		return GenerateResult{}, err
	}
	config.Fingerprint = plan.Fingerprint
	config.Image = plan.Image
	if err := s.WriteFiles(paths, &plan, config, req.Write); err != nil {
		return GenerateResult{}, err
	}
	if err := domain.SaveConfig(config, cwd); err != nil {
		return GenerateResult{}, err
	}
	s.Report.Success("Saved devcontainer.config.json")
	domain.RecordProject(cwd, config, "")
	return GenerateResult{Plan: plan, Paths: paths, PostScripts: postScripts}, nil
}
