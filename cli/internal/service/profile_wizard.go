package service

import (
	"fmt"
	"os"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

const (
	SectionProfile = "Profile"
	SectionScripts = "Scripts"

	stepKeyProfileID      = "profile-id"
	stepKeyProfileLabel   = "profile-label"
	stepKeyProfileScripts = "profile-scripts"
	stepKeyProfileReview  = "profile-review"
)

// ProfileDraft is what the profile create wizard collects: everything a new
// user profile holds, before it is saved.
type ProfileDraft struct {
	ID      string
	Label   string
	Modules []string
	Scripts []types.CustomScript
	Skills  types.SkillsConfig
}

// Profile is the catalog profile the draft describes.
func (d ProfileDraft) Profile() catalog.Profile {
	return catalog.Profile{
		ID:         d.ID,
		Label:      d.Label,
		Modules:    d.Modules,
		Scripts:    d.Scripts,
		Skills:     d.Skills.Skills,
		SkillsMode: d.Skills.Mode,
	}
}

// profileWizard builds the steps of profile create. exists reports whether a
// profile id is already taken, so the id is refused as it is typed.
type profileWizard struct {
	exists func(id string) bool
	skills wizardContext
}

// ProfileWizard asks for a new user profile on the wizard: id and label,
// modules, the user's own scripts and agent skills, then a review where any
// answer can be changed before anything is saved.
func (s GenerateService) ProfileWizard(prompt Prompter) (ProfileDraft, error) {
	w := newProfileWizard(func(id string) bool {
		_, ok := catalog.Resolve(id, domain.ProfileDirs()...)
		return ok
	})
	return s.profileDraft(w, prompt)
}

func (s GenerateService) profileDraft(w profileWizard, prompt Prompter) (ProfileDraft, error) {
	state, err := prompt.Wizard(w.steps)
	if err != nil {
		return ProfileDraft{}, err
	}
	return w.draft(state)
}

func newProfileWizard(exists func(string) bool) profileWizard {
	return profileWizard{exists: exists, skills: wizardContext{base: &types.DevcontainerConfig{}}}
}

func (w profileWizard) steps(s *State) []Step {
	steps := []Step{w.idStep(), w.labelStep()}
	steps = append(steps, moduleSteps(nil)...)
	steps = append(steps, w.scriptsStep())
	steps = append(steps, w.skills.skillSteps(s)...)
	return append(steps, w.reviewStep())
}

func (w profileWizard) idStep() Step {
	return Step{Key: stepKeyProfileID, Build: func(s *State) Field {
		return Field{
			Kind:        FieldInput,
			Section:     SectionProfile,
			Title:       "Profile ID",
			Description: "Names the profile in 'workspace init --profile' (custom mode) and in the init wizard's profile picker, and its folder under the profiles directory. Letters, digits, dashes and underscores.",
			Initial:     s.String(stepKeyProfileID),
			Validate:    w.validateID,
		}
	}}
}

func (w profileWizard) validateID(raw string) error {
	id := strings.TrimSpace(raw)
	if err := domain.ValidateProfileID(id); err != nil {
		return err
	}
	if w.exists(id) {
		return fmt.Errorf("profile %q already exists; pick another id, or start from it with 'devcontainer-cli profile copy <existing-id> <new-id>'", id)
	}
	return nil
}

func (w profileWizard) labelStep() Step {
	return Step{Key: stepKeyProfileLabel, Build: func(s *State) Field {
		return Field{
			Kind:        FieldInput,
			Section:     SectionProfile,
			Title:       "Label",
			Description: fmt.Sprintf("Describes the profile in the init wizard's profile picker and in 'devcontainer-cli profile info'. Empty uses %q.", defaultProfileLabel(strings.TrimSpace(s.String(stepKeyProfileID)))),
			Initial:     s.String(stepKeyProfileLabel),
		}
	}}
}

func defaultProfileLabel(id string) string {
	return "Custom Profile " + id
}

func (w profileWizard) scriptsStep() Step {
	return Step{Key: stepKeyProfileScripts, Build: func(s *State) Field {
		return Field{
			Kind:    FieldInput,
			Section: SectionScripts,
			Title:   "Custom scripts",
			Description: "Comma-separated paths to your own .sh files, each optionally ending in :build, :start, :service or :manual (when it runs; build by default). " +
				"They are copied into the profile, so it stays self-contained. Empty for none.",
			Initial:  s.String(stepKeyProfileScripts),
			Validate: func(v string) error { _, err := parseProfileScripts(v); return err },
			Preview:  previewProfileScripts,
		}
	}}
}

// parseProfileScripts reads the scripts answer: comma-separated
// `path[:when]` specs, each a regular file, no two landing on the same file
// name inside the profile.
func parseProfileScripts(raw string) ([]types.CustomScript, error) {
	var scripts []types.CustomScript
	seen := map[string]string{}
	for _, spec := range strings.Split(raw, ",") {
		if strings.TrimSpace(spec) == "" {
			continue
		}
		script, err := domain.ParseScriptSpec(strings.TrimSpace(spec))
		if err != nil {
			return nil, fmt.Errorf("script %q: %w", strings.TrimSpace(spec), err)
		}
		info, err := os.Stat(script.Source)
		if err != nil {
			return nil, fmt.Errorf("cannot read %s: %w", script.Source, err)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("%s is a directory, not a script", script.Source)
		}
		if other, dup := seen[script.File]; dup {
			return nil, fmt.Errorf("%s and %s would both be %s inside the profile; rename one", other, script.Source, script.File)
		}
		seen[script.File] = script.Source
		scripts = append(scripts, script)
	}
	return scripts, nil
}

func previewProfileScripts(raw string) []string {
	scripts, err := parseProfileScripts(raw)
	if err != nil {
		return nil
	}
	lines := make([]string, len(scripts))
	for i, s := range scripts {
		lines[i] = s.File + " — " + scriptWhenLabel(s.ResolvedWhen())
	}
	return lines
}

// scriptWhenLabel says when a script of the given kind runs.
func scriptWhenLabel(w types.ScriptWhen) string {
	switch w {
	case types.ScriptWhenStart:
		return "start — run once per container on start"
	case types.ScriptWhenService:
		return "service — run in background on every container start"
	case types.ScriptWhenManual:
		return "manual — only copy it to ~/post-script/"
	default:
		return "build — bake it into the image"
	}
}

func (w profileWizard) reviewStep() Step {
	return Step{Key: stepKeyProfileReview, Build: func(*State) Field {
		return Field{
			Kind:        FieldReview,
			Section:     SectionReview,
			Title:       "Review your profile",
			Description: "Nothing is saved yet. Confirm to save the profile, or pick an answer to change it.",
			Initial:     ReviewConfirm,
			Choices: []Option{{
				Value:       ReviewConfirm,
				Label:       "✓ Confirm and save",
				Description: "Save the profile with these answers, committed to the configuration repository when there is one.",
			}},
		}
	}}
}

// draft turns the answers into the profile to save. The scripts are parsed
// again: a file moved or deleted since it was given must fail the command
// rather than leave the profile silently without its scripts.
func (w profileWizard) draft(s *State) (ProfileDraft, error) {
	id := strings.TrimSpace(s.String(stepKeyProfileID))
	label := strings.TrimSpace(s.String(stepKeyProfileLabel))
	if label == "" {
		label = defaultProfileLabel(id)
	}
	scripts, err := parseProfileScripts(s.String(stepKeyProfileScripts))
	if err != nil {
		return ProfileDraft{}, err
	}
	return ProfileDraft{
		ID:      id,
		Label:   label,
		Modules: pickedModuleIDs(s),
		Scripts: scripts,
		Skills:  w.skills.selectedSkills(s),
	}, nil
}
