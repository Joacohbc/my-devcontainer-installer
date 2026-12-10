package service

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/docker"
)

// BuilderService manages the CLI's own BuildKit builder (D33): a
// docker-container builder whose layer cache lives in its own state volume,
// isolated from Docker's default builder.
type BuilderService struct {
	Report Reporter
}

// BuilderStatus describes the CLI's builder. Total and Reclaimable are only
// filled while the builder is running: measuring a stopped one would boot it.
type BuilderStatus struct {
	Name        string
	Exists      bool
	Unavailable bool
	Driver      string
	State       string
	Endpoint    string
	Total       string
	Reclaimable string
}

const builderDriver = "docker-container"

var builderLabel = fmt.Sprintf("the CLI's BuildKit builder (%s)", domain.BuilderName)

// BuildEnv returns the environment that routes a build of dockerfile to the
// CLI's builder (BUILDX_BUILDER), creating the builder when missing. It
// returns nil, so the build runs on Docker's default builder, when the
// builder cannot serve it: a remote docker host, an image only the local
// daemon holds (a derived build, D22), a builder that is unusable or bound to
// another docker endpoint, or buildx unable to create it.
func (s BuilderService) BuildEnv(dockerfile string) map[string]string {
	if docker.HostOverrideActive() {
		s.Report.Info("Remote docker host: building with Docker's default builder.")
		return nil
	}
	if reason := imageRefFallbackReason(dockerfile); reason != "" {
		s.Report.Info("%s: building with Docker's default builder.", reason)
		return nil
	}
	if reason := s.ensure(); reason != "" {
		s.Report.Warn("%s: building with Docker's default builder.", reason)
		return nil
	}
	return map[string]string{"BUILDX_BUILDER": domain.BuilderName}
}

// BuildEnvForDir is BuildEnv for the Dockerfile in buildDir. A build dir
// without one (mode=profiles or mode=image) has nothing to build: nil.
func (s BuilderService) BuildEnvForDir(buildDir string) map[string]string {
	data, err := os.ReadFile(filepath.Join(buildDir, "Dockerfile"))
	if err != nil {
		return nil
	}
	return s.BuildEnv(string(data))
}

// ComposeUp runs `docker compose up -d`. Compose builds when asked to (build)
// or when the project image is missing; when that build can run on the CLI
// builder it runs first as its own `compose build`, the only step the
// default-builder retry covers, and `up` then runs once without building: a
// failure of up itself (a busy port, an unhealthy dependency) is never
// mistaken for a build failure nor repeated.
func (s BuilderService) ComposeUp(composeFile string, build bool) (int, error) {
	var env map[string]string
	if build || projectImageMissing(composeFile) {
		env = s.BuildEnvForDir(filepath.Dir(composeFile))
	}
	args := []string{"up", "-d"}
	if env == nil {
		if build {
			args = append(args, "--build")
		}
		return docker.DockerCompose(composeFile, args, nil)
	}
	if status, err := s.Compose(composeFile, []string{"build"}, "", env); err != nil || status != 0 {
		return status, err
	}
	return docker.DockerCompose(composeFile, args, nil)
}

// Compose runs `docker compose -f composeFile <args>` on the builder env
// selects. A failure on the CLI builder is retried once on Docker's default
// builder: its BuildKit container does not share the daemon's registry
// mirrors, insecure registries or CA trust, so a pull the daemon can do may
// fail there, and a build must never fail because of the builder.
func (s BuilderService) Compose(composeFile string, args []string, cwd string, env map[string]string) (int, error) {
	return s.withFallback(env, func(env map[string]string) (int, error) {
		return docker.DockerCompose(composeFile, args, composeOptions(env, cwd))
	})
}

// BuildImage runs `docker buildx build --builder <cli builder> --load` when
// env routes to the CLI builder (--load hands the result to the daemon, where
// runs and derived builds use it) and a plain `docker build` otherwise, with
// the same retry as Compose. buildx is named explicitly: on an engine whose
// `docker build` is still the legacy client, BUILDX_BUILDER and --load would be
// ignored or rejected.
func (s BuilderService) BuildImage(tag, contextDir string, env map[string]string) (int, error) {
	return s.withFallback(env, func(env map[string]string) (int, error) {
		if env == nil {
			return docker.DockerInherit([]string{"build", "-t", tag, contextDir})
		}
		return docker.DockerInherit([]string{"buildx", "build", "--builder", domain.BuilderName, "--load", "-t", tag, contextDir})
	})
}

// withFallback retries a failed build on the default builder. An infra
// error (no daemon) or a cancelled run (Ctrl-C) is returned as is: retrying
// could not help.
func (s BuilderService) withFallback(env map[string]string, run func(map[string]string) (int, error)) (int, error) {
	status, err := run(env)
	if env == nil || err != nil || status == 0 || docker.Canceled() {
		return status, err
	}
	s.Report.Warn("Build on %s failed: retrying with Docker's default builder.", builderLabel)
	return run(nil)
}

// Status inspects the CLI's builder without creating it.
func (s BuilderService) Status() BuilderStatus {
	status := inspectBuilder()
	if status.State != "running" {
		return status
	}
	code, stdout, _, err := docker.DockerCapture([]string{"buildx", "du", "--builder", domain.BuilderName})
	if err == nil && code == 0 {
		status.Total = firstField(stdout, "Total:")
		status.Reclaimable = firstField(stdout, "Reclaimable:")
	}
	return status
}

// Prune removes the build cache of the CLI's builder only (booting it if it
// is stopped). all also drops internal and frontend records (buildx prune --all).
func (s BuilderService) Prune(all bool) error {
	args := []string{"buildx", "prune", "--builder", domain.BuilderName, "--force"}
	if all {
		args = append(args, "--all")
	}
	code, err := docker.DockerInherit(args)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("docker buildx prune --builder %s failed (exit %d)", domain.BuilderName, code)
	}
	return nil
}

// ensure makes the CLI builder ready and returns why it cannot be used, or ""
// when it can. A create that fails is re-inspected: a concurrent build may
// have created it first.
func (s BuilderService) ensure() string {
	status := inspectBuilder()
	if status.Unavailable {
		return "docker buildx is unavailable"
	}
	if !status.Exists {
		s.Report.Info("Creating %s...", builderLabel)
		_, _, _, _ = docker.DockerCapture([]string{"buildx", "create", "--name", domain.BuilderName, "--driver", builderDriver, "--bootstrap"})
		status = inspectBuilder()
		if !status.Exists {
			return fmt.Sprintf("could not create %s", builderLabel)
		}
	}
	switch {
	case status.Driver != builderDriver:
		return fmt.Sprintf("%s uses the %q driver, not %q", builderLabel, status.Driver, builderDriver)
	case status.State == "error":
		return fmt.Sprintf("%s is in an error state", builderLabel)
	case !endpointMatches(status.Endpoint):
		return fmt.Sprintf("%s targets docker endpoint %q, not the current one", builderLabel, status.Endpoint)
	}
	return ""
}

func inspectBuilder() BuilderStatus {
	status := BuilderStatus{Name: domain.BuilderName}
	code, stdout, _, err := docker.DockerCapture([]string{"buildx", "inspect", domain.BuilderName})
	if err != nil || code != 0 {
		status.Unavailable = !buildxAvailable()
		return status
	}
	status.Exists = true
	status.Driver = firstField(stdout, "Driver:")
	status.State = firstField(stdout, "Status:")
	status.Endpoint = firstField(stdout, "Endpoint:")
	return status
}

func buildxAvailable() bool {
	code, _, _, err := docker.DockerCapture([]string{"buildx", "version"})
	return err == nil && code == 0
}

// endpointMatches reports whether the builder's node endpoint (the docker
// context name or host it was created on) is the daemon docker targets now.
// A builder bound to another daemon would build and --load there while
// compose runs here. DOCKER_HOST, when set, must match exactly.
func endpointMatches(endpoint string) bool {
	if host := os.Getenv("DOCKER_HOST"); host != "" {
		return endpoint == host
	}
	context := strings.TrimSpace(firstLine(captureLines([]string{"context", "show"})))
	if context != "" && endpoint == context {
		return true
	}
	host := strings.TrimSpace(firstLine(captureLines([]string{"context", "inspect", "--format", "{{.Endpoints.docker.Host}}"})))
	return host != "" && endpoint == host
}

// imageRefFallbackReason returns why a Dockerfile cannot build on the CLI
// builder, or "" when it can: every image it pulls from must be resolvable
// in a registry, since a docker-container builder cannot read the daemon's
// image store.
func imageRefFallbackReason(dockerfile string) string {
	for _, ref := range domain.DockerfileImageRefs(dockerfile) {
		switch {
		case domain.IsCLIImageRef(ref):
			return fmt.Sprintf("Image %s is only available in the local daemon", ref)
		case strings.Contains(ref, "$"):
			return fmt.Sprintf("Image %s depends on a build argument", ref)
		case !registryResolves(ref):
			return fmt.Sprintf("Image %s could not be resolved in a registry", ref)
		}
	}
	return ""
}

// registryResolves reports whether ref can be pulled from a registry, which
// is the only place a docker-container builder looks for an image.
func registryResolves(ref string) bool {
	code, _, _, err := docker.DockerCapture([]string{"buildx", "imagetools", "inspect", ref})
	return err == nil && code == 0
}

// projectImageMissing reports whether `compose up` would have to build the
// stack's project image (a CLI-tagged image absent from the daemon, e.g. after
// 'system clean images').
func projectImageMissing(composeFile string) bool {
	for _, ref := range captureLines([]string{"compose", "-f", composeFile, "config", "--images"}) {
		if domain.IsCLIImageRef(ref) && !domain.LocalImageExists(ref, captureFunc()) {
			return true
		}
	}
	return false
}

// composeOptions carries the builder env (nil keeps compose on the default
// builder) and an optional working directory.
func composeOptions(env map[string]string, cwd string) *docker.ComposeOptions {
	if env == nil && cwd == "" {
		return nil
	}
	return &docker.ComposeOptions{CWD: cwd, Env: env}
}

// firstField returns the value after the first line starting with key.
func firstField(text, key string) string {
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if value, ok := strings.CutPrefix(trimmed, key); ok {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func firstLine(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return lines[0]
}
