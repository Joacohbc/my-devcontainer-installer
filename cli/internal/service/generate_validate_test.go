package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/project"
)

// takenSubnetRunner reports one foreign Docker network holding the default
// subnet, so generation has to move off it.
type takenSubnetRunner struct{ fakeRunner }

func (r *takenSubnetRunner) Run(ctx context.Context, args []string, dir, stdin string, env map[string]string) (int, string, string) {
	if len(args) >= 3 && args[1] == "network" && args[2] == "ls" {
		return 0, "foreign-net-id\n", ""
	}
	if len(args) >= 3 && args[1] == "network" && args[2] == "inspect" {
		return 0, "foreign-net " + domain.DefaultSubnet + "\n", ""
	}
	return r.fakeRunner.Run(ctx, args, dir, stdin, env)
}

func initGoProject(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func autoInit(opts InitOptions) (*types.DevcontainerConfig, error) {
	opts.NoBuild, opts.NoUp = true, true
	return InitService{Report: nopReporter{}, Prompt: scriptedPrompter{}}.Init(opts)
}

// auto-init used to keep the built-in default subnet even when another Docker
// network held it, so a second project failed later in 'compose up' with
// "Pool overlaps". It now goes through the same gate as the wizard.
func TestInitMovesOffATakenDefaultSubnet(t *testing.T) {
	dir := initGoProject(t)
	defer useFakeDocker(&takenSubnetRunner{})()

	cfg, err := autoInit(InitOptions{TargetDir: dir})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if cfg.Compose.Subnet == domain.DefaultSubnet || cfg.Compose.Subnet == "" {
		t.Errorf("subnet = %q, want a free subnet instead of the taken default", cfg.Compose.Subnet)
	}
}

// D21.5: an invalid profile fails auto-init. Under mode=profiles the error was
// discarded and the project was left in mode=profiles with no profile at all.
func TestInitModeProfilesRejectsUnknownProfile(t *testing.T) {
	dir := initGoProject(t)
	defer useFakeDocker(&fakeRunner{})()

	_, err := autoInit(InitOptions{TargetDir: dir, Mode: string(types.BuildModeProfiles), Profile: "no-such-profile"})
	if err == nil || !strings.Contains(err.Error(), "unknown profile") {
		t.Fatalf("err = %v, want an unknown-profile error", err)
	}
}

func TestInitModeProfilesRequiresAProfile(t *testing.T) {
	dir := initGoProject(t)
	defer useFakeDocker(&fakeRunner{})()

	_, err := autoInit(InitOptions{TargetDir: dir, Mode: string(types.BuildModeProfiles)})
	if err == nil || !strings.Contains(err.Error(), "requires --profile") {
		t.Fatalf("err = %v, want a missing-profile error", err)
	}
}

func TestInitModeProfilesRejectsAProfileList(t *testing.T) {
	dir := initGoProject(t)
	defer useFakeDocker(&fakeRunner{})()

	_, err := autoInit(InitOptions{TargetDir: dir, Mode: string(types.BuildModeProfiles), Profile: "nodejs,python"})
	if err == nil || !strings.Contains(err.Error(), "exactly one profile") {
		t.Fatalf("err = %v, want a single-profile error", err)
	}
}

func TestInitModeProfilesPullsTheNamedProfile(t *testing.T) {
	dir := initGoProject(t)
	defer useFakeDocker(&fakeRunner{})()

	cfg, err := autoInit(InitOptions{TargetDir: dir, Mode: string(types.BuildModeProfiles), Profile: "nodejs"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if cfg.Remote == nil || cfg.Remote.Variant != "nodejs" {
		t.Fatalf("remote = %+v, want the nodejs variant", cfg.Remote)
	}
	if !strings.Contains(cfg.Image, "devcontainer-nodejs") {
		t.Errorf("image = %q, want the published nodejs image", cfg.Image)
	}
}

func TestInitRejectsAnInvalidWorkspaceName(t *testing.T) {
	dir := initGoProject(t)
	defer useFakeDocker(&fakeRunner{})()

	_, err := autoInit(InitOptions{TargetDir: dir, Workspace: "Not A Docker Name!"})
	if err == nil || !strings.Contains(err.Error(), "invalid workspace name") {
		t.Fatalf("err = %v, want an invalid-workspace error", err)
	}
}

func TestInitKeepsAHandWrittenDockerfile(t *testing.T) {
	dir := initGoProject(t)
	defer useFakeDocker(&fakeRunner{})()
	paths := project.ProjectPaths(dir, "app")
	if err := os.MkdirAll(filepath.Dir(paths.DockerfilePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.DockerfilePath, []byte("FROM scratch\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := autoInit(InitOptions{TargetDir: dir}); err == nil || !strings.Contains(err.Error(), "not auto-generated") {
		t.Fatalf("err = %v, want a refusal to overwrite the hand-written Dockerfile", err)
	}
	data, _ := os.ReadFile(paths.DockerfilePath)
	if string(data) != "FROM scratch\n" {
		t.Error("the hand-written Dockerfile must survive")
	}
}

func TestWriteFilesForceOverwritesAHandWrittenFile(t *testing.T) {
	dir := t.TempDir()
	paths := project.Paths{DockerfilePath: filepath.Join(dir, "Dockerfile"), ComposeFile: filepath.Join(dir, "docker-compose.yml")}
	if err := os.WriteFile(paths.DockerfilePath, []byte("FROM scratch\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan := &GeneratePlan{Dockerfile: "FROM generated\n", Compose: "services: {}\n"}
	if err := (GenerateService{Report: nopReporter{}}).WriteFiles(paths, plan, &types.DevcontainerConfig{}, WriteOptions{Force: true}); err != nil {
		t.Fatalf("WriteFiles: %v", err)
	}
	data, _ := os.ReadFile(paths.DockerfilePath)
	if string(data) != "FROM generated\n" {
		t.Errorf("Dockerfile = %q, want the generated content", data)
	}
}

// A write that fails is a failed generation, not a reported success.
func TestWriteFilesReportsAFailedWrite(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no", "such", "dir")
	paths := project.Paths{
		DockerfilePath: filepath.Join(missing, "Dockerfile"),
		ComposeFile:    filepath.Join(missing, "docker-compose.yml"),
		EnvPath:        filepath.Join(missing, ".env"),
	}
	plan := &GeneratePlan{Dockerfile: "FROM x\n", Compose: "services: {}\n"}
	err := GenerateService{Report: nopReporter{}}.WriteFiles(paths, plan, &types.DevcontainerConfig{}, WriteOptions{})
	if err == nil {
		t.Fatal("expected an error when the build directory does not exist")
	}
}

// A subnet clash is resolved the same way in both modes when the subnet is the
// built-in default: nothing is being decided for the user, so --no-interactive
// must not turn an automatic reassignment into an error.
func TestResolveSubnet(t *testing.T) {
	taken, ok := domain.ParseCidr(domain.DefaultSubnet)
	if !ok {
		t.Fatal("parsing the default subnet")
	}
	used := []domain.CidrRange{*taken}
	pinned := "10.42.0.0/28"
	pinnedTaken, _ := domain.ParseCidr(pinned)

	cases := []struct {
		name        string
		subnet      string
		used        []domain.CidrRange
		interactive bool
		wantMoved   bool
		wantErr     bool
	}{
		{name: "free subnet is kept", subnet: domain.DefaultSubnet, used: nil},
		{name: "default moves when interactive", subnet: domain.DefaultSubnet, used: used, interactive: true, wantMoved: true},
		{name: "default moves when non-interactive", subnet: domain.DefaultSubnet, used: used, wantMoved: true},
		{name: "pinned moves when interactive", subnet: pinned, used: []domain.CidrRange{*pinnedTaken}, interactive: true, wantMoved: true},
		{name: "pinned errors when non-interactive", subnet: pinned, used: []domain.CidrRange{*pinnedTaken}, wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ResolveSubnet(c.subnet, c.used, c.interactive)
			if c.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got subnet %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveSubnet: %v", err)
			}
			if moved := got != c.subnet; moved != c.wantMoved {
				t.Errorf("subnet = %q (moved=%v), want moved=%v", got, moved, c.wantMoved)
			}
			if got == "" {
				t.Error("a resolved subnet must never be empty")
			}
		})
	}
}

type declinePrompter struct{ scriptedPrompter }

func (declinePrompter) Confirm(string) (bool, error) { return false, nil }

// Declining every overwrite keeps the user's files and is not a failure.
func TestWriteFilesKeepsFilesTheUserDeclinesToOverwrite(t *testing.T) {
	dir := t.TempDir()
	paths := project.Paths{
		DockerfilePath: filepath.Join(dir, "Dockerfile"),
		ComposeFile:    filepath.Join(dir, "docker-compose.yml"),
		EnvPath:        filepath.Join(dir, ".env"),
	}
	for path, content := range map[string]string{paths.DockerfilePath: "FROM scratch\n", paths.EnvPath: "KEEP=1\n"} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	plan := &GeneratePlan{Dockerfile: "FROM generated\n", Compose: "services: {}\n", Env: "NEW=1\n"}
	config := &types.DevcontainerConfig{Compose: types.ComposeConfig{Subnet: domain.DefaultSubnet}}
	svc := GenerateService{Report: nopReporter{}, Prompt: declinePrompter{}}
	if err := svc.WriteFiles(paths, plan, config, WriteOptions{Interactive: true}); err != nil {
		t.Fatalf("WriteFiles: %v", err)
	}
	if data, _ := os.ReadFile(paths.DockerfilePath); string(data) != "FROM scratch\n" {
		t.Errorf("Dockerfile = %q, want the hand-written one kept", data)
	}
	if data, _ := os.ReadFile(paths.EnvPath); string(data) != "KEEP=1\n" {
		t.Errorf(".env = %q, want the existing one kept", data)
	}
}

// A pinned workspace name only warns on a collision; an auto-derived one is
// renamed.
func TestValidateWorkspaceCollision(t *testing.T) {
	for _, keep := range []bool{true, false} {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		defer useFakeDocker(&fakeRunner{})()
		if err := domain.SaveRegistry([]domain.ImageEntry{{ProjectDir: "/other/api", Workspace: "api"}}); err != nil {
			t.Fatal(err)
		}
		cwd := filepath.Join(t.TempDir(), "api")
		if err := os.MkdirAll(cwd, 0o755); err != nil {
			t.Fatal(err)
		}
		config := &types.DevcontainerConfig{Workspace: "api", Mode: types.BuildModeCustom, Image: "api:local"}
		err := GenerateService{Report: nopReporter{}}.Validate(cwd, config, ValidateOptions{Interactive: true, KeepWorkspace: keep})
		if err != nil {
			t.Fatalf("keep=%v: Validate: %v", keep, err)
		}
		if renamed := config.Workspace != "api"; renamed == keep {
			t.Errorf("keep=%v: workspace = %q", keep, config.Workspace)
		}
	}
}

// Generate is the one pipeline behind every generation path: it saves the
// config and registers the project before any build.
func TestGenerateSavesAndRegistersTheProject(t *testing.T) {
	dir := initGoProject(t)
	defer useFakeDocker(&fakeRunner{})()
	config := domain.DefaultConfig(dir)

	result, err := (GenerateService{Report: nopReporter{}, Prompt: scriptedPrompter{}}).Generate(dir, config, GenerateRequest{})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if _, err := os.Stat(result.Paths.ComposeFile); err != nil {
		t.Errorf("compose file not written: %v", err)
	}
	saved, err := domain.LoadConfig(dir)
	if err != nil || saved == nil || saved.Fingerprint == "" {
		t.Errorf("saved config = %+v, %v; want it persisted with its fingerprint", saved, err)
	}
	if len(domain.LoadRegistry()) == 0 {
		t.Error("project not registered before any build")
	}
}

func TestGitignoreEntries(t *testing.T) {
	dir := t.TempDir()
	repo := GitRepoService{Report: nopReporter{}}
	if got := repo.MissingGitignoreEntries(dir); got != nil {
		t.Errorf("not a repo, got %v", got)
	}
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	missing := repo.MissingGitignoreEntries(dir)
	if len(missing) != 2 {
		t.Fatalf("missing = %v, want both entries", missing)
	}
	if err := repo.AppendGitignore(dir, missing); err != nil {
		t.Fatal(err)
	}
	if got := repo.MissingGitignoreEntries(dir); len(got) != 0 {
		t.Errorf("after append, missing = %v", got)
	}
}
