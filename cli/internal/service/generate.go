package service

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/assets"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/docker"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/project"
)

// resolveHostBuildIDs records the host user's UID/GID on the config so a
// local-cached image bakes them (matching the workspace owner without a runtime
// remap). They are transient — resolved fresh on every Plan, never persisted —
// and only set when not already provided (so callers/tests can override).
func resolveHostBuildIDs(config *types.DevcontainerConfig) {
	if config.BuildUID == 0 {
		config.BuildUID = os.Getuid()
	}
	if config.BuildGID == 0 {
		config.BuildGID = os.Getgid()
	}
}

// buildArgs returns the Dockerfile build args derived from the host ids, or nil
// when they are unset (the Dockerfile ARG defaults then apply). It is the single
// source for both the compose build block and the image fingerprint.
func buildArgs(config *types.DevcontainerConfig) map[string]string {
	if config.BuildUID <= 0 || config.BuildGID <= 0 {
		return nil
	}
	return map[string]string{
		"USER_UID": strconv.Itoa(config.BuildUID),
		"USER_GID": strconv.Itoa(config.BuildGID),
	}
}

// UsedSubnets returns the Docker subnets already in use, for conflict
// detection. Pass the networks that must not count as a conflict — a project's
// own network above all, which is already allocated with exactly the subnet the
// project is about to ask for.
func (s GenerateService) UsedSubnets(ignoreNetworks ...string) []domain.CidrRange {
	return domain.ListUsedSubnets(captureFunc(), ignoreNetworks...)
}

// NameConflicts returns managed-resource name clashes for the config.
func (s GenerateService) NameConflicts(config *types.DevcontainerConfig) []domain.Conflict {
	return domain.FindConflicts(config, docker.IsDockerAvailable(), captureFunc())
}

// GenerateService turns a resolved DevcontainerConfig into the rendered build
// artifacts and runs the optional build/pull. The cli layer resolves every
// decision (flags, wizard, confirmations) and feeds the finished config in;
// this service owns the rendering, fingerprinting and docker orchestration.
type GenerateService struct {
	Report Reporter
	Prompt Prompter
	// OverridingFlags names the command-line flags given alongside the wizard.
	// They are applied again after it, so they win over the matching answers,
	// and the review screen says so.
	OverridingFlags []string
}

// GeneratePlan is the rendered output for a config, together with the image
// identity and whether a cached local image already satisfies it.
type GeneratePlan struct {
	Dockerfile     string
	Compose        string
	Env            string
	Image          string
	Fingerprint    string
	CachedImageHit bool
}

// Plan renders the Dockerfile, compose and env for the config. For local
// builds with a Dockerfile it first computes the content fingerprint and
// derives the image tag from it (and the origin), so the compose file names
// exactly the image the fingerprint describes; then it reports whether that
// image already exists locally. copyContents maps each referenced build-helper
// file to its on-disk content so the fingerprint reflects the scripts baked
// into the image. Plan records the fingerprint and image on config.
func (s GenerateService) Plan(config *types.DevcontainerConfig, copyContents map[string]string) (GeneratePlan, error) {
	resolveHostBuildIDs(config)
	config.Owner = domain.RegistryOwnerID()
	if config.Mode == types.BuildModeCustom && config.Dockerfile.From != "" && config.Dockerfile.BaseRef == "" {
		dir := domain.UserImageDir()
		if err := (ImageService{Report: s.Report}).ensureParent(config.Dockerfile.From, dir); err != nil {
			return GeneratePlan{}, err
		}
		if err := resolveBaseImage(config, dir); err != nil {
			return GeneratePlan{}, err
		}
	}

	dockerfile, err := domain.GenerateDockerfile(config)
	if err != nil {
		return GeneratePlan{}, err
	}

	plan := GeneratePlan{}
	if config.Mode == types.BuildModeCustom && dockerfile != "" {
		moduleIDs := make([]string, 0, len(config.Dockerfile.Modules))
		for _, m := range config.Dockerfile.Modules {
			moduleIDs = append(moduleIDs, string(m.ID))
		}
		args := buildArgs(config)
		if config.Dockerfile.BaseRef != "" {
			if args == nil {
				args = map[string]string{}
			}
			args["BASE_IMAGE_ID"] = baseImageID(config.Dockerfile.BaseRef)
		}
		config.Fingerprint = domain.ComputeFingerprint(dockerfile, copyContents, moduleIDs, args)
		if config.ImageKind != types.ImageKindNamed {
			config.Image = domain.ContentImageTag(config.ResolvedOrigin(), config.Fingerprint)
		}
		// Labels carry the fingerprint and are stripped before hashing, so this
		// second render changes only the LABEL instruction.
		if dockerfile, err = domain.GenerateDockerfile(config); err != nil {
			return GeneratePlan{}, err
		}
		plan.Fingerprint = config.Fingerprint
		plan.CachedImageHit = domain.LocalImageExists(config.Image, captureFunc())
	}

	compose, err := domain.GenerateCompose(config)
	if err != nil {
		return GeneratePlan{}, err
	}
	plan.Dockerfile = dockerfile
	plan.Compose = compose
	plan.Env = domain.GenerateEnv(config)
	plan.Image = config.Image
	return plan, nil
}

// Build runs "docker compose build" (or "pull" for remote images) for the
// generated compose file, reporting progress. It returns an error if the
// command exits non-zero.
func (s GenerateService) Build(composeFile string, remote bool) error {
	action := "build"
	if remote {
		action = "pull"
		s.Report.Info("Pulling image...")
	} else {
		s.Report.Info("Building...")
	}
	builder := BuilderService{Report: s.Report}
	var env map[string]string
	if !remote {
		env = builder.BuildEnvForDir(filepath.Dir(composeFile))
	}
	status, err := builder.Compose(composeFile, []string{action}, "", env)
	if err != nil {
		return err
	}
	if status != 0 {
		return fmt.Errorf("docker compose %s failed (exit %d)", action, status)
	}
	if !remote {
		// A rebuild supersedes the previous image (a new content tag, or the same
		// tag leaving the old one dangling). The caller records the project
		// before building, so only images nothing references are collected.
		PruneService{Report: s.Report}.CollectProjectImages()
	}
	return nil
}

// MaterializeCustomScripts copies custom scripts defined in config to buildDir.
func (s GenerateService) MaterializeCustomScripts(config *types.DevcontainerConfig, buildDir string) ([]string, error) {
	names, err := domain.CollectCustomScriptFiles(config)
	if err != nil {
		return nil, err
	}
	for _, sc := range config.Dockerfile.Scripts {
		if sc.Source == "" {
			continue
		}
		data, rerr := domain.ReadCustomScript(sc)
		if rerr != nil {
			return nil, rerr
		}
		for _, warning := range domain.LintCustomScript(sc, data) {
			s.Report.Warn("%s", warning)
		}
		if werr := os.WriteFile(filepath.Join(buildDir, sc.BuildFile()), data, 0o755); werr != nil {
			return nil, werr
		}
	}
	return names, nil
}

// PrepareBuildDir sets up build directories, copies assets and returns file contents map.
func (s GenerateService) PrepareBuildDir(config *types.DevcontainerConfig, paths project.Paths) (map[string]string, []string, error) {
	buildDir := paths.BuildDir
	skipBuildArtifacts := config.Mode == types.BuildModeProfiles || config.Mode == types.BuildModeImage

	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		return nil, nil, err
	}

	var copyFiles, postScriptFiles, customScripts []string
	if !skipBuildArtifacts {
		copyFiles, _ = domain.CollectRequiredCopyFiles(config)
		postScriptFiles, _ = domain.CollectRequiredPostScriptFiles(config)

		var err error
		customScripts, err = s.MaterializeCustomScripts(config, buildDir)
		if err != nil {
			return nil, nil, err
		}

		referenced := slices.Concat(copyFiles, postScriptFiles, customScripts)
		if missing := assets.ValidateRequiredFiles(referenced, buildDir); len(missing) > 0 {
			return nil, nil, fmt.Errorf("missing required script(s) (not embedded in binary or %s): %s", buildDir, strings.Join(missing, ", "))
		}

		if len(copyFiles) > 0 {
			pre := assets.Preflight(copyFiles, buildDir)
			if len(pre.Missing) > 0 {
				return nil, nil, fmt.Errorf("missing required scripts: %s", strings.Join(pre.Missing, ", "))
			}
		}
		if len(postScriptFiles) > 0 {
			pre := assets.Preflight(postScriptFiles, buildDir)
			if len(pre.Missing) > 0 {
				return nil, nil, fmt.Errorf("missing required post-install scripts: %s", strings.Join(pre.Missing, ", "))
			}
		}
	}

	copyContents := map[string]string{}
	for _, f := range slices.Concat(copyFiles, postScriptFiles, customScripts) {
		if data, rerr := os.ReadFile(filepath.Join(buildDir, f)); rerr == nil {
			copyContents[f] = string(data)
		}
	}

	if !skipBuildArtifacts {
		// The shared-volumes catalogue is rendered from catalog.AllSharedVolumes
		// rather than kept as a second copy in shell. Adding an entry changes
		// what the image's entrypoint links, so it feeds the fingerprint.
		table := catalog.RenderSharedVolumesTable()
		if werr := os.WriteFile(filepath.Join(buildDir, types.SharedVolumesTableFileName), []byte(table), 0o644); werr != nil {
			return nil, nil, werr
		}
		copyContents[types.SharedVolumesTableFileName] = table
	}

	if err := WriteContextFile(config, buildDir); err != nil {
		return nil, nil, err
	}
	return copyContents, postScriptFiles, nil
}

// WriteOptions decides how existing files are treated: a file the CLI did not
// generate is only replaced with Force, or after a confirmation when
// Interactive; an existing .env is replaced without asking unless Interactive.
type WriteOptions struct {
	Interactive bool
	Force       bool
}

// WriteFiles writes the rendered Dockerfile, docker-compose.yml and .env. Every
// generation path goes through it, so a hand-written file is never clobbered
// silently and a failed write is a failed generation.
func (s GenerateService) WriteFiles(paths project.Paths, plan *GeneratePlan, config *types.DevcontainerConfig, opts WriteOptions) error {
	if plan.Dockerfile == "" {
		s.Report.Warn("Skipped Dockerfile (mode=%s).", config.Mode)
	} else if err := s.writeGenerated(paths.DockerfilePath, "Dockerfile", plan.Dockerfile, opts); err != nil {
		return err
	}
	if err := s.writeGenerated(paths.ComposeFile, "docker-compose.yml", plan.Compose, opts); err != nil {
		return err
	}
	if len(config.Env) == 0 && config.Compose.Subnet == "" {
		return nil
	}
	return s.writeEnv(paths.EnvPath, plan.Env, opts)
}

func (s GenerateService) writeGenerated(path, label, content string, opts WriteOptions) error {
	overwrite, err := s.mayOverwrite(path, label, opts)
	if err != nil {
		return err
	}
	if !overwrite {
		s.Report.Warn("Skipped %s.", label)
		return nil
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", label, err)
	}
	s.Report.Success("%s generated.", label)
	return nil
}

func (s GenerateService) mayOverwrite(path, label string, opts WriteOptions) (bool, error) {
	if opts.Force {
		return true, nil
	}
	if _, err := os.Stat(path); err != nil {
		return true, nil
	}
	if assets.IsGeneratedFile(path) {
		return true, nil
	}
	if !opts.Interactive || s.Prompt == nil {
		return false, fmt.Errorf("%s exists and is not auto-generated. Remove it and re-run the same command", label)
	}
	return s.Prompt.Confirm(fmt.Sprintf("%s exists and was not generated by this CLI. Overwrite?", label))
}

func (s GenerateService) writeEnv(path, content string, opts WriteOptions) error {
	if _, err := os.Stat(path); err == nil && opts.Interactive && s.Prompt != nil {
		ok, err := s.Prompt.Confirm(".env exists. Overwrite?")
		if err != nil {
			return err
		}
		if !ok {
			s.Report.Warn("Kept the existing .env.")
			return nil
		}
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("writing .env: %w", err)
	}
	s.Report.Success(".env written.")
	return nil
}

// WriteContextFile writes the project's CONTEXT.md into buildDir for every build
// mode. It is bind-mounted into the container (domain.ContextMount) instead of
// baked into the image, so it never feeds the fingerprint: it names the
// workspace path, and baking it made every workspace's image unique. It must
// always exist, or Docker would create a directory in its place on `up`.
func WriteContextFile(config *types.DevcontainerConfig, buildDir string) error {
	contextDoc, err := domain.GenerateContext(contextConfig(config))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(buildDir, types.ContextFileName), []byte(contextDoc), 0o644)
}

// contextConfig is the config CONTEXT.md is generated from. The document is
// mounted, never baked, so it must describe everything the image has, not
// only the modules this project adds: a prebuilt profile image's modules, a
// named image's modules (read from its label) or, for a derived build, the
// parent's modules too. Lookups are best-effort; what cannot be resolved is
// simply not described.
func contextConfig(config *types.DevcontainerConfig) *types.DevcontainerConfig {
	var inherited []types.SelectedModule
	switch config.Mode {
	case types.BuildModeProfiles:
		if config.Remote != nil {
			if p, ok := catalog.Resolve(config.Remote.Variant); ok {
				inherited = selectedModules(p.Modules)
			}
		}
	case types.BuildModeImage:
		if parent, err := domain.ResolveImageParent(config.Image, captureFunc()); err == nil {
			inherited = parent.Modules
		}
	default:
		if config.Dockerfile.From != "" && config.Dockerfile.BaseRef == "" {
			_ = resolveBaseImage(config, domain.UserImageDir())
		}
		inherited = config.Dockerfile.BaseModules
	}
	if len(inherited) == 0 && config.Mode == types.BuildModeCustom {
		return config
	}
	c := *config
	c.Mode = types.BuildModeCustom
	c.Dockerfile = types.DockerfileConfig{
		Modules: append(append([]types.SelectedModule{}, inherited...), config.Dockerfile.Modules...),
		Scripts: config.Dockerfile.Scripts,
	}
	return &c
}

// ImageExists reports whether image is present in the local daemon now.
func (s GenerateService) ImageExists(image string) bool {
	return domain.LocalImageExists(image, captureFunc())
}
