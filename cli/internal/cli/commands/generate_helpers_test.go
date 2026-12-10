package commands

import (
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
)

// validateConfig runs the generation gate with the options runGenerate derives
// from flags, so tests can check the flag-to-gate mapping without writing.
func validateConfig(cwd string, config *types.DevcontainerConfig, flags *genFlags, svc service.GenerateService) error {
	svc.Report, svc.Prompt = console, console
	return svc.Validate(cwd, config, generateRequest(flags).Validate)
}
