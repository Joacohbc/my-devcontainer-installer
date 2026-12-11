package service

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

func writeScript(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func noProfiles(string) bool { return false }

// Every profile create screen says which section it belongs to and what it
// decides, and the run ends on the review.
func TestProfileWizardStepsExplainThemselvesAndEndOnTheReview(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	w := newProfileWizard(noProfiles)
	var keys []string
	walkWizard(w.steps, map[string]any{stepKeyProfileID: "web", stepKeySkillsEnabled: true}, func(step Step, f Field) {
		keys = append(keys, step.Key)
		if f.Section == "" || f.Description == "" {
			t.Errorf("step %q lacks Section or Description", step.Key)
		}
	})
	if keys[0] != stepKeyProfileID || keys[len(keys)-1] != stepKeyProfileReview {
		t.Errorf("steps run %v, want the id first and the review last", keys)
	}
	if !slices.Contains(keys, stepKeyProfileScripts) || !slices.Contains(keys, stepKeySkillsEnabled) {
		t.Errorf("steps %v lack the scripts or skills steps", keys)
	}
}

func TestProfileWizardRefusesABadOrTakenID(t *testing.T) {
	w := newProfileWizard(func(id string) bool { return id == "node" })
	if err := w.validateID("bad id"); err == nil {
		t.Error("an id with a space was accepted")
	}
	if err := w.validateID("node"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("a taken id: err = %v, want already exists", err)
	}
	if err := w.validateID(" web "); err != nil {
		t.Errorf("a free id refused: %v", err)
	}
}

func TestParseProfileScripts(t *testing.T) {
	dir := t.TempDir()
	setup := writeScript(t, dir, "setup.sh")
	other := filepath.Join(t.TempDir(), "setup.sh")
	writeScript(t, filepath.Dir(other), "setup.sh")
	svc := writeScript(t, dir, "svc.sh")

	scripts, err := parseProfileScripts(setup + ", " + svc + ":service")
	if err != nil {
		t.Fatalf("valid scripts refused: %v", err)
	}
	if len(scripts) != 2 || scripts[1].When != types.ScriptWhenService {
		t.Errorf("scripts = %+v, want two with the second as a service", scripts)
	}
	if got, err := parseProfileScripts("  "); err != nil || got != nil {
		t.Errorf("empty answer = %v, %v; want none", got, err)
	}
	if _, err := parseProfileScripts(filepath.Join(dir, "missing.sh")); err == nil {
		t.Error("a missing file was accepted")
	}
	if _, err := parseProfileScripts(dir); err == nil {
		t.Error("a directory was accepted as a script")
	}
	if _, err := parseProfileScripts(setup + "," + other); err == nil {
		t.Error("two scripts with the same file name were accepted")
	}
	if got := previewProfileScripts(svc + ":service"); len(got) != 1 || !strings.Contains(got[0], "svc.sh — service") {
		t.Errorf("preview = %v", got)
	}
}

// The answers become the profile to save: a blank label falls back to the
// default, and the modules, scripts and skills come through.
func TestProfileWizardDraft(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	script := writeScript(t, t.TempDir(), "boot.sh")
	prompter := scriptedPrompter{answers: map[string]any{
		stepKeyProfileID:                           " web ",
		stepKeyProfileLabel:                        "  ",
		categoryStepKey(types.UICategoryLanguages): []string{"nodejs"},
		stepKeyProfileScripts:                      script + ":start",
		stepKeySkillsEnabled:                       false,
	}}
	draft, err := GenerateService{Report: nopReporter{}}.profileDraft(newProfileWizard(noProfiles), prompter)
	if err != nil {
		t.Fatalf("wizard: %v", err)
	}
	if draft.ID != "web" || draft.Label != "Custom Profile web" {
		t.Errorf("id %q label %q, want web and the default label", draft.ID, draft.Label)
	}
	if !slices.Contains(draft.Modules, "nodejs") {
		t.Errorf("modules = %v, want nodejs", draft.Modules)
	}
	if len(draft.Scripts) != 1 || draft.Scripts[0].When != types.ScriptWhenStart {
		t.Errorf("scripts = %+v", draft.Scripts)
	}
	if len(draft.Skills.Skills) != 0 {
		t.Errorf("skills = %v, want none", draft.Skills.Skills)
	}
	if p := draft.Profile(); p.ID != "web" || len(p.Scripts) != 1 {
		t.Errorf("profile = %+v", p)
	}
}

type fieldPrompter struct {
	scriptedPrompter
	asked  []Field
	answer any
}

func (p *fieldPrompter) Prompt(f Field) (any, error) {
	p.asked = append(p.asked, f)
	return p.answer, nil
}

type confirmOnly struct {
	scriptedPrompter
	title string
}

func (p *confirmOnly) Confirm(title string) (bool, error) {
	p.title = title
	return true, errors.New("plain")
}

// A prompter that can show a field's help gets the whole field; one that
// cannot gets a plain Confirm with the title.
func TestConfirmFieldUsesTheFieldWhenThePrompterCan(t *testing.T) {
	f := gitInitField("/tmp/project")
	if !strings.Contains(f.Description, "/tmp/project") {
		t.Errorf("help %q does not name the directory", f.Description)
	}

	rich := &fieldPrompter{answer: true}
	if yes, err := confirmField(rich, f); err != nil || !yes || len(rich.asked) != 1 || rich.asked[0].Description != f.Description {
		t.Errorf("rich prompter: yes %v err %v asked %+v", yes, err, rich.asked)
	}

	plain := &confirmOnly{}
	if _, err := confirmField(plain, f); err == nil || plain.title != f.Title {
		t.Errorf("plain prompter: err %v title %q, want the Confirm fallback with the title", err, plain.title)
	}
}

// A script removed between its step and the review fails the command instead
// of saving the profile without it.
func TestProfileWizardFailsWhenAScriptVanishes(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	script := writeScript(t, t.TempDir(), "gone.sh")
	w := newProfileWizard(noProfiles)
	state := NewState()
	state.Set(stepKeyProfileID, "web")
	state.Set(stepKeyProfileScripts, script)
	if err := os.Remove(script); err != nil {
		t.Fatal(err)
	}
	if _, err := w.draft(state); err == nil {
		t.Error("draft accepted a script that no longer exists")
	}
}
