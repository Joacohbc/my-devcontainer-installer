package service

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/docker"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/project"
)

type buildxReply struct {
	status int
	stdout string
}

// buildxRunner answers `docker buildx <verb>` from replies keyed by verb
// (inspect, create, imagetools, du, prune, version) and `docker context ...`
// with the "default" context; any other command gets fallback. A create that
// succeeds (or afterCreate, when set) changes what later inspects return.
// failOnBuilder fails every compose/buildx build routed to the CLI builder.
type buildxRunner struct {
	mu            sync.Mutex
	replies       map[string]buildxReply
	fallback      buildxReply
	afterCreate   *buildxReply
	failOnBuilder bool
	failUp        bool
	calls         [][]string
	envs          []map[string]string
}

func (r *buildxRunner) Run(_ context.Context, args []string, _ string, _ string, env map[string]string) (int, string, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(args) >= 2 && args[1] == "version" {
		return 0, "27.0.0", ""
	}
	r.calls = append(r.calls, args)
	r.envs = append(r.envs, env)
	if len(args) >= 3 && args[1] == "context" {
		if args[2] == "inspect" {
			return 0, "unix:///var/run/docker.sock\n", ""
		}
		return 0, "default\n", ""
	}
	if r.failUp && len(args) >= 2 && args[1] == "compose" && slices.Contains(args, "up") {
		return 1, "", ""
	}
	onBuilder := env["BUILDX_BUILDER"] != "" || slices.Contains(args, "--builder")
	if r.failOnBuilder && onBuilder && (args[1] == "compose" || slices.Contains(args, "build")) && !slices.Contains(args, "prune") && !slices.Contains(args, "du") {
		return 1, "", ""
	}
	if len(args) < 3 || args[1] != "buildx" {
		return r.fallback.status, r.fallback.stdout, ""
	}
	if r.replies == nil {
		r.replies = map[string]buildxReply{}
	}
	reply, ok := r.replies[args[2]]
	if !ok {
		reply = r.fallback
	}
	if args[2] == "create" {
		switch {
		case r.afterCreate != nil:
			r.replies["inspect"] = *r.afterCreate
		case reply.status == 0:
			r.replies["inspect"] = buildxReply{0, inspectRunning}
		}
	}
	return reply.status, reply.stdout, ""
}

func (r *buildxRunner) called(verb string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, call := range r.calls {
		if len(call) >= 3 && call[1] == "buildx" && call[2] == verb {
			return call
		}
	}
	return nil
}

// envOf returns the env of the first call containing token.
func (r *buildxRunner) envOf(token string) (map[string]string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, call := range r.calls {
		if slices.Contains(call, token) {
			return r.envs[i], true
		}
	}
	return nil, false
}

const inspectRunning = `Name:          devcontainer-cli
Driver:        docker-container

Nodes:
Name:      devcontainer-cli0
Endpoint:  unix:///var/run/docker.sock
Status:    running
`

const duOutput = `ID                                          RECLAIMABLE  SIZE     LAST ACCESSED
abc                                         true         1.2GB    2 hours ago
Shared:         0B
Private:        1.2GB
Reclaimable:    1.2GB
Total:          1.2GB
`

func TestBuilderBuildEnv_ExistingBuilderIsReused(t *testing.T) {
	runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {0, inspectRunning}}}
	t.Setenv("DOCKER_HOST", "")
	defer useFakeDocker(runner)()

	env := BuilderService{Report: nopReporter{}}.BuildEnv("FROM ubuntu:24.04\n")
	if env["BUILDX_BUILDER"] != domain.BuilderName {
		t.Fatalf("env = %v, want BUILDX_BUILDER=%s", env, domain.BuilderName)
	}
	if runner.called("create") != nil {
		t.Error("an existing builder must not be created again")
	}
}

func TestBuilderBuildEnv_CreatesMissingBuilder(t *testing.T) {
	runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {1, ""}}}
	t.Setenv("DOCKER_HOST", "")
	defer useFakeDocker(runner)()

	env := BuilderService{Report: nopReporter{}}.BuildEnv("FROM ubuntu:24.04\n")
	if env["BUILDX_BUILDER"] != domain.BuilderName {
		t.Fatalf("env = %v, want the CLI builder", env)
	}
	create := runner.called("create")
	want := []string{"docker", "buildx", "create", "--name", domain.BuilderName, "--driver", "docker-container", "--bootstrap"}
	if !slices.Equal(create, want) {
		t.Errorf("create call = %v, want %v", create, want)
	}
}

func TestBuilderBuildEnv_FallsBackToDefaultBuilder(t *testing.T) {
	cases := []struct {
		name       string
		dockerfile string
		replies    map[string]buildxReply
		remote     bool
	}{
		{"create fails", "FROM ubuntu:24.04\n", map[string]buildxReply{"inspect": {1, ""}, "create": {1, ""}}, false},
		{"named image parent", "FROM devcontainer-cli-img/android:latest\n", map[string]buildxReply{"inspect": {0, inspectRunning}}, false},
		{"project image parent", "FROM devcontainer-cli/node-abc:latest\n", map[string]buildxReply{"inspect": {0, inspectRunning}}, false},
		{"local-only registry ref", "FROM myimg:dev\n", map[string]buildxReply{"inspect": {0, inspectRunning}, "imagetools": {1, ""}}, false},
		{"remote docker host", "FROM ubuntu:24.04\n", map[string]buildxReply{"inspect": {0, inspectRunning}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &buildxRunner{replies: tc.replies}
			t.Setenv("DOCKER_HOST", "")
			defer useFakeDocker(runner)()
			if tc.remote {
				docker.SetHostOverride("me@remote")
				defer docker.ResetHostOverride()
			}
			if env := (BuilderService{Report: nopReporter{}}).BuildEnv(tc.dockerfile); env != nil {
				t.Errorf("env = %v, want nil (default builder)", env)
			}
		})
	}
}

func TestBuilderBuildEnv_NamedParentSkipsRegistryProbe(t *testing.T) {
	runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {0, inspectRunning}}}
	t.Setenv("DOCKER_HOST", "")
	defer useFakeDocker(runner)()

	BuilderService{Report: nopReporter{}}.BuildEnv("FROM devcontainer-cli-img/android:latest\n")
	if runner.called("imagetools") != nil {
		t.Error("a CLI-tagged parent is local by definition; no registry probe expected")
	}
	if runner.called("create") != nil {
		t.Error("a fallback build must not create the builder")
	}
}

func TestBuilderBuildEnvForDir(t *testing.T) {
	runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {0, inspectRunning}}}
	t.Setenv("DOCKER_HOST", "")
	defer useFakeDocker(runner)()
	svc := BuilderService{Report: nopReporter{}}

	empty := t.TempDir()
	if env := svc.BuildEnvForDir(empty); env != nil {
		t.Errorf("a build dir without Dockerfile has nothing to build: env = %v", env)
	}
	if len(runner.calls) != 0 {
		t.Errorf("no docker call expected without a Dockerfile: %v", runner.calls)
	}

	withDockerfile := t.TempDir()
	if err := os.WriteFile(filepath.Join(withDockerfile, "Dockerfile"), []byte("FROM ubuntu:24.04\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if env := svc.BuildEnvForDir(withDockerfile); env["BUILDX_BUILDER"] != domain.BuilderName {
		t.Errorf("env = %v, want the CLI builder", env)
	}
}

func TestBuilderStatus(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {1, ""}}}
		t.Setenv("DOCKER_HOST", "")
		defer useFakeDocker(runner)()
		status := BuilderService{Report: nopReporter{}}.Status()
		if status.Exists {
			t.Error("missing builder reported as existing")
		}
		if runner.called("create") != nil {
			t.Error("status must never create the builder")
		}
	})
	t.Run("running", func(t *testing.T) {
		runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {0, inspectRunning}, "du": {0, duOutput}}}
		t.Setenv("DOCKER_HOST", "")
		defer useFakeDocker(runner)()
		status := BuilderService{Report: nopReporter{}}.Status()
		want := BuilderStatus{Name: domain.BuilderName, Exists: true, Driver: "docker-container", State: "running", Endpoint: "unix:///var/run/docker.sock", Total: "1.2GB", Reclaimable: "1.2GB"}
		if status != want {
			t.Errorf("status = %+v, want %+v", status, want)
		}
	})
	t.Run("stopped is not booted", func(t *testing.T) {
		stopped := strings.Replace(inspectRunning, "running", "inactive", 1)
		runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {0, stopped}}}
		t.Setenv("DOCKER_HOST", "")
		defer useFakeDocker(runner)()
		status := BuilderService{Report: nopReporter{}}.Status()
		if status.State != "inactive" || status.Total != "" {
			t.Errorf("status = %+v, want inactive without size", status)
		}
		if runner.called("du") != nil {
			t.Error("du would boot a stopped builder")
		}
	})
}

func TestBuilderPrune(t *testing.T) {
	cases := []struct {
		all  bool
		want []string
	}{
		{false, []string{"docker", "buildx", "prune", "--builder", domain.BuilderName, "--force"}},
		{true, []string{"docker", "buildx", "prune", "--builder", domain.BuilderName, "--force", "--all"}},
	}
	for _, tc := range cases {
		runner := &buildxRunner{}
		restore := useFakeDocker(runner)
		if err := (BuilderService{Report: nopReporter{}}).Prune(tc.all); err != nil {
			t.Fatalf("Prune(%v): %v", tc.all, err)
		}
		if got := runner.called("prune"); !slices.Equal(got, tc.want) {
			t.Errorf("Prune(%v) = %v, want %v", tc.all, got, tc.want)
		}
		restore()
	}
}

func TestBuilderPruneReportsFailure(t *testing.T) {
	runner := &buildxRunner{replies: map[string]buildxReply{"prune": {1, ""}}}
	t.Setenv("DOCKER_HOST", "")
	defer useFakeDocker(runner)()
	if err := (BuilderService{Report: nopReporter{}}).Prune(false); err == nil {
		t.Fatal("a failed prune must be reported")
	}
}

func TestCleanBuildCache(t *testing.T) {
	running := map[string]buildxReply{"inspect": {0, inspectRunning}, "du": {0, duOutput}}
	cases := []struct {
		name      string
		replies   map[string]buildxReply
		opts      CleanOptions
		wantErr   bool
		wantPrune []string
	}{
		{"no builder is a no-op", map[string]buildxReply{"inspect": {1, ""}}, CleanOptions{Yes: true}, false, nil},
		{"dry run keeps the cache", running, CleanOptions{DryRun: true}, false, nil},
		{"non-interactive needs --yes", running, CleanOptions{}, true, nil},
		{"yes prunes", running, CleanOptions{Yes: true}, false, []string{"docker", "buildx", "prune", "--builder", domain.BuilderName, "--force"}},
		{"include-active prunes all", running, CleanOptions{Yes: true, All: true}, false, []string{"docker", "buildx", "prune", "--builder", domain.BuilderName, "--force", "--all"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &buildxRunner{replies: tc.replies}
			t.Setenv("DOCKER_HOST", "")
			defer useFakeDocker(runner)()
			_, err := PruneService{Report: nopReporter{}}.CleanBuildCache(tc.opts)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if got := runner.called("prune"); !slices.Equal(got, tc.wantPrune) {
				t.Errorf("prune call = %v, want %v", got, tc.wantPrune)
			}
		})
	}
}

func TestCleanAllPrunesBuildCache(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {0, inspectRunning}, "du": {0, duOutput}}}
	t.Setenv("DOCKER_HOST", "")
	defer useFakeDocker(runner)()

	if err := (PruneService{Report: nopReporter{}}).CleanAll(CleanOptions{Yes: true}); err != nil {
		t.Fatalf("CleanAll: %v", err)
	}
	if runner.called("prune") == nil {
		t.Errorf("clean all must prune the CLI build cache; calls=%v", runner.calls)
	}
}

func TestCleanAllWithoutBuilderLeavesBuildxAlone(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {1, ""}}}
	t.Setenv("DOCKER_HOST", "")
	defer useFakeDocker(runner)()

	if err := (PruneService{Report: nopReporter{}}).CleanAll(CleanOptions{Yes: true}); err != nil {
		t.Fatalf("CleanAll: %v", err)
	}
	if runner.called("prune") != nil || runner.called("create") != nil {
		t.Errorf("no builder: clean all must neither prune nor create; calls=%v", runner.calls)
	}
}

func writeBuildDir(t *testing.T, dockerfile string) string {
	t.Helper()
	dir := t.TempDir()
	if dockerfile != "" {
		if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte(dockerfile), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	compose := filepath.Join(dir, "docker-compose.yml")
	if err := os.WriteFile(compose, []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return compose
}

func TestGenerateBuildRunsOnCLIBuilder(t *testing.T) {
	compose := writeBuildDir(t, "FROM ubuntu:24.04\n")
	runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {0, inspectRunning}}}
	t.Setenv("DOCKER_HOST", "")
	defer useFakeDocker(runner)()

	if err := (GenerateService{Report: nopReporter{}}).Build(compose, false); err != nil {
		t.Fatalf("Build: %v", err)
	}
	env, ok := runner.envOf("build")
	if !ok || env["BUILDX_BUILDER"] != domain.BuilderName {
		t.Errorf("compose build env = %v, want BUILDX_BUILDER=%s", env, domain.BuilderName)
	}
}

func TestGeneratePullSkipsBuilder(t *testing.T) {
	compose := writeBuildDir(t, "")
	runner := &buildxRunner{}
	t.Setenv("DOCKER_HOST", "")
	defer useFakeDocker(runner)()

	if err := (GenerateService{Report: nopReporter{}}).Build(compose, true); err != nil {
		t.Fatalf("Build: %v", err)
	}
	if runner.called("inspect") != nil || runner.called("create") != nil {
		t.Errorf("a pull must not touch the builder; calls=%v", runner.calls)
	}
}

func TestUpBuildRunsOnCLIBuilder(t *testing.T) {
	compose := writeBuildDir(t, "FROM ubuntu:24.04\n")
	runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {0, inspectRunning}}}
	t.Setenv("DOCKER_HOST", "")
	defer useFakeDocker(runner)()

	if err := (LifecycleService{Report: nopReporter{}}).Up(compose, "demo", true); err != nil {
		t.Fatalf("Up: %v", err)
	}
	assertBuildThenUp(t, runner)
}

// assertBuildThenUp checks a routed up: one `compose build` on the CLI
// builder, then one `compose up -d` that neither builds nor carries the env.
func assertBuildThenUp(t *testing.T, runner *buildxRunner) {
	t.Helper()
	var builds, ups int
	for i, call := range runner.calls {
		if !slices.Contains(call, "compose") {
			continue
		}
		switch {
		case slices.Contains(call, "build"):
			builds++
			if runner.envs[i]["BUILDX_BUILDER"] != domain.BuilderName {
				t.Errorf("compose build env = %v, want the CLI builder", runner.envs[i])
			}
		case slices.Contains(call, "up"):
			ups++
			if slices.Contains(call, "--build") || runner.envs[i] != nil {
				t.Errorf("up after a routed build must not build again: %v env=%v", call, runner.envs[i])
			}
		}
	}
	if builds != 1 || ups != 1 {
		t.Errorf("builds=%d ups=%d, want 1 and 1; calls=%v", builds, ups, runner.calls)
	}
}

func TestUpFailureIsNotRetried(t *testing.T) {
	compose := writeBuildDir(t, "FROM ubuntu:24.04\n")
	runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {0, inspectRunning}}, failUp: true}
	t.Setenv("DOCKER_HOST", "")
	defer useFakeDocker(runner)()

	if err := (LifecycleService{Report: nopReporter{}}).Up(compose, "demo", true); err == nil {
		t.Fatal("a failing up must be reported")
	}
	ups := 0
	for _, call := range runner.calls {
		if slices.Contains(call, "compose") && slices.Contains(call, "up") {
			ups++
		}
	}
	if ups != 1 {
		t.Errorf("up ran %d times, want 1 (only the build is retried)", ups)
	}
}

func TestUpWithPresentImageSkipsBuilder(t *testing.T) {
	compose := writeBuildDir(t, "FROM ubuntu:24.04\n")
	runner := &buildxRunner{fallback: buildxReply{0, "devcontainer-cli/demo-abc:latest\n"}}
	t.Setenv("DOCKER_HOST", "")
	defer useFakeDocker(runner)()

	if err := (LifecycleService{Report: nopReporter{}}).Up(compose, "demo", false); err != nil {
		t.Fatalf("Up: %v", err)
	}
	if runner.called("inspect") != nil {
		t.Errorf("an up that builds nothing must not touch the builder; calls=%v", runner.calls)
	}
}

func TestUpWithMissingProjectImageRunsOnCLIBuilder(t *testing.T) {
	compose := writeBuildDir(t, "FROM ubuntu:24.04\n")
	runner := &missingImageRunner{buildxRunner: buildxRunner{
		replies:  map[string]buildxReply{"inspect": {0, inspectRunning}},
		fallback: buildxReply{0, "devcontainer-cli/demo-abc:latest\npostgres:16\n"},
	}}
	t.Setenv("DOCKER_HOST", "")
	defer useFakeDocker(runner)()

	if err := (LifecycleService{Report: nopReporter{}}).Up(compose, "demo", false); err != nil {
		t.Fatalf("Up: %v", err)
	}
	assertBuildThenUp(t, &runner.buildxRunner)
}

// missingImageRunner reports every `docker images -q` lookup as absent.
type missingImageRunner struct{ buildxRunner }

func (r *missingImageRunner) Run(ctx context.Context, args []string, stdio, cwd string, env map[string]string) (int, string, string) {
	if len(args) >= 2 && args[1] == "images" {
		return 0, "", ""
	}
	return r.buildxRunner.Run(ctx, args, stdio, cwd, env)
}

func TestBuilderBuildEnv_RejectsUnusableBuilder(t *testing.T) {
	cases := []struct {
		name      string
		inspect   string
		dockerEnv string
	}{
		{"wrong driver", strings.Replace(inspectRunning, "docker-container", "docker", 1), ""},
		{"error state", strings.Replace(inspectRunning, "Status:    running", "Status:    error", 1), ""},
		{"other context", strings.Replace(inspectRunning, "Endpoint:  unix:///var/run/docker.sock", "Endpoint:  other-ctx", 1), ""},
		{"DOCKER_HOST points elsewhere", inspectRunning, "unix:///run/user/1000/docker.sock"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DOCKER_HOST", tc.dockerEnv)
			runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {0, tc.inspect}}}
			defer useFakeDocker(runner)()
			if env := (BuilderService{Report: nopReporter{}}).BuildEnv("FROM ubuntu:24.04\n"); env != nil {
				t.Errorf("env = %v, want nil (default builder)", env)
			}
		})
	}
}

func TestBuilderBuildEnv_MatchingDockerHostIsAccepted(t *testing.T) {
	t.Setenv("DOCKER_HOST", "unix:///run/user/1000/docker.sock")
	inspect := strings.Replace(inspectRunning, "Endpoint:  unix:///var/run/docker.sock", "Endpoint:  unix:///run/user/1000/docker.sock", 1)
	runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {0, inspect}}}
	defer useFakeDocker(runner)()
	if env := (BuilderService{Report: nopReporter{}}).BuildEnv("FROM ubuntu:24.04\n"); env == nil {
		t.Error("a builder bound to the current DOCKER_HOST must be used")
	}
}

func TestBuilderBuildEnv_ConcurrentCreateIsTolerated(t *testing.T) {
	t.Setenv("DOCKER_HOST", "")
	runner := &buildxRunner{
		replies:     map[string]buildxReply{"inspect": {1, ""}, "create": {1, ""}},
		afterCreate: &buildxReply{0, inspectRunning},
	}
	defer useFakeDocker(runner)()
	if env := (BuilderService{Report: nopReporter{}}).BuildEnv("FROM ubuntu:24.04\n"); env == nil {
		t.Error("a builder another build created meanwhile must be used")
	}
}

func TestBuilderBuildEnv_BuildArgRefSkipsRegistryProbe(t *testing.T) {
	t.Setenv("DOCKER_HOST", "")
	runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {0, inspectRunning}}}
	defer useFakeDocker(runner)()
	if env := (BuilderService{Report: nopReporter{}}).BuildEnv("ARG BASE\nFROM ${BASE}\n"); env != nil {
		t.Errorf("env = %v, want nil for an ARG-substituted base", env)
	}
	if runner.called("imagetools") != nil {
		t.Error("an ARG-substituted ref cannot be probed")
	}
}

func TestBuilderStatus_BuildxUnavailable(t *testing.T) {
	t.Setenv("DOCKER_HOST", "")
	runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {1, ""}, "version": {1, ""}}}
	defer useFakeDocker(runner)()
	status := BuilderService{Report: nopReporter{}}.Status()
	if status.Exists || !status.Unavailable {
		t.Errorf("status = %+v, want buildx unavailable", status)
	}
}

func TestGenerateBuildRetriesOnDefaultBuilder(t *testing.T) {
	t.Setenv("DOCKER_HOST", "")
	compose := writeBuildDir(t, "FROM ubuntu:24.04\n")
	runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {0, inspectRunning}}, failOnBuilder: true}
	defer useFakeDocker(runner)()

	if err := (GenerateService{Report: nopReporter{}}).Build(compose, false); err != nil {
		t.Fatalf("a failure on the CLI builder must be retried on the default one: %v", err)
	}
	var builds []map[string]string
	for i, call := range runner.calls {
		if slices.Contains(call, "compose") && slices.Contains(call, "build") {
			builds = append(builds, runner.envs[i])
		}
	}
	if len(builds) != 2 || builds[0]["BUILDX_BUILDER"] == "" || builds[1]["BUILDX_BUILDER"] != "" {
		t.Errorf("compose build envs = %v, want one CLI-builder attempt then one default-builder retry", builds)
	}
}

func TestBuildImageUsesBuildxExplicitly(t *testing.T) {
	runner := &buildxRunner{}
	defer useFakeDocker(runner)()
	svc := BuilderService{Report: nopReporter{}}

	if _, err := svc.BuildImage("devcontainer-cli-img/x:latest", "/ctx", map[string]string{"BUILDX_BUILDER": domain.BuilderName}); err != nil {
		t.Fatal(err)
	}
	want := []string{"docker", "buildx", "build", "--builder", domain.BuilderName, "--load", "-t", "devcontainer-cli-img/x:latest", "/ctx"}
	if got := runner.calls[len(runner.calls)-1]; !slices.Equal(got, want) {
		t.Errorf("CLI-builder build = %v, want %v", got, want)
	}

	if _, err := svc.BuildImage("devcontainer-cli-img/x:latest", "/ctx", nil); err != nil {
		t.Fatal(err)
	}
	want = []string{"docker", "build", "-t", "devcontainer-cli-img/x:latest", "/ctx"}
	if got := runner.calls[len(runner.calls)-1]; !slices.Equal(got, want) {
		t.Errorf("default-builder build = %v, want %v", got, want)
	}
}

func TestBuildImageRetriesOnDefaultBuilder(t *testing.T) {
	runner := &buildxRunner{failOnBuilder: true}
	defer useFakeDocker(runner)()

	status, err := BuilderService{Report: nopReporter{}}.BuildImage("t", "/ctx", map[string]string{"BUILDX_BUILDER": domain.BuilderName})
	if err != nil || status != 0 {
		t.Fatalf("status=%d err=%v, want the retry to succeed", status, err)
	}
	if last := runner.calls[len(runner.calls)-1]; last[1] != "build" {
		t.Errorf("retry = %v, want a plain docker build", last)
	}
}

func TestUpdateOneRunsOnCLIBuilder(t *testing.T) {
	t.Setenv("DOCKER_HOST", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	projectDir := t.TempDir()
	config := &types.DevcontainerConfig{Mode: types.BuildModeCustom, Workspace: "demo", Image: "devcontainer-cli/demo-abc:latest"}
	paths := project.ProjectPaths(projectDir, config.Workspace)
	if err := os.MkdirAll(paths.BuildDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(paths.ComposeFile, []byte("services: {}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(paths.BuildDir, "Dockerfile"), []byte("FROM ubuntu:24.04\n"), 0o644)

	runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {0, inspectRunning}}}
	defer useFakeDocker(runner)()

	if _, ok := (UpdateService{Report: nopReporter{}}).UpdateOne(projectDir, config, false, true); !ok {
		t.Fatal("UpdateOne failed")
	}
	env, ok := runner.envOf("build")
	if !ok || env["BUILDX_BUILDER"] != domain.BuilderName {
		t.Errorf("compose build env = %v, want BUILDX_BUILDER=%s", env, domain.BuilderName)
	}
}

func TestCleanAllSkipsEmptyRunningBuildCache(t *testing.T) {
	t.Setenv("DOCKER_HOST", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	empty := strings.Replace(duOutput, "Reclaimable:    1.2GB", "Reclaimable:    0B", 1)
	runner := &buildxRunner{replies: map[string]buildxReply{"inspect": {0, inspectRunning}, "du": {0, empty}}}
	defer useFakeDocker(runner)()

	if err := (PruneService{Report: nopReporter{}}).CleanAll(CleanOptions{Yes: true}); err != nil {
		t.Fatalf("CleanAll: %v", err)
	}
	if runner.called("prune") != nil {
		t.Error("nothing reclaimable: clean all must not prune the build cache")
	}
}

func TestBuildRetryIsSkippedWhenCancelled(t *testing.T) {
	runner := &buildxRunner{failOnBuilder: true}
	defer useFakeDocker(runner)()
	ctx, cancel := context.WithCancel(context.Background())
	docker.SetContext(ctx)
	defer docker.SetContext(context.Background())

	calls := 0
	_, _ = BuilderService{Report: nopReporter{}}.withFallback(map[string]string{"BUILDX_BUILDER": domain.BuilderName}, func(map[string]string) (int, error) {
		calls++
		cancel()
		return 130, nil
	})
	if calls != 1 {
		t.Errorf("a cancelled build ran %d times, want 1", calls)
	}
}
