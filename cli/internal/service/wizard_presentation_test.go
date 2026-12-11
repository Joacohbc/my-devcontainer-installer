package service

import (
	"slices"
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

// walkWizard drives build forward the way scriptedPrompter does and hands every
// rendered field to visit, so a test sees each screen a branch of answers shows.
func walkWizard(build func(*State) []Step, answers map[string]any, visit func(Step, Field)) *State {
	state := NewState()
	for index := 0; ; index++ {
		steps := build(state)
		if index >= len(steps) {
			return state
		}
		step := steps[index]
		field := step.Build(state)
		visit(step, field)
		if v, ok := answers[step.Key]; ok {
			state.Set(step.Key, v)
		} else {
			state.Set(step.Key, defaultForField(field))
		}
	}
}

// Every screen of the init wizard says which part of the setup it belongs to
// and what the answer decides, and the choices that steer the whole setup
// explain themselves while hovered.
func TestEveryWizardStepExplainsItself(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	withEnvModule(t)

	ctx := wizardContext{
		base:            &types.DevcontainerConfig{Env: map[string]string{}},
		workspace:       "ws",
		suggestedSubnet: "172.45.0.0/16",
		allProfiles:     catalog.All(),
	}
	branches := map[string]map[string]any{
		"custom with modules, services, env and skills": {
			stepKeyMode: string(types.BuildModeCustom),
			categoryStepKey(types.UICategoryLanguages): []string{"nodejs", "python"},
			categoryStepKey(types.UICategoryDatabases): []string{"postgres"},
			categoryStepKey(types.UICategoryDevTools):  []string{string(envModuleID)},
			stepKeySkillsEnabled:                       true,
		},
		"custom from a profile": {stepKeyMode: modeChoiceCustomFromProfile},
		"profiles":              {stepKeyMode: string(types.BuildModeProfiles)},
	}
	explainedChoices := map[string]bool{stepKeyMode: true, stepKeyVariant: true, stepKeyProfile: true, stepKeySharedVolumes: true, stepKeySkillsMode: true}

	for name, answers := range branches {
		t.Run(name, func(t *testing.T) {
			var last Step
			walkWizard(ctx.steps, answers, func(step Step, field Field) {
				last = step
				if field.Section == "" {
					t.Errorf("step %q has no Section", step.Key)
				}
				if field.Description == "" {
					t.Errorf("step %q has no Description", step.Key)
				}
				if !explainedChoices[step.Key] && !isCategoryStep(step.Key) {
					return
				}
				for _, c := range field.Choices {
					if c.Description == "" {
						t.Errorf("step %q choice %q has no Description", step.Key, c.Value)
					}
				}
			})
			if last.Key != stepKeyReview {
				t.Errorf("last step = %q, want the review step %q", last.Key, stepKeyReview)
			}
		})
	}
	mode := ctx.skillsModeStep().Build(NewState())
	for _, c := range mode.Choices {
		if c.Description == "" {
			t.Errorf("skills mode choice %q has no Description", c.Value)
		}
	}
}

// The review screen is the last word of the init wizard only: the trimmed
// module and skill pickers end on their last question.
func TestReviewStepClosesOnlyTheInitWizard(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	review := wizardContext{base: &types.DevcontainerConfig{}}.reviewStep().Build(NewState())
	if review.Kind != FieldReview {
		t.Errorf("review Kind = %v, want FieldReview", review.Kind)
	}
	if review.Initial != ReviewConfirm {
		t.Errorf("review Initial = %v, want %q so a scripted run confirms", review.Initial, ReviewConfirm)
	}

	svc := GenerateService{Report: nopReporter{}}
	recorder := &stepRecorder{}
	if _, err := svc.SelectModules(&types.DevcontainerConfig{}, recorder); err != nil {
		t.Fatalf("SelectModules: %v", err)
	}
	for _, key := range recorder.keys {
		if key == stepKeyReview {
			t.Error("SelectModules shows the review step")
		}
	}
}

type stepRecorder struct {
	scriptedPrompter
	keys []string
}

func (r *stepRecorder) Wizard(build func(*State) []Step) (*State, error) {
	return walkWizard(build, nil, func(step Step, _ Field) { r.keys = append(r.keys, step.Key) }), nil
}

func isCategoryStep(key string) bool { return strings.HasPrefix(key, "cat:") }

func TestPreviewPortsSpellsOutEachValidSpec(t *testing.T) {
	got := previewPorts("8080:80, 100.100.20.93:8080:80,3000,53:53/udp,808")
	want := []string{
		"127.0.0.1:8080 (host) → 80 (container)",
		"100.100.20.93:8080 (host) → 80 (container) · reachable from other machines",
		"127.0.0.1:<any free port> (host) → 3000 (container)",
		"127.0.0.1:53 (host) → 53 (container) udp",
		"127.0.0.1:<any free port> (host) → 808 (container)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("previewPorts =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got := previewPorts("8080:"); len(got) != 0 {
		t.Errorf("a spec still being typed is previewed: %v", got)
	}
}

func TestPreviewVolumesSpellsOutEachValidSpec(t *testing.T) {
	got := previewVolumes("myvol:/data,./cache:/cache:ro,/tmp/x,bad")
	want := []string{"volume myvol → /data", "host path ./cache → /cache (read-only)", "anonymous volume → /tmp/x"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("previewVolumes = %v, want %v", got, want)
	}
}

// The review promises to write the answers shown, so it says when flags from
// the command line will still override them.
func TestReviewDescriptionNamesOverridingFlags(t *testing.T) {
	plain := wizardContext{}.reviewDescription()
	if strings.Contains(plain, "--") {
		t.Errorf("review without flags mentions flags: %q", plain)
	}
	withFlags := wizardContext{overridingFlags: []string{"ports", "profile"}}.reviewDescription()
	if !strings.Contains(withFlags, "--ports, --profile") || !strings.Contains(withFlags, "override") {
		t.Errorf("review with flags = %q, want it to name --ports, --profile as overriding", withFlags)
	}
}

func TestSharedVolumeChoiceDescriptionListsTargets(t *testing.T) {
	sv := types.SharedVolumeSpec{ID: "golang", Entries: []types.SharedVolumeEntry{{Target: "go/pkg/mod"}, {Target: ".cache/go-build"}}}
	if got, want := sharedVolumeChoiceDescription(sv), "Keeps ~/go/pkg/mod, ~/.cache/go-build in the shared volume golang."; got != want {
		t.Errorf("sharedVolumeChoiceDescription = %q, want %q", got, want)
	}
}

func TestProfileDescription(t *testing.T) {
	cases := []struct {
		profile catalog.Profile
		want    string
	}{
		{catalog.Profile{Label: "Node.js stack", Modules: []string{"nodejs"}}, "Node.js stack"},
		{catalog.Profile{Modules: []string{"nodejs", "pnpm"}}, "Modules: nodejs, pnpm"},
		{catalog.Profile{}, "A profile with no modules."},
	}
	for _, tc := range cases {
		if got := profileDescription(tc.profile); got != tc.want {
			t.Errorf("profileDescription(%+v) = %q, want %q", tc.profile, got, tc.want)
		}
	}
}

// A shared volume answered before an edit removed its module is dropped, not
// mounted without the tool behind it.
func TestReduceDropsSharedVolumesNoLongerOffered(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := wizardContext{base: &types.DevcontainerConfig{Env: map[string]string{}}, workspace: "ws"}
	state := NewState()
	state.Set(stepKeyMode, string(types.BuildModeCustom))
	state.Set(categoryStepKey(types.UICategoryLanguages), []string{})
	state.Set(stepKeySharedVolumes, []string{"golang"})

	if got := ctx.reduce(state).Compose.SharedVolumes; slices.Contains(got, "golang") {
		t.Errorf("SharedVolumes = %v, want golang dropped with its module", got)
	}
}

// Every shared volume the step offers and the user picks survives reduce:
// the answer is filtered against the same finished draft the step offers its
// choices from, whatever the mode or the profile turns the draft into.
func TestReduceKeepsEverySharedVolumeTheStepOffered(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	imageOnly := catalog.Profile{ID: "img-only", Image: "ubuntu:24.04"}
	var remote catalog.Profile
	for _, p := range catalog.All() {
		if p.Remote && len(p.Modules) > 0 {
			remote = p
			break
		}
	}
	cases := map[string]map[string]any{
		"custom from an image-only profile": {stepKeyMode: modeChoiceCustomFromProfile, stepKeyProfile: imageOnly.ID},
		"profiles mode":                     {stepKeyMode: string(types.BuildModeProfiles), stepKeyVariant: remote.ID},
	}
	for name, answers := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := wizardContext{base: &types.DevcontainerConfig{Env: map[string]string{}}, workspace: "ws", allProfiles: []catalog.Profile{imageOnly, remote}}
			state := NewState()
			for k, v := range answers {
				state.Set(k, v)
			}
			step, ok := ctx.sharedVolumesStep(state)
			if !ok {
				t.Fatal("no shared volume offered: the case no longer tests the filter")
			}
			var offered []string
			for _, c := range step.Build(state).Choices {
				offered = append(offered, c.Value)
			}
			state.Set(stepKeySharedVolumes, offered)
			if got := ctx.reduce(state).Compose.SharedVolumes; !slices.Equal(got, offered) {
				t.Errorf("SharedVolumes = %v, want every offered and picked volume %v", got, offered)
			}
		})
	}
}
