package service

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/modules/dockerfile"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

// envModuleID is the id of the module withEnvModule registers.
const envModuleID = types.ModuleID("test-env-module")

// withEnvModule adds a pickable module declaring a RequiresEnv var to the
// catalog for the duration of the test. No shipped module declares one —
// cloudflared, the last that did, now takes its token inside the container — so
// the wizard's env step is exercised against a module defined here.
func withEnvModule(t *testing.T) {
	t.Helper()
	original := catalog.DockerfileModules
	catalog.DockerfileModules = append(append([]*dockerfile.ModuleSpec{}, original...), &dockerfile.ModuleSpec{
		ID:          envModuleID,
		Label:       "Test env module",
		Description: "Module declaring a runtime env var.",
		Category:    types.CategoryInfra,
		UICategory:  types.UICategoryDevTools,
		RequiresEnv: []types.RequiredEnvVar{
			{Name: "TEST_TOKEN", Prompt: "Test token (optional)"},
		},
		Render: func(map[string]any) string { return "" },
	})
	t.Cleanup(func() { catalog.DockerfileModules = original })
}

func TestConfigureReducesWizardAnswers(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()

	svc := GenerateService{Report: nopReporter{}}
	base := &types.DevcontainerConfig{Env: map[string]string{}}
	prompter := scriptedPrompter{answers: map[string]any{
		stepKeyWorkspace: "testws",
		stepKeyMode:      string(types.BuildModeCustom),
		stepKeySubnet:    "172.45.0.0/16",
	}}

	cfg, err := svc.Configure(base, "/home/user/proj", prompter)
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if cfg.Workspace != "testws" {
		t.Errorf("Workspace = %q, want testws", cfg.Workspace)
	}
	if cfg.Mode != types.BuildModeCustom {
		t.Errorf("Mode = %q, want local-cached", cfg.Mode)
	}
	if cfg.Compose.Subnet != "172.45.0.0/16" {
		t.Errorf("Subnet = %q, want 172.45.0.0/16", cfg.Compose.Subnet)
	}
}

func TestConfigureReducesPorts(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()

	svc := GenerateService{Report: nopReporter{}}
	base := &types.DevcontainerConfig{Env: map[string]string{}}
	prompter := scriptedPrompter{answers: map[string]any{
		stepKeyWorkspace: "testws",
		stepKeyMode:      string(types.BuildModeCustom),
		stepKeySubnet:    "172.45.0.0/16",
		stepKeyPorts:     "8080:80, 5432:5432",
	}}

	cfg, err := svc.Configure(base, "/home/user/proj", prompter)
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	want := []string{"8080:80", "5432:5432"}
	if len(cfg.Compose.Ports) != len(want) {
		t.Fatalf("Ports = %v, want %v", cfg.Compose.Ports, want)
	}
	for i, p := range want {
		if cfg.Compose.Ports[i] != p {
			t.Errorf("Ports[%d] = %q, want %q", i, cfg.Compose.Ports[i], p)
		}
	}
}

func TestConfigureReducesVolumes(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()

	svc := GenerateService{Report: nopReporter{}}
	base := &types.DevcontainerConfig{Env: map[string]string{}}
	prompter := scriptedPrompter{answers: map[string]any{
		stepKeyWorkspace: "testws",
		stepKeyMode:      string(types.BuildModeCustom),
		stepKeySubnet:    "172.45.0.0/16",
		stepKeyVolumes:   "myvol:/data, ./cache:/cache",
	}}

	cfg, err := svc.Configure(base, "/home/user/proj", prompter)
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	want := []string{"myvol:/data", "./cache:/cache"}
	if len(cfg.Compose.Volumes) != len(want) {
		t.Fatalf("Volumes = %v, want %v", cfg.Compose.Volumes, want)
	}
	for i, v := range want {
		if cfg.Compose.Volumes[i] != v {
			t.Errorf("Volumes[%d] = %q, want %q", i, cfg.Compose.Volumes[i], v)
		}
	}
}

// Opt-in by default: a fresh project starts with no shared volumes, and an
// existing project's opted-in volumes survive when the step is left untouched.
func TestConfigureKeepsBaseSharedVolumes(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()

	answers := map[string]any{
		stepKeyWorkspace: "testws",
		stepKeyMode:      string(types.BuildModeCustom),
		stepKeySubnet:    "172.45.0.0/16",
	}
	svc := GenerateService{Report: nopReporter{}}

	nilBase := &types.DevcontainerConfig{Env: map[string]string{}}
	cfg, err := svc.Configure(nilBase, "/home/user/proj", scriptedPrompter{answers: answers})
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if len(cfg.Compose.SharedVolumes) != 0 {
		t.Errorf("an unset base must default to no shared volumes, got %v", cfg.Compose.SharedVolumes)
	}

	optedIn := &types.DevcontainerConfig{
		Env:     map[string]string{},
		Compose: types.ComposeConfig{SharedVolumes: []string{"aliases", "agents"}},
	}
	cfg, err = svc.Configure(optedIn, "/home/user/proj", scriptedPrompter{answers: answers})
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if len(cfg.Compose.SharedVolumes) != 2 {
		t.Errorf("explicit opt-in must survive the wizard, got %v", cfg.Compose.SharedVolumes)
	}
}

func TestConfigureHonorsSharedVolumesAnswer(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()

	answers := map[string]any{
		stepKeyWorkspace:     "testws",
		stepKeyMode:          string(types.BuildModeCustom),
		stepKeySubnet:        "172.45.0.0/16",
		stepKeySharedVolumes: []string{"aliases"},
	}
	svc := GenerateService{Report: nopReporter{}}
	cfg, err := svc.Configure(&types.DevcontainerConfig{Env: map[string]string{}}, "/home/user/proj", scriptedPrompter{answers: answers})
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if len(cfg.Compose.SharedVolumes) != 1 || cfg.Compose.SharedVolumes[0] != "aliases" {
		t.Errorf("expected SharedVolumes=[aliases], got %v", cfg.Compose.SharedVolumes)
	}
}

func TestConfigureSeedsSharedVolumesFromProfile(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()

	configHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configHome)
	profDir := filepath.Join(configHome, "devcontainer-cli", "profiles", "java-prof")
	if err := os.MkdirAll(profDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profDir, "profile.yml"), []byte("id: java-prof\nmodules:\n  - java-temurin\nshared_volumes:\n  - java\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	answers := map[string]any{
		stepKeyWorkspace: "testws",
		stepKeyMode:      modeChoiceCustomFromProfile,
		stepKeyProfile:   "java-prof",
		stepKeySubnet:    "172.45.0.0/16",
	}
	svc := GenerateService{Report: nopReporter{}}
	cfg, err := svc.Configure(&types.DevcontainerConfig{Env: map[string]string{}}, "/home/user/proj", scriptedPrompter{answers: answers})
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if !slices.Equal(cfg.Compose.SharedVolumes, []string{"java"}) {
		t.Errorf("expected profile-seeded SharedVolumes=[java], got %v", cfg.Compose.SharedVolumes)
	}
}

// ProfileChoices backs --profile under mode=profiles, so it must only offer
// profiles with a published image. 'base' is published (devcontainer-base) and
// is the bare, no-language choice, so it is offered first.
func TestProfileChoicesOnlyListsRemoteProfiles(t *testing.T) {
	choices := ProfileChoices()

	var want []catalog.Profile
	for _, p := range catalog.All() {
		if p.Remote {
			want = append(want, p)
		}
	}
	if len(want) == 0 {
		t.Fatal("expected at least one remote-pullable built-in profile to test against")
	}
	if len(choices) != len(want) {
		t.Fatalf("got %d choices, want %d", len(choices), len(want))
	}
	for i, p := range want {
		if choices[i].Value != p.ID {
			t.Errorf("choice[%d].Value = %q, want %q", i, choices[i].Value, p.ID)
		}
	}
	if choices[0].Value != "base" {
		t.Errorf("first choice = %q, want the bare 'base' profile", choices[0].Value)
	}
}

// A user profile directory must be offered by the wizard and pre-select its
// modules.
func TestConfigureAppliesUserProfileFromProfilesDir(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	profileDir := filepath.Join(tmp, "devcontainer-cli", "profiles", "mystack")
	if err := os.MkdirAll(profileDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profileDir, "profile.yml"),
		[]byte("id: mystack\nmodules: [claude-code, antigravity-cli]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := GenerateService{Report: nopReporter{}}
	base := &types.DevcontainerConfig{Env: map[string]string{}}
	prompter := scriptedPrompter{answers: map[string]any{
		stepKeyWorkspace: "ws",
		stepKeyMode:      modeChoiceCustomFromProfile,
		stepKeyProfile:   "mystack",
		stepKeySubnet:    "172.20.0.0/24",
	}}

	cfg, err := svc.Configure(base, tmp, prompter)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got := map[string]bool{}
	for _, m := range cfg.Dockerfile.Modules {
		got[string(m.ID)] = true
	}
	for _, want := range []string{"claude-code", "antigravity-cli"} {
		if !got[want] {
			t.Errorf("expected profile module %q to be pre-selected, got %v", want, got)
		}
	}
}

// Picking a profile in the wizard must bring its custom scripts along, exactly
// like --profile does — otherwise the same profile would mean two things
// depending on how it was applied.
func TestConfigureAppliesUserProfileScripts(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	profileDir := filepath.Join(tmp, "devcontainer-cli", "profiles", "withscripts")
	if err := os.MkdirAll(profileDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "id: withscripts\nmodules: [claude-code]\nscripts:\n  - file: setup.sh\n    when: start\n"
	if err := os.WriteFile(filepath.Join(profileDir, "profile.yml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profileDir, "setup.sh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	svc := GenerateService{Report: nopReporter{}}
	base := &types.DevcontainerConfig{Env: map[string]string{}}
	prompter := scriptedPrompter{answers: map[string]any{
		stepKeyWorkspace: "ws",
		stepKeyMode:      modeChoiceCustomFromProfile,
		stepKeyProfile:   "withscripts",
		stepKeySubnet:    "172.20.0.0/24",
	}}

	cfg, err := svc.Configure(base, tmp, prompter)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(cfg.Dockerfile.Scripts) != 1 {
		t.Fatalf("expected the profile's script to be carried over, got %+v", cfg.Dockerfile.Scripts)
	}
	got := cfg.Dockerfile.Scripts[0]
	if got.When != types.ScriptWhenStart {
		t.Errorf("expected when=start, got %s", got.When)
	}
	if want := filepath.Join(profileDir, "setup.sh"); got.Source != want {
		t.Errorf("expected the script to resolve against the profile dir (%q), got %q", want, got.Source)
	}
}

// The "custom, from a profile" mode choice must offer built-in profiles too,
// not just the user's own — previously the wizard's profile step only ever
// listed catalog.LoadUserProfiles, so a built-in like 'nodejs' could only be
// reached by picking modules by hand.
func TestConfigureCustomFromProfileOffersBuiltinProfile(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()

	svc := GenerateService{Report: nopReporter{}}
	base := &types.DevcontainerConfig{Env: map[string]string{}}
	prompter := scriptedPrompter{answers: map[string]any{
		stepKeyWorkspace: "ws",
		stepKeyMode:      modeChoiceCustomFromProfile,
		stepKeyProfile:   "nodejs",
		stepKeySubnet:    "172.20.0.0/24",
	}}

	cfg, err := svc.Configure(base, "/home/user/proj", prompter)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Mode != types.BuildModeCustom {
		t.Errorf("Mode = %q, want %q (modeChoiceCustomFromProfile normalizes to custom)", cfg.Mode, types.BuildModeCustom)
	}
	got := map[string]bool{}
	for _, m := range cfg.Dockerfile.Modules {
		got[string(m.ID)] = true
	}
	for _, want := range []string{"github-cli", "nodejs", "pnpm"} {
		if !got[want] {
			t.Errorf("expected built-in 'nodejs' profile module %q to be pre-selected, got %v", want, got)
		}
	}
}

// Plain "custom" must never surface the profile-picker step, even when
// profiles (built-in or the user's own) exist — it is now opt-in via the mode
// choice, not auto-appended.
func TestConfigurePlainCustomSkipsProfileStep(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()

	svc := GenerateService{Report: nopReporter{}}
	base := &types.DevcontainerConfig{Env: map[string]string{}}
	prompter := scriptedPrompter{answers: map[string]any{
		stepKeyWorkspace: "ws",
		stepKeyMode:      string(types.BuildModeCustom),
		// stepKeyProfile is deliberately answered even though it must never be
		// asked under plain custom: scriptedPrompter only consumes answers for
		// steps steps() actually builds, so this proves the step was skipped.
		stepKeyProfile: "nodejs",
		stepKeySubnet:  "172.20.0.0/24",
	}}

	cfg, err := svc.Configure(base, "/home/user/proj", prompter)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, m := range cfg.Dockerfile.Modules {
		if string(m.ID) == "nodejs" {
			t.Errorf("plain custom must not pre-select the profile's modules, got %v", cfg.Dockerfile.Modules)
		}
	}
}

// Not picking a profile must leave the project's existing scripts alone.
func TestConfigureKeepsExistingScriptsWithoutProfile(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)

	svc := GenerateService{Report: nopReporter{}}
	base := &types.DevcontainerConfig{
		Env:        map[string]string{},
		Dockerfile: types.DockerfileConfig{Scripts: []types.CustomScript{{File: "kept.sh"}}},
	}
	prompter := scriptedPrompter{answers: map[string]any{
		stepKeyWorkspace: "ws",
		stepKeyMode:      string(types.BuildModeCustom),
		stepKeySubnet:    "172.20.0.0/24",
	}}

	cfg, err := svc.Configure(base, tmp, prompter)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cfg.Dockerfile.Scripts) != 1 || cfg.Dockerfile.Scripts[0].File != "kept.sh" {
		t.Errorf("expected the existing scripts to survive, got %+v", cfg.Dockerfile.Scripts)
	}
}

func TestModuleStepsPickOnlyDockerfileModules(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()

	prompter := scriptedPrompter{answers: map[string]any{
		categoryStepKey(types.UICategoryAITools):  []string{"claude-code", "antigravity-cli"},
		categoryStepKey(types.UICategoryDevTools): []string{"chrome"},
	}}
	state, err := prompter.Wizard(func(*State) []Step { return moduleSteps(nil) })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	ids := pickedModuleIDs(state)

	got := map[string]bool{}
	for _, id := range ids {
		got[id] = true
	}
	for _, want := range []string{"claude-code", "antigravity-cli", "chrome"} {
		if !got[want] {
			t.Errorf("expected selected modules to contain %q, got %v", want, ids)
		}
	}
	if len(ids) != 3 {
		t.Errorf("expected exactly 3 selected modules, got %d: %v", len(ids), ids)
	}
	// No services must leak into the result (a profile is a pure module bundle).
	for _, id := range ids {
		if catalog.GetDockerfileModule(types.ModuleID(id)) == nil {
			t.Errorf("selected id %q is not a Dockerfile module", id)
		}
	}
}

// The base module is Always-on and never appears in the category multiselects,
// but its p10kStyle option must still be offered and its answer must survive
// into the saved config (unlike an ordinary optional module's options, which
// are only asked/saved when the module itself was selected).
func TestConfigureSavesAlwaysOnModuleOptions(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()

	svc := GenerateService{Report: nopReporter{}}
	base := &types.DevcontainerConfig{Env: map[string]string{}}
	prompter := scriptedPrompter{answers: map[string]any{
		stepKeyWorkspace:                   "testws",
		stepKeyMode:                        string(types.BuildModeCustom),
		stepKeySubnet:                      "172.45.0.0/16",
		optionStepKey("base", "p10kStyle"): "lean",
	}}

	cfg, err := svc.Configure(base, "/home/user/proj", prompter)
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}

	var got map[string]any
	for _, m := range cfg.Dockerfile.Modules {
		if string(m.ID) == "base" {
			got = m.Options
		}
	}
	if got == nil {
		t.Fatalf("expected the base module to be present with its options, got modules %v", cfg.Dockerfile.Modules)
	}
	if got["p10kStyle"] != "lean" {
		t.Errorf("p10kStyle = %v, want lean", got["p10kStyle"])
	}
}

// Env vars are declared by Dockerfile modules too, not only by compose
// services, so selecting such a module must raise the prompt and store the
// answer in the project's .env.
func TestConfigurePromptsModuleEnvVars(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()
	withEnvModule(t)

	svc := GenerateService{Report: nopReporter{}}
	prompter := scriptedPrompter{answers: map[string]any{
		stepKeyWorkspace: "ws",
		stepKeyMode:      string(types.BuildModeCustom),
		stepKeySubnet:    "172.46.0.0/16",
		categoryStepKey(types.UICategoryDevTools): []string{string(envModuleID)},
		envStepKey("TEST_TOKEN"):                  "tok-123",
	}}

	cfg, err := svc.Configure(&types.DevcontainerConfig{Env: map[string]string{}}, "/home/user/proj", prompter)
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if cfg.Env["TEST_TOKEN"] != "tok-123" {
		t.Errorf("Env[TEST_TOKEN] = %q, want tok-123 (env = %v)", cfg.Env["TEST_TOKEN"], cfg.Env)
	}

	// An empty answer is a supported state: the module stays selected but no
	// value is written to the .env.
	prompter.answers[envStepKey("TEST_TOKEN")] = ""
	cfg, err = svc.Configure(&types.DevcontainerConfig{Env: map[string]string{}}, "/home/user/proj", prompter)
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if _, ok := cfg.Env["TEST_TOKEN"]; ok {
		t.Errorf("an empty answer must stay out of the .env, got %v", cfg.Env)
	}
	selected := false
	for _, m := range cfg.Dockerfile.Modules {
		if m.ID == envModuleID {
			selected = true
		}
	}
	if !selected {
		t.Errorf("the module must stay selected without a value, got %v", cfg.Dockerfile.Modules)
	}
}

// Selecting cloudflared must raise no env prompt at all: the connector token is
// given to `cloudflared tunnel run --token` inside the container.
func TestConfigureAsksNothingForCloudflared(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()

	svc := GenerateService{Report: nopReporter{}}
	prompter := scriptedPrompter{answers: map[string]any{
		stepKeyWorkspace: "ws",
		stepKeyMode:      string(types.BuildModeCustom),
		stepKeySubnet:    "172.46.0.0/16",
		categoryStepKey(types.UICategoryDevTools): []string{string(types.ModuleCloudflared)},
	}}

	cfg, err := svc.Configure(&types.DevcontainerConfig{Env: map[string]string{}}, "/home/user/proj", prompter)
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if len(cfg.Env) != 0 {
		t.Errorf("cloudflared must contribute no env var, got %v", cfg.Env)
	}
}

// The skills picker must offer a user-defined skill alongside the built-ins —
// it used to read the static catalog.AgentSkills only.
func TestSkillsStepOffersUserDefinedSkill(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := domain.SkillDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "my-skill.yml"), []byte("id: my-skill\nlabel: My Skill\nref: me/my-skill\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx := wizardContext{base: &types.DevcontainerConfig{}}
	offered := offeredSkillIDs(ctx, skillsWanted())

	if !slices.Contains(offered, "my-skill") {
		t.Errorf("expected 'my-skill' among the choices, got %+v", offered)
	}
}

// skillPageKeyFor is the wizard step key of the page that offers a skill.
func skillPageKeyFor(t *testing.T, id types.SkillID) string {
	t.Helper()
	for _, g := range catalog.AgentSkillsByCategory() {
		for i, spec := range g.Skills {
			if spec.ID == id {
				return skillStepKey(g.ID, i/skillsPerPage)
			}
		}
	}
	t.Fatalf("skill %q is not in the catalogue", id)
	return ""
}

// skillsWanted is a State that has already answered the gate step with yes, so
// the category pages are reached.
func skillsWanted() *State {
	s := NewState()
	s.Set(stepKeySkillsEnabled, true)
	return s
}

// offeredSkillIDs is every choice the paginated category steps present.
func offeredSkillIDs(ctx wizardContext, s *State) []string {
	var out []string
	for _, step := range ctx.skillSteps(s) {
		for _, c := range step.Build(s).Choices {
			out = append(out, c.Value)
		}
	}
	return out
}

// The catalogue runs to dozens of skills, so each step asks about one category
// and at most skillsPerPage of its skills, always leading with the skip choice.
func TestSkillStepsAskOneCategoryPageAtATime(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	ctx := wizardContext{base: &types.DevcontainerConfig{}}
	state := skillsWanted()
	steps := ctx.skillSteps(state)
	if len(steps) < 2 {
		t.Fatal("expected the gate step plus at least one category page")
	}

	for _, step := range steps[1:] {
		field := step.Build(state)
		if len(field.Choices) > skillsPerPage+1 {
			t.Errorf("step %q offers %d choices, want at most %d", step.Key, len(field.Choices), skillsPerPage+1)
		}
		if field.Choices[0].Value != skipSkillCategory {
			t.Errorf("step %q leads with %q, want the skip choice", step.Key, field.Choices[0].Value)
		}
	}
}

// A category with more skills than fit on one page is asked over several, and
// skipping it drops the pages after the answer along with everything picked.
func TestSkillCategorySkipDropsTheWholeCategory(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	var paged catalog.SkillGroup
	for _, g := range catalog.AgentSkillsByCategory() {
		if len(g.Skills) > skillsPerPage {
			paged = g
			break
		}
	}
	if paged.ID == "" {
		t.Skip("no category is large enough to paginate")
	}

	ctx := wizardContext{base: &types.DevcontainerConfig{}}
	first, second := skillStepKey(paged.ID, 0), skillStepKey(paged.ID, 1)

	state := skillsWanted()
	state.Set(first, []string{string(paged.Skills[0].ID)})
	if !slices.ContainsFunc(ctx.skillSteps(state), func(s Step) bool { return s.Key == second }) {
		t.Errorf("expected the category's second page among %d steps", len(ctx.skillSteps(state)))
	}

	state.Set(first, []string{skipSkillCategory, string(paged.Skills[0].ID)})
	if slices.ContainsFunc(ctx.skillSteps(state), func(s Step) bool { return s.Key == second }) {
		t.Error("a skipped category must not keep asking about its remaining pages")
	}
	if ids := categorySkillIDs(state, paged); ids != nil {
		t.Errorf("a skipped category must select nothing, got %v", ids)
	}
}

// Declining the gate must stop the listing entirely — no category is asked —
// and clear what the project already carried, since "no skills" is an answer.
func TestSkillsGateDeclinedAsksNothingElse(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	base := &types.DevcontainerConfig{Skills: types.SkillsConfig{
		Mode:   types.SkillModeAuto,
		Skills: []types.SkillID{types.SkillAgentBrowser},
	}}
	ctx := wizardContext{base: base}

	state := NewState()
	if enabled, _ := ctx.skillsEnabledStep().Build(state).Initial.(bool); !enabled {
		t.Error("a project that already has skills must default the gate to yes")
	}

	state.Set(stepKeySkillsEnabled, false)
	steps := ctx.skillSteps(state)
	if len(steps) != 1 || steps[0].Key != stepKeySkillsEnabled {
		t.Fatalf("expected the gate step alone, got %d steps", len(steps))
	}
	if cfg := ctx.selectedSkills(state); len(cfg.Skills) != 0 {
		t.Errorf("declining the gate must select no skills, got %+v", cfg.Skills)
	}
}

// A profile that declares skills means them the same way it means its
// modules, so picking it in the wizard must pre-check them (and pre-select
// its skills mode) rather than leave them to be re-picked by hand.
func TestConfigureProfileSkillsArePreSelected(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	profilesDir := filepath.Join(tmp, "devcontainer-cli", "profiles", "withskills")
	if err := os.MkdirAll(profilesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "id: withskills\nmodules: [nodejs]\nskills: [agent-browser]\nskills_mode: auto\n"
	if err := os.WriteFile(filepath.Join(profilesDir, "profile.yml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	// Answer only the profile choice: every other step falls back to the
	// default the wizard seeds it with, which is exactly what this asserts.
	svc := GenerateService{Report: nopReporter{}}
	base := &types.DevcontainerConfig{Env: map[string]string{}}
	prompter := scriptedPrompter{answers: map[string]any{
		stepKeyWorkspace: "ws",
		stepKeyMode:      modeChoiceCustomFromProfile,
		stepKeyProfile:   "withskills",
		stepKeySubnet:    "172.20.0.0/24",
	}}

	cfg, err := svc.Configure(base, tmp, prompter)
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}

	if len(cfg.Skills.Skills) != 1 || cfg.Skills.Skills[0] != types.SkillAgentBrowser {
		t.Errorf("expected the profile's skill to be pre-selected, got %+v", cfg.Skills.Skills)
	}
	if cfg.Skills.Mode != types.SkillModeAuto {
		t.Errorf("expected the profile's skills mode to be pre-selected, got %q", cfg.Skills.Mode)
	}
}

// Seeding from a profile must not stop the user overriding it: an explicit
// answer for the skills step still wins.
func TestConfigureExplicitSkillsBeatProfile(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	profilesDir := filepath.Join(tmp, "devcontainer-cli", "profiles", "withskills")
	if err := os.MkdirAll(profilesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "id: withskills\nmodules: [nodejs]\nskills: [find-skills]\nskills_mode: auto\n"
	if err := os.WriteFile(filepath.Join(profilesDir, "profile.yml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := GenerateService{Report: nopReporter{}}
	base := &types.DevcontainerConfig{Env: map[string]string{}}
	answers := map[string]any{
		stepKeyWorkspace:  "ws",
		stepKeyMode:       modeChoiceCustomFromProfile,
		stepKeyProfile:    "withskills",
		stepKeySubnet:     "172.20.0.0/24",
		stepKeySkillsMode: string(types.SkillModeManual),
	}
	// Clear the page the profile's own skill sits on, then pick another one —
	// they share a page when they share a category, so order matters here.
	answers[skillPageKeyFor(t, types.SkillFindSkills)] = []string{}
	answers[skillPageKeyFor(t, types.SkillAgentBrowser)] = []string{string(types.SkillAgentBrowser)}
	prompter := scriptedPrompter{answers: answers}

	cfg, err := svc.Configure(base, tmp, prompter)
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if len(cfg.Skills.Skills) != 1 || cfg.Skills.Skills[0] != types.SkillAgentBrowser {
		t.Errorf("expected the explicit answer to win, got %+v", cfg.Skills.Skills)
	}
	if cfg.Skills.Mode != types.SkillModeManual {
		t.Errorf("expected the explicit mode to win, got %q", cfg.Skills.Mode)
	}
}

func TestServiceOptionsOf(t *testing.T) {
	services := []types.SelectedService{
		{ID: "postgres", Options: map[string]any{"version": "16"}},
	}
	if opts := ServiceOptionsOf(services, "postgres"); opts["version"] != "16" {
		t.Errorf("ServiceOptionsOf returned %v, want version=16", opts)
	}
	if opts := ServiceOptionsOf(services, "valkey"); len(opts) != 0 {
		t.Errorf("ServiceOptionsOf for absent id = %v, want empty", opts)
	}
}

func TestCategorySteps_PreSelectsRequiredDependencies(t *testing.T) {
	ctx := wizardContext{
		base:      &types.DevcontainerConfig{Env: map[string]string{}},
		workspace: "testws",
	}

	state := NewState()
	state.Set(stepKeyMode, string(types.BuildModeCustom))
	state.Set(categoryStepKey(types.UICategoryAITools), []string{"codex-cli"})

	steps := ctx.categorySteps(state)
	stepMap := map[string]Step{}
	for _, s := range steps {
		stepMap[s.Key] = s
	}

	// For Languages category, nodejs should be pre-selected in Initial
	langStep, ok := stepMap[categoryStepKey(types.UICategoryLanguages)]
	if !ok {
		t.Fatalf("missing languages category step")
	}
	langField := langStep.Build(state)
	langInitial, ok := langField.Initial.([]string)
	if !ok {
		t.Fatalf("expected Initial to be []string, got %T", langField.Initial)
	}
	if !slices.Contains(langInitial, "nodejs") {
		t.Errorf("expected nodejs to be pre-selected in languages, got %v", langInitial)
	}

	// For Dev Tools category, github-cli should be pre-selected in Initial
	devStep, ok := stepMap[categoryStepKey(types.UICategoryDevTools)]
	if !ok {
		t.Fatalf("missing dev-tools category step")
	}
	devField := devStep.Build(state)
	devInitial, ok := devField.Initial.([]string)
	if !ok {
		t.Fatalf("expected Initial to be []string, got %T", devField.Initial)
	}
	if !slices.Contains(devInitial, "github-cli") {
		t.Errorf("expected github-cli to be pre-selected in dev-tools, got %v", devInitial)
	}
}

// Starting from a profile in the wizard applies its template too: services
// are preselected, and env and volumes reach the config.
func TestConfigureProfileTemplateSeedsServicesEnvAndVolumes(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	profilesDir := filepath.Join(tmp, "devcontainer-cli", "profiles", "webdb")
	if err := os.MkdirAll(profilesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "id: webdb\nmodules: [nodejs]\nservices: [postgres]\nvolumes: [\"cache:/cache\"]\nenv:\n  APP_ENV: dev\n"
	if err := os.WriteFile(filepath.Join(profilesDir, "profile.yml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := GenerateService{Report: nopReporter{}}
	base := &types.DevcontainerConfig{Env: map[string]string{}}
	prompter := scriptedPrompter{answers: map[string]any{
		stepKeyWorkspace: "ws",
		stepKeyMode:      modeChoiceCustomFromProfile,
		stepKeyProfile:   "webdb",
		stepKeySubnet:    "172.20.0.0/24",
	}}
	cfg, err := svc.Configure(base, tmp, prompter)
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if !slices.ContainsFunc(cfg.Compose.Services, func(s types.SelectedService) bool { return s.ID == types.ServicePostgres }) {
		t.Errorf("expected postgres preselected, got %+v", cfg.Compose.Services)
	}
	if cfg.Env["APP_ENV"] != "dev" || !slices.Contains(cfg.Compose.Volumes, "cache:/cache") {
		t.Errorf("env=%v volumes=%v", cfg.Env, cfg.Compose.Volumes)
	}
}

func TestConfigureRejectsAnInvalidProfileTemplate(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 0})()
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	dir := filepath.Join(tmp, "devcontainer-cli", "profiles", "bad")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "profile.yml"), []byte("id: bad\nmodules: [nodejs]\nenv:\n  BAD-NAME: x\n"), 0o644)

	_, err := (GenerateService{Report: nopReporter{}}).Configure(&types.DevcontainerConfig{Env: map[string]string{}}, tmp, scriptedPrompter{answers: map[string]any{
		stepKeyWorkspace: "ws", stepKeyMode: modeChoiceCustomFromProfile, stepKeyProfile: "bad", stepKeySubnet: "172.20.0.0/24",
	}})
	if err == nil {
		t.Fatal("an invalid profile template must be reported, not silently dropped")
	}
}

func TestSharedVolumeChoiceLabelLeadsWithID(t *testing.T) {
	java, _ := catalog.SharedVolumeByID("java")
	if got := sharedVolumeChoiceLabel(java); !strings.HasPrefix(got, "java — ") || !strings.Contains(got, "(cache)") {
		t.Errorf("label = %q, want it to start with the id and name the category", got)
	}
}

func TestOnlyAvailableSharedVolumesDropsHiddenIDs(t *testing.T) {
	available := catalog.ResolveModuleSharedVolumes([]types.SelectedModule{{ID: types.ModuleGolang}})
	got := onlyAvailableSharedVolumes([]string{"golang", "java"}, available)
	if len(got) != 1 || got[0] != "golang" {
		t.Errorf("got %v, want [golang] (java is not offered for a golang-only config)", got)
	}
}

// An invalid published port is refused while it is typed, before it can reach
// the saved config and render a compose file docker cannot parse.
func TestPortsStepValidatesSpecs(t *testing.T) {
	field := wizardContext{base: &types.DevcontainerConfig{}}.portsStep().Build(NewState())
	if field.Validate == nil {
		t.Fatal("ports step should validate its input")
	}
	for _, ok := range []string{"", "8080:80, 5432:5432", "100.102.62.110:2222:2222"} {
		if err := field.Validate(ok); err != nil {
			t.Errorf("Validate(%q) = %v, want nil", ok, err)
		}
	}
	if err := field.Validate("8080:80,100.102.62.110:2222"); err == nil {
		t.Error("Validate should reject an IP:PORT spec")
	}
}
