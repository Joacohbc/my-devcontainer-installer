package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/cli/logger"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/project"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

// Flag names for the default generate command flow.
const (
	flagMode          = "mode"
	flagRegistry      = "registry"
	flagModules       = "modules"
	flagServices      = "services"
	flagImage         = "image"
	flagWorkspace     = "workspace"
	flagPorts         = "ports"
	flagVolumes       = "volumes"
	flagSharedVolumes = "shared-volumes"
	flagProfile       = "profile"
	flagScript        = "script"
	flagSkills        = "skills"
	flagSkillsMode    = "skills-mode"
	flagForwardPorts  = "forward-ports"
	flagNoInteractive = "no-interactive"
	flagForcePrompt   = "force-prompt"
	flagForce         = "force"
	flagBuild         = "build"
	flagVersion       = "version"
)

func addGenerateFlags(cmd *cobra.Command) {
	addConfigFlags(cmd)
	f := cmd.Flags()
	addInteractiveFlag(cmd)
	f.Bool(flagForcePrompt, false, "Prompt even if config file exists")
	f.Bool(flagForce, false, "Overwrite existing files without prompting")
	addBuildFlag(cmd, false, "Run 'docker compose build/pull' after generating")
	f.Bool(flagVersion, false, "Print the CLI version")
}

// addConfigFlags declares the flags that describe a project config, shared by
// 'workspace init' and 'agent create' so the two cannot drift.
func addConfigFlags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.String(flagMode, "", "Build mode: custom (default, full local build), profiles (pull a prebuilt image), or image (use a reusable image)")
	f.String(flagRegistry, "", "Container registry prefix for remote images (overrides global)")
	f.String(flagModules, "", "Comma-separated dockerfile modules (e.g. nodejs,golang,rust)")
	f.String(flagServices, "", "Comma-separated compose services (e.g. mongo,postgres,redis)")
	f.String(flagImage, "", "Image to run under mode=image: an image definition name (see 'image list'; a build definition must be built first, a remote one is pulled and verified) or a registry reference. Ignored for mode=custom, whose image is named by origin and content: devcontainer-cli/<profiles>-<hash>")
	f.String(flagWorkspace, "", "Workspace name (default: current dir name)")
	f.String(flagPorts, "", "Ports to publish on the devcontainer (e.g. 8080:80,5432:5432); bound to 127.0.0.1 unless an IP is given; 'none' clears them")
	f.String(flagVolumes, "", "Extra volume mounts on the devcontainer (e.g. myvol:/data,./cache:/cache); 'none' clears them")
	f.String(flagForwardPorts, "", "Ports 'access forward' tunnels when called with no argument (e.g. 3000,8080:80, reverse:5432 for a host port reachable inside the container); 'none' clears them")
	addSharedVolumesFlag(cmd)
	f.String(flagProfile, "", "Apply profile(s): comma-separated module bundles for mode=custom (e.g. 'nodejs,my-tools'), or a single pull target for mode=profiles (must be [remote]-tagged). See 'profile list'.")
	f.StringArray(flagScript, nil, "Custom script to add, as <path>[:build|start|service|manual] (default build); repeatable. build bakes it into the image, start runs once per container, service runs as background service on every start, manual only copies it to ~/post-script/")
	f.String(flagSkills, "", "Comma-separated agent skills installed into the project workspace; implies the nodejs module. See 'config skill list' (built-in + your own)")
	f.String(flagSkillsMode, "", "How the project's agent skills get installed: manual (default — you run 'install-skills') or auto (on every container start, writing into the workspace unprompted)")

	completeProfileFunc := func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return completeCSV(toComplete, profileIDs(false)), cobra.ShellCompDirectiveNoFileComp
	}
	_ = cmd.RegisterFlagCompletionFunc(flagProfile, completeProfileFunc)
	_ = cmd.RegisterFlagCompletionFunc(flagSkills, func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return completeCSV(toComplete, catalog.AgentSkillIDs(domain.SkillDirs()...)), cobra.ShellCompDirectiveNoFileComp
	})
	_ = cmd.RegisterFlagCompletionFunc(flagSkillsMode, staticCompletion(string(types.SkillModeAuto), string(types.SkillModeManual)))
	_ = cmd.RegisterFlagCompletionFunc(flagMode, staticCompletion(string(types.BuildModeCustom), string(types.BuildModeProfiles), string(types.BuildModeImage)))
	_ = cmd.RegisterFlagCompletionFunc(flagModules, func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return completeCSV(toComplete, catalog.ModuleIDs()), cobra.ShellCompDirectiveNoFileComp
	})
	completeServiceFunc := func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return completeCSV(toComplete, catalog.ServiceIDs()), cobra.ShellCompDirectiveNoFileComp
	}
	_ = cmd.RegisterFlagCompletionFunc(flagServices, completeServiceFunc)
	_ = cmd.RegisterFlagCompletionFunc(flagImage, completeImageNames)
}

// profileIDs lists profile ids for completion on the shared --profile flag.
// remoteOnly restricts the list to profiles with a published prebuilt image —
// its only caller for that is 'run', which always pulls. Everywhere else every
// known profile is offered, since --profile also selects a mode=custom module
// bundle, where a local-build-only user profile is valid too.
func profileIDs(remoteOnly bool) []string {
	ids := make([]string, 0)
	for _, p := range catalog.All(domain.ProfileDirs()...) {
		if remoteOnly && !p.Remote {
			continue
		}
		ids = append(ids, p.ID)
	}
	return ids
}

type genFlags struct {
	interactive    bool
	forcePrompt    bool
	force          bool
	build          *bool // nil = ask
	image          string
	workspace      string
	withModules    []string
	services       []string
	ports          *[]string // nil = not set (keep existing); non-nil overrides
	volumes        *[]string // nil = not set (keep existing); non-nil overrides
	sharedVolumes  *[]string // nil = not set (keep existing); non-nil overrides
	mode           string
	registry       string
	profile        string
	profileModules []string
	scripts        []types.CustomScript
	skills         []types.SkillID
	skillsMode     string
	// profileSkills and profileSkillsMode come from the applied profile and lose
	// to the explicit flags above.
	profileSkills     []types.SkillID
	profileSkillsMode types.SkillMode
	forwardPorts      *[]string // nil = not set (keep existing); non-nil overrides
	// profilePorts and profileForwardPorts come from the applied profile and lose
	// to the explicit flags above.
	profilePorts        []string
	profileForwardPorts []string
	// profileTemplate is the resolved profile, whose project-level settings
	// (services, volumes, env, image) are applied before the explicit flags.
	profileTemplate *catalog.Profile
	// keepWorkspace is set when the workspace name must not be auto-uniquified: the
	// user pinned it with --workspace, or it was already persisted for this project.
	// Derived in initAndConfigure, not parsed from a flag.
	keepWorkspace bool
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// addSharedVolumesFlag adds --shared-volumes with one wording and completion
// on every command that mounts module shared volumes.
func addSharedVolumesFlag(cmd *cobra.Command) {
	cmd.Flags().String(flagSharedVolumes, "", "Comma-separated reusable module shared volumes to mount (e.g. java,claude-code); all = every volume the selected modules offer, none = no shared volumes; see 'config volume list'")
	_ = cmd.RegisterFlagCompletionFunc(flagSharedVolumes, func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return completeCSV(toComplete, append([]string{"all", "none"}, catalog.SharedVolumeIDs()...)), cobra.ShellCompDirectiveNoFileComp
	})
}

// parseClearableCSV reads a CSV flag where the literal "none" clears the list
// (returns an empty, non-nil slice). Entries are trimmed and stored verbatim.
func parseClearableCSV(get func(string) (string, error), flag string) []string {
	raw, _ := get(flag)
	items := splitCSV(raw)
	if len(items) == 1 && items[0] == "none" {
		return []string{}
	}
	return items
}

// parsePortsFlag reads the --ports CSV. "none" (or an empty value) clears the
// published ports; otherwise each entry is a docker port spec stored verbatim
// (the generator binds specs without an explicit IP to 127.0.0.1).
func parsePortsFlag(get func(string) (string, error)) []string {
	return parseClearableCSV(get, flagPorts)
}

// validateForwardPorts checks tunnel specs with the parser that will open them,
// rather than with the compose validator: their middle field is a compose
// service name ("5432:postgres:5432"), which is not a port, and they may carry
// a "reverse:" direction prefix, which compose knows nothing about.
func validateForwardPorts(specs []string) error {
	for _, spec := range specs {
		if _, err := service.ParseTunnelSpec(spec, "", false); err != nil {
			return fmt.Errorf("invalid forward port %q: %w", spec, err)
		}
	}
	return nil
}

func populateProfileFlags(g *genFlags) error {
	if g.profile == "" {
		return nil
	}
	if g.mode == string(types.BuildModeProfiles) {
		if err := service.RequireSingleProfile(g.profile); err != nil {
			return err
		}
	}
	names := splitCSV(g.profile)
	p, err := catalog.ResolveComposed(names, domain.ProfileDirs()...)
	if err != nil {
		return err
	}
	scripts, serr := domain.ProfileScripts(p)
	if serr != nil {
		return serr
	}
	g.scripts = append(g.scripts, scripts...)
	if serr := domain.ValidateSkills(types.SkillsConfig{Mode: p.SkillsMode, Skills: p.Skills}); serr != nil {
		return fmt.Errorf("profile %q: %w", p.ID, serr)
	}
	g.profileModules = p.Modules
	g.profileSkills, g.profileSkillsMode = p.Skills, p.SkillsMode
	if verr := domain.ValidatePortSpecs(p.Ports); verr != nil {
		return fmt.Errorf("profile %q: %w", p.ID, verr)
	}
	if verr := validateForwardPorts(p.ForwardPorts); verr != nil {
		return fmt.Errorf("profile %q: %w", p.ID, verr)
	}
	g.profilePorts, g.profileForwardPorts = p.Ports, p.ForwardPorts
	g.profileTemplate = &p
	return nil
}

func parseGenFlags(cmd *cobra.Command) (*genFlags, error) {
	f := cmd.Flags()
	g := &genFlags{
		interactive: interactiveFlag(cmd),
	}
	g.forcePrompt, _ = f.GetBool(flagForcePrompt)
	g.force, _ = f.GetBool(flagForce)
	g.image, _ = f.GetString(flagImage)
	g.workspace, _ = f.GetString(flagWorkspace)
	g.mode, _ = f.GetString(flagMode)
	g.registry, _ = f.GetString(flagRegistry)
	g.profile, _ = f.GetString(flagProfile)

	if err := populateProfileFlags(g); err != nil {
		return nil, err
	}

	if f.Changed(flagSkills) {
		raw, _ := f.GetString(flagSkills)
		for _, id := range splitCSV(raw) {
			g.skills = append(g.skills, types.SkillID(id))
		}
	}
	g.skillsMode, _ = f.GetString(flagSkillsMode)
	if err := domain.ValidateSkills(types.SkillsConfig{Mode: types.SkillMode(g.skillsMode), Skills: g.skills}); err != nil {
		return nil, err
	}

	specs, _ := f.GetStringArray(flagScript)
	for _, spec := range specs {
		s, serr := domain.ParseScriptSpec(spec)
		if serr != nil {
			return nil, serr
		}
		g.scripts = append(g.scripts, s)
	}

	if f.Changed(flagBuild) {
		val, _ := f.GetBool(flagBuild)
		g.build = &val
	}

	if f.Changed(flagModules) {
		w, _ := f.GetString(flagModules)
		g.withModules = splitCSV(w)
	}
	if f.Changed(flagServices) {
		s, _ := f.GetString(flagServices)
		g.services = splitCSV(s)
	}
	if f.Changed(flagPorts) {
		ports := parsePortsFlag(f.GetString)
		g.ports = &ports
	}
	if f.Changed(flagVolumes) {
		volumes := parseClearableCSV(f.GetString, flagVolumes)
		g.volumes = &volumes
	}
	if f.Changed(flagForwardPorts) {
		forward := parseClearableCSV(f.GetString, flagForwardPorts)
		if err := validateForwardPorts(forward); err != nil {
			return nil, err
		}
		g.forwardPorts = &forward
	}
	if f.Changed(flagSharedVolumes) {
		sv := parseClearableCSV(f.GetString, flagSharedVolumes)
		g.sharedVolumes = &sv
	}

	if g.mode != "" {
		if g.mode != string(types.BuildModeCustom) && g.mode != string(types.BuildModeProfiles) && g.mode != string(types.BuildModeImage) {
			return nil, fmt.Errorf("invalid --mode: %s. Expected one of: %s", g.mode, strings.Join([]string{string(types.BuildModeCustom), string(types.BuildModeProfiles), string(types.BuildModeImage)}, ", "))
		}
	}
	// --profile is validated against the [remote] tag only once the effective
	// mode is known (validateConfig): it is shared with mode=custom, where any
	// profile — including a [local]-only user profile — is valid.
	return g, nil
}

// runGenerate orchestrates the default config/generation/build workflow.
func runGenerate(cmd *cobra.Command, _ []string) error {
	if v, _ := cmd.Flags().GetBool(flagVersion); v {
		console.Info("%s", version)
		return nil
	}

	flags, err := parseGenFlags(cmd)
	if err != nil {
		return err
	}

	console.Header("\nDevContainer Dockerfile Builder")
	console.NewLine()

	cwd, err := currentDir()
	if err != nil {
		return err
	}

	svc := generateService()

	// Stage 1: Load and configure options (via prompts if required)
	config, err := initAndConfigure(cwd, flags, svc)
	if err != nil {
		return err
	}

	// Stage 2: Validate the configuration and check for name or subnet overlaps
	if err := validateConfig(cwd, config, flags, svc); err != nil {
		return err
	}

	paths := project.ProjectPaths(cwd, config.Workspace)

	// Stage 3: Prepare the workspace build directory and assets
	copyContents, postScriptFiles, err := prepareBuildDir(cwd, config, paths)
	if err != nil {
		return err
	}

	plan, err := svc.Plan(config, copyContents)
	if err != nil {
		return err
	}
	config.Fingerprint = plan.Fingerprint
	config.Image = plan.Image
	if plan.CachedImageHit {
		logger.Std().Debug("cache hit", "image", config.Image, "fp", plan.Fingerprint[:12])
	}

	// Stage 4: Write Dockerfile, docker-compose.yml, and .env files
	if err := writeGeneratedFiles(config, &plan, paths, flags); err != nil {
		return err
	}

	// Stage 5: Save project status, update .gitignore, and trigger docker compose build/pull
	return saveAndPostProcess(cwd, config, &plan, paths, flags, svc, postScriptFiles)
}

// initAndConfigure initializes config models and resolves variants and wizard flows.
func initAndConfigure(cwd string, flags *genFlags, svc service.GenerateService) (*types.DevcontainerConfig, error) {
	existing, err := domain.LoadConfig(cwd)
	if err != nil {
		return nil, fmt.Errorf("%w. Fix or remove it before generating, so it is not overwritten", err)
	}
	var config *types.DevcontainerConfig
	if existing != nil {
		config = existing
	} else {
		config = domain.DefaultConfig(cwd)
	}
	// Only a brand-new project with no pinned name gets its workspace auto-uniquified;
	// an explicit --workspace or an already-persisted project keeps its name stable.
	flags.keepWorkspace = flags.workspace != "" || existing != nil

	// Resolve the profile early so its modules populate our flags. Under
	// mode=custom a profile carries no compose services, so applying one clears
	// the DB services (applyGenFlags skips that under mode=profiles, where
	// --profile instead just names the pull target).
	if flags.profile != "" {
		// Apply profile values to config as base/defaults early so they are pre-selected if prompts are forced
		if err := applyGenFlags(config, flags); err != nil {
			return nil, err
		}
	}

	needsPrompts := flags.forcePrompt ||
		(existing == nil && flags.interactive && len(flags.withModules) == 0 && flags.mode == "")

	if needsPrompts {
		config, err = svc.Configure(config, cwd, console)
		if err != nil {
			return nil, err
		}
	} else if flags.interactive && flags.mode == string(types.BuildModeProfiles) && flags.profile == "" &&
		(config.Remote == nil || config.Remote.Variant == "") {
		picked, perr := console.Select("Profile:", service.ProfileChoices(domain.ProfileDirs()...), service.Option{Value: "nodejs"})
		if perr != nil {
			return nil, perr
		}
		flags.profile = picked.Value
	}

	// The full wizard already asks about skills via skillsStep; outside it,
	// still ask when nothing already decided them — no --skill, and no
	// --profile (which is its own quick shortcut and already skips the
	// build-mode/variant prompts the same way; a profile's own skills, if any,
	// stand as the answer) — so a bare 'devcontainer-cli --with nodejs' does
	// not silently skip the question the wizard would have asked. Setting
	// config.Skills directly (not flags.skills) is what lets an explicit
	// "none" answer clear an existing selection: applyGenFlags only overrides
	// config.Skills.Skills when flags.skills/profileSkills is non-empty, so it
	// leaves this alone.
	if !needsPrompts && flags.interactive && flags.profile == "" && len(flags.skills) == 0 {
		if effectiveBuildMode(config, flags) == types.BuildModeCustom && len(catalog.AllAgentSkills(domain.SkillDirs()...)) > 0 {
			selected, serr := svc.SelectSkills(config.Skills, console)
			if serr != nil {
				return nil, serr
			}
			config.Skills = selected
		}
	}

	if err := applyGenFlags(config, flags); err != nil {
		return nil, err
	}
	return config, nil
}

// validateConfig runs the shared generation gate (service.GenerateService.Validate)
// with the options the parsed flags imply.
func validateConfig(cwd string, config *types.DevcontainerConfig, flags *genFlags, svc service.GenerateService) error {
	svc.Report, svc.Prompt = console, console
	return svc.Validate(cwd, config, service.ValidateOptions{
		Interactive:   flags.interactive,
		KeepWorkspace: flags.keepWorkspace,
		ProfileArg:    flags.profile,
		Registry:      flags.registry,
	})
}

// prepareBuildDir constructs the build target filesystem structure and validates dependencies.
func prepareBuildDir(_ string, config *types.DevcontainerConfig, paths project.Paths) (map[string]string, []string, error) {
	return generateService().PrepareBuildDir(config, paths)
}

func writeGeneratedFiles(config *types.DevcontainerConfig, plan *service.GeneratePlan, paths project.Paths, flags *genFlags) error {
	return generateService().WriteFiles(paths, plan, config, service.WriteOptions{Interactive: flags.interactive, Force: flags.force})
}

// saveAndPostProcess finalizes local configurations and optionally triggers local build pipelines.
func saveAndPostProcess(cwd string, config *types.DevcontainerConfig, plan *service.GeneratePlan, paths project.Paths, flags *genFlags, svc service.GenerateService, postScriptFiles []string) error {
	if err := domain.SaveConfig(config, cwd); err != nil {
		return err
	}
	console.Success("Saved devcontainer.config.json")

	if _, err := (service.GitRepoService{Report: console, Prompt: console}).EnsureRepo(cwd, flags.interactive); err != nil {
		return err
	}

	// Kept interactive-only: it asks before appending to a file the user owns,
	// and --no-interactive means no prompts. A repository created just above by
	// an explicit opt-in still gets its entries on the next interactive run.
	if flags.interactive {
		if err := maybeUpdateGitignore(cwd, config.Workspace); err != nil {
			return err
		}
	}

	printLayoutMessage(config.Workspace, len(postScriptFiles) > 0)

	isRemote := config.Mode == types.BuildModeProfiles
	build := flags.build
	imageReady := false
	// Re-checked here: prompts sit between Plan and this point, and a shared
	// image can be collected meanwhile when another project is destroyed.
	if plan.CachedImageHit && build == nil && svc.ImageExists(config.Image) {
		skip := false
		build = &skip
		imageReady = true
		console.Success("✓ Local-cached image is up to date — skipping build.")
	}
	if build == nil && flags.interactive {
		label := "Run 'docker compose build' now?"
		if isRemote {
			label = "Run 'docker compose pull' now?"
		}
		ans, cerr := console.ConfirmDefault(label, true)
		if cerr != nil {
			return cerr
		}
		build = &ans
	}

	// Recorded before building: the build garbage-collects project images no
	// registered project references, and this project's new image must already
	// be one of them.
	domain.RecordProject(cwd, config, "")
	if build != nil && *build {
		// A failed build is a failed command. It used to be reported as a
		// warning with a zero exit, which reads as success to anything that is
		// not a human watching the scroll — a script, or 'agent create' — and
		// sends it on to use an image that was never produced. The generated
		// files and the saved config above survive either way, so returning the
		// error costs nothing and loses no work.
		if berr := svc.Build(paths.ComposeFile, isRemote); berr != nil {
			return berr
		}
		imageReady = true
	}
	if build == nil || !*build {
		console.Done()
	}
	console.NewLine()
	if flags.interactive && imageReady {
		return offerUpAndAccess(interactiveNextSteps(paths.ComposeFile, config.Workspace))
	}
	console.Info(upHint)
	return nil
}

func generateService() service.GenerateService {
	return service.GenerateService{Report: console, Prompt: console}
}

// mergeCustomScripts adds the incoming scripts to the existing ones, replacing
// an entry with the same build-dir name so re-running with the same profile
// re-copies the script (picking up an edit) instead of duplicating it.
func mergeCustomScripts(existing, incoming []types.CustomScript) []types.CustomScript {
	out := append([]types.CustomScript{}, existing...)
	for _, s := range incoming {
		replaced := false
		for i, cur := range out {
			if cur.BuildFile() == s.BuildFile() {
				out[i], replaced = s, true
				break
			}
		}
		if !replaced {
			out = append(out, s)
		}
	}
	return out
}

// effectiveBuildMode is the mode this invocation ends up in: --mode when it was
// passed, and otherwise the one the project is already persisted with — so a
// regenerate that does not re-pass the flag still reads as the mode it is in.
func effectiveBuildMode(config *types.DevcontainerConfig, flags *genFlags) types.BuildMode {
	if flags.mode != "" {
		return types.BuildMode(flags.mode)
	}
	return config.Mode
}

// applyProfileBundle pre-fills the flags a mode=custom --profile stands for: its
// modules, and the empty service list every profile means (a profile carries
// none). Under mode=profiles the same flag names the pull target instead and
// must touch neither.
func applyProfileBundle(config *types.DevcontainerConfig, flags *genFlags) error {
	if flags.profile == "" || effectiveBuildMode(config, flags) == types.BuildModeProfiles {
		return nil
	}
	var profileModules []string
	if flags.profileModules != nil {
		profileModules = flags.profileModules
	} else {
		names := splitCSV(flags.profile)
		p, err := catalog.ResolveComposed(names, domain.ProfileDirs()...)
		if err != nil {
			return err
		}
		profileModules = p.Modules
	}
	if flags.withModules == nil {
		flags.withModules = profileModules
	}
	// A profile with no services of its own still replaces the project's: the
	// template defines the stack.
	if flags.services == nil && (flags.profileTemplate == nil || len(flags.profileTemplate.Services) == 0) {
		flags.services = []string{}
	}
	config.Origin = strings.Join(splitCSV(flags.profile), "-")
	return nil
}

func applyGenFlags(config *types.DevcontainerConfig, flags *genFlags) error {
	if err := applyProfileBundle(config, flags); err != nil {
		return err
	}
	if flags.profileTemplate != nil {
		// The template sees the explicit mode, so it never switches a mode the
		// caller pinned (the --mode assignment below would also win).
		if flags.mode != "" {
			config.Mode = types.BuildMode(flags.mode)
		}
		if err := domain.ApplyProfileTemplate(config, *flags.profileTemplate); err != nil {
			return err
		}
	}

	// Scripts come from the profile and from --script; they are persisted in the
	// config so a regenerated project no longer depends on either.
	if len(flags.scripts) > 0 {
		config.Dockerfile.Scripts = mergeCustomScripts(config.Dockerfile.Scripts, flags.scripts)
	}

	// An explicit --skill/--skills-mode wins over the profile's, like --with does
	// over the profile's modules.
	if len(flags.skills) > 0 {
		config.Skills.Skills = flags.skills
	} else if len(flags.profileSkills) > 0 {
		config.Skills.Skills = flags.profileSkills
	}
	if flags.skillsMode != "" {
		config.Skills.Mode = types.SkillMode(flags.skillsMode)
	} else if flags.profileSkillsMode != "" {
		config.Skills.Mode = flags.profileSkillsMode
	}

	if flags.mode != "" {
		config.Mode = types.BuildMode(flags.mode)
	}
	if flags.workspace != "" {
		config.Workspace = flags.workspace
	}
	if flags.withModules != nil {
		var modules []types.SelectedModule
		for _, id := range flags.withModules {
			found := false
			for _, m := range config.Dockerfile.Modules {
				if string(m.ID) == id {
					modules = append(modules, m)
					found = true
					break
				}
			}
			if !found {
				modules = append(modules, types.SelectedModule{ID: types.ModuleID(id), Options: map[string]any{}})
			}
		}
		config.Dockerfile.Modules = modules
	}
	if flags.services != nil {
		var services []types.SelectedService
		for _, id := range flags.services {
			services = append(services, types.SelectedService{ID: types.ServiceID(id), Options: service.ServiceOptionsOf(config.Compose.Services, id)})
		}
		config.Compose.Services = services
	}
	// An explicit --ports/--forward-ports wins over the profile's, like --with
	// does over its modules.
	if flags.ports != nil {
		config.Compose.Ports = *flags.ports
	} else if len(flags.profilePorts) > 0 {
		config.Compose.Ports = flags.profilePorts
	}
	if flags.forwardPorts != nil {
		config.ForwardPorts = *flags.forwardPorts
	} else if len(flags.profileForwardPorts) > 0 {
		config.ForwardPorts = flags.profileForwardPorts
	}
	if flags.volumes != nil {
		config.Compose.Volumes = *flags.volumes
	}
	if flags.mode == string(types.BuildModeProfiles) || config.Mode == types.BuildModeProfiles {
		variant := flags.profile
		if variant == "" && config.Remote != nil {
			variant = config.Remote.Variant
		}
		if variant == "" {
			variant = "nodejs"
		}
		perProject := ""
		if config.Remote != nil {
			perProject = config.Remote.Registry
		}
		if flags.registry != "" {
			perProject = flags.registry
		}
		config.Remote = &types.RemoteConfig{Variant: variant, Registry: perProject}
	}
	if flags.image != "" {
		config.Image = flags.image
	} else if config.Mode == types.BuildModeProfiles && config.Remote != nil {
		config.Image = domain.ResolveRemoteImage(config.Remote.Variant, domain.ResolveRegistry(flags.registry, config.Remote.Registry))
	}

	// Last, because --with rewrites the module list above and the skills module
	// has to survive that: it is derived from the selected skills, not chosen.
	domain.ApplySelectedSkills(config)

	if flags.sharedVolumes != nil {
		resolved, err := domain.ResolveSharedVolumeSelection(config, *flags.sharedVolumes)
		if err != nil {
			return err
		}
		config.Compose.SharedVolumes = resolved
	}
	return nil
}

// gitignoreEntries are the patterns added when the user accepts the gitignore prompt.
var gitignoreEntries = []string{
	".dc_*/",
	"devcontainer.config.json",
}

// maybeUpdateGitignore checks whether cwd is a git repo and, if so, offers to
// append devcontainer-cli patterns to .gitignore.
func maybeUpdateGitignore(cwd, workspace string) error {
	if _, err := os.Stat(filepath.Join(cwd, ".git")); err != nil {
		return nil // not a git repo
	}

	gitignorePath := filepath.Join(cwd, ".gitignore")

	// Read existing content (file may not exist yet).
	existing := ""
	if data, err := os.ReadFile(gitignorePath); err == nil {
		existing = string(data)
	}

	// Collect entries that are not already present.
	var missing []string
	for _, entry := range gitignoreEntries {
		if !strings.Contains(existing, entry) {
			missing = append(missing, entry)
		}
	}
	if len(missing) == 0 {
		return nil // nothing to add
	}

	_ = workspace // workspace is available if we want per-workspace entries later
	console.NewLine()
	console.Warn("Git repo detected. The following patterns are not in .gitignore:")
	for _, e := range missing {
		console.Warn("  %s", e)
	}

	ok, err := console.ConfirmDefault("Add them to .gitignore?", true)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}

	block := "\n# devcontainer-cli\n" + strings.Join(missing, "\n") + "\n"
	f, err := os.OpenFile(gitignorePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("could not open .gitignore: %w", err)
	}
	defer f.Close()
	if _, err := f.WriteString(block); err != nil {
		return fmt.Errorf("could not write .gitignore: %w", err)
	}
	console.Success(".gitignore updated.")
	return nil
}

func printLayoutMessage(workspace string, hasPostScripts bool) {
	root := ".dc_" + workspace
	console.NewLine()
	console.Bar()
	console.Header("Generated layout under %s/", root)
	console.Bar()
	console.Info("  %s        Dockerfile, docker-compose.yml, .env, helper .sh", console.Bold("build/"))
	console.Info("               → docker compose -f %s/build/docker-compose.yml up -d", root)
	if hasPostScripts {
		console.Info("  %s  Baked into the image, run them inside the container", console.Bold("post-script"))
		console.Info("               → ~/post-script/<script>.sh")
	}
	console.Bar()
	console.NewLine()
}
