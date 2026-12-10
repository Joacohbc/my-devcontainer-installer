package service

import (
	"fmt"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

// ValidateOptions carries what validation needs from the caller beyond the
// config itself. KeepWorkspace is set when the workspace name was pinned
// (--workspace, an already-persisted project): a collision then only warns
// instead of renaming it.
type ValidateOptions struct {
	Interactive   bool
	KeepWorkspace bool
	ProfileArg    string
	Registry      string
}

// Validate is the single gate every generation path (wizard, 'workspace init
// --no-interactive', 'agent create', 'workspace auto-init') passes before files
// are written: workspace naming, mode-specific image resolution, subnet and
// Docker name conflicts.
func (s GenerateService) Validate(cwd string, config *types.DevcontainerConfig, opts ValidateOptions) error {
	if err := s.validateWorkspace(cwd, config, opts); err != nil {
		return err
	}
	s.warnMissingSkillModules(config)
	if err := s.validateImageMode(config); err != nil {
		return err
	}
	if err := validateProfilesMode(config, opts); err != nil {
		return err
	}
	if !opts.Interactive {
		if config.Image == "" {
			return fmt.Errorf("invalid image name: %s", config.Image)
		}
		if err := domain.ValidateConfigFields(config); err != nil {
			return err
		}
	}
	if err := s.validateSubnet(config, opts.Interactive); err != nil {
		return err
	}
	return s.validateNameConflicts(config, opts.Interactive)
}

func (s GenerateService) validateWorkspace(cwd string, config *types.DevcontainerConfig, opts ValidateOptions) error {
	if config.Workspace == "" {
		config.Workspace = domain.ResolveWorkspace(cwd, config)
	}
	if !domain.IsValidDockerName(config.Workspace) {
		return fmt.Errorf("invalid workspace name: %s", config.Workspace)
	}
	unique := domain.UniqueWorkspaceName(cwd, config.Workspace)
	if unique == config.Workspace {
		return nil
	}
	if opts.KeepWorkspace {
		s.Report.Warn("Workspace name %q is already used by another project; container/network names may collide.", config.Workspace)
		return nil
	}
	s.Report.Info("Workspace name %q is taken by another project; using %q instead.", config.Workspace, unique)
	config.Workspace = unique
	return nil
}

// warnMissingSkillModules reports a skill whose tooling is absent instead of
// adding modules the user did not ask for: it would still install, then tell
// an agent to run something the image does not have.
func (s GenerateService) warnMissingSkillModules(config *types.DevcontainerConfig) {
	missing := domain.MissingSkillModules(config)
	if len(missing) == 0 {
		return
	}
	ids := make([]string, 0, len(missing))
	for _, id := range missing {
		ids = append(ids, string(id))
	}
	s.Report.Warn("The selected skills expect module(s) this project does not have: %s. Add them with --modules, or the skills will describe tools that are not installed.",
		strings.Join(ids, ", "))
}

// validateImageMode resolves a mode=image project's image once, wherever it
// came from (--image, the wizard, a profile's image:): a build definition must
// be built, a remote one is pulled and verified against the image contract.
func (s GenerateService) validateImageMode(config *types.DevcontainerConfig) error {
	if config.Mode != types.BuildModeImage {
		return nil
	}
	if config.Image == "" {
		return fmt.Errorf("mode=image requires --image <name> (run 'devcontainer-cli image list' to see available images)")
	}
	ref, err := ImageService{Report: s.Report}.RunnableRef(config.Image)
	if err != nil {
		return err
	}
	config.Image = ref
	return nil
}

func validateProfilesMode(config *types.DevcontainerConfig, opts ValidateOptions) error {
	if config.Mode != types.BuildModeProfiles {
		return nil
	}
	if err := RequireSingleProfile(opts.ProfileArg); err != nil {
		return err
	}
	if config.Remote == nil || config.Remote.Variant == "" {
		return fmt.Errorf("mode=profiles requires --profile (a [remote]-tagged profile id — run 'devcontainer-cli profile list' to see them)")
	}
	if err := RequireSingleProfile(config.Remote.Variant); err != nil {
		return err
	}
	if err := CheckRemoteVariant(config.Remote.Variant); err != nil {
		return err
	}
	if config.Image == "" {
		config.Image = domain.ResolveRemoteImage(config.Remote.Variant, domain.ResolveRegistry(opts.Registry, config.Remote.Registry))
	}
	return nil
}

// RequireSingleProfile rejects a comma-separated profile list wherever
// --profile names the single prebuilt image to pull (mode=profiles and
// 'container run').
func RequireSingleProfile(arg string) error {
	if len(splitProfileList(arg)) <= 1 {
		return nil
	}
	return fmt.Errorf("--profile accepts exactly one profile when it pulls a prebuilt image (mode=profiles, container run), got %q; multiple profiles can only be combined with mode=custom", arg)
}

// ValidatePullProfile accepts a --profile that names exactly one profile with a
// published image.
func ValidatePullProfile(arg string) error {
	if err := RequireSingleProfile(arg); err != nil {
		return err
	}
	return CheckRemoteVariant(arg)
}

// CheckRemoteVariant accepts a profile id only when it has a published image:
// a profile that exists but was never published (e.g. a user profile) would
// just fail the pull, so it is pointed at the local-build path instead.
func CheckRemoteVariant(variant string) error {
	p, ok := catalog.Resolve(variant, domain.ProfileDirs()...)
	if ok && p.Remote {
		return nil
	}
	if ok {
		return fmt.Errorf("profile %q has no published remote image, so it cannot be pulled. For a project, build it locally with 'devcontainer-cli agent create --mode custom --profile %s'; for a throwaway container, define an image with 'devcontainer-cli image create <name> --from-profile %s', build it with 'devcontainer-cli image build <name>', then run 'devcontainer-cli container run --image <name> --no-interactive'", variant, variant, variant)
	}
	return fmt.Errorf("unknown profile: %s. Run 'devcontainer-cli profile list' to see available profiles", variant)
}

func splitProfileList(arg string) []string {
	var out []string
	for _, part := range strings.Split(arg, ",") {
		if t := strings.TrimSpace(part); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func (s GenerateService) validateSubnet(config *types.DevcontainerConfig, interactive bool) error {
	if config.Compose.Subnet == "" {
		return nil
	}
	used := s.UsedSubnets(domain.WorkspaceNetworkNames(config.Workspace)...)
	resolved, err := ResolveSubnet(config.Compose.Subnet, used, interactive)
	if err != nil {
		return err
	}
	if resolved == config.Compose.Subnet {
		return nil
	}
	if config.Compose.Subnet == domain.DefaultSubnet {
		s.Report.Info("Subnet %s is taken by another Docker network; using %s instead.", config.Compose.Subnet, resolved)
	} else {
		s.Report.Warn("Subnet %s is taken by another Docker network; using %s instead.", config.Compose.Subnet, resolved)
	}
	config.Compose.Subnet = resolved
	return nil
}

// ResolveSubnet returns the subnet the project should use, moving off a taken
// one. The built-in default is reassigned in both modes: nobody chose it, so no
// decision is taken away from the user. A subnet the user pinned is theirs, so
// outside interactive mode a clash is reported instead of quietly changing it.
func ResolveSubnet(subnet string, used []domain.CidrRange, interactive bool) (string, error) {
	clash := domain.SubnetConflict(subnet, used)
	if clash == nil {
		return subnet, nil
	}
	free := domain.FindFreeSubnet(subnet, used)
	if free == subnet {
		return "", fmt.Errorf("subnet %s overlaps with existing Docker network %s and no free subnet is available. Remove the conflicting network", subnet, domain.FormatCidr(*clash))
	}
	if subnet != domain.DefaultSubnet && !interactive {
		return "", fmt.Errorf("subnet %s overlaps with existing Docker network %s. Set compose.subnet to %s in devcontainer.config.json or remove the conflicting network", subnet, domain.FormatCidr(*clash), free)
	}
	return free, nil
}

func (s GenerateService) validateNameConflicts(config *types.DevcontainerConfig, interactive bool) error {
	conflicts := s.NameConflicts(config)
	if len(conflicts) == 0 {
		return nil
	}
	s.Report.Warn("\nDocker name conflicts detected:")
	for _, c := range conflicts {
		s.Report.Warn("   - %s '%s' already exists (project: %s)", c.Kind, c.Name, c.Owner)
	}
	if !interactive || s.Prompt == nil {
		return fmt.Errorf("docker name conflicts. Change workspace name or remove existing resources")
	}
	ok, err := s.Prompt.Confirm("Continue anyway?")
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("aborted due to name conflicts. Change workspace name or remove existing resources")
	}
	return nil
}
