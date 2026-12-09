package catalog

import (
	"slices"
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

func TestAllSharedVolumes_Invariants(t *testing.T) {
	all := AllSharedVolumes()
	if len(all) == 0 {
		t.Fatal("expected at least one shared volume in catalog")
	}

	volIDs := map[string]bool{}
	targets := map[string]string{}

	for _, spec := range all {
		if spec.ID == "" || spec.Label == "" {
			t.Errorf("shared volume has empty ID or Label: %+v", spec)
		}
		if strings.ContainsAny(spec.ID, " \t\n_") {
			t.Errorf("shared volume ID %q must not contain whitespace or '_'", spec.ID)
		}
		if spec.Category != types.SharedVolumeConfig && spec.Category != types.SharedVolumeCache {
			t.Errorf("shared volume %q has invalid category %q", spec.ID, spec.Category)
		}
		if volIDs[spec.ID] {
			t.Errorf("duplicate shared volume ID %q", spec.ID)
		}
		volIDs[spec.ID] = true

		if len(spec.Entries) == 0 {
			t.Errorf("shared volume %q must declare at least one entry", spec.ID)
		}
		entryIDs := map[string]bool{}
		for _, e := range spec.Entries {
			if e.ID == "" || e.Target == "" {
				t.Errorf("shared volume %q entry has empty ID/Target: %+v", spec.ID, e)
			}
			if strings.ContainsAny(e.ID, " \t\n") || strings.ContainsAny(e.Target, " \t\n") {
				t.Errorf("shared volume %q entry %+v must not contain whitespace", spec.ID, e)
			}
			if e.Kind != types.SharedVolumeDir && e.Kind != types.SharedVolumeFile {
				t.Errorf("shared volume %q entry %q has invalid kind %q", spec.ID, e.ID, e.Kind)
			}
			if entryIDs[e.ID] {
				t.Errorf("shared volume %q has duplicate entry ID %q", spec.ID, e.ID)
			}
			entryIDs[e.ID] = true

			if prevVol, dup := targets[e.Target]; dup {
				t.Errorf("target %q collides between volume %q and %q", e.Target, prevVol, spec.ID)
			}
			targets[e.Target] = spec.ID
		}
	}
}

func TestCatalogSharedVolumeContract_16Modules(t *testing.T) {
	wantModuleToVol := map[types.ModuleID]struct {
		volID string
		cat   types.SharedVolumeCategory
	}{
		types.ModuleAliases:        {volID: "aliases", cat: types.SharedVolumeConfig},
		types.ModuleBase:           {volID: "agents", cat: types.SharedVolumeConfig},
		types.ModuleGithubCli:      {volID: "github-cli", cat: types.SharedVolumeConfig},
		types.ModuleClaudeCode:     {volID: "claude-code", cat: types.SharedVolumeConfig},
		types.ModuleAntigravityCli: {volID: "antigravity-cli", cat: types.SharedVolumeConfig},
		types.ModuleCodexCli:       {volID: "codex-cli", cat: types.SharedVolumeConfig},
		types.ModuleHerdr:          {volID: "herdr", cat: types.SharedVolumeConfig},
		types.ModuleJavaTemurin:    {volID: "java", cat: types.SharedVolumeCache},
		types.ModuleJavaOpenjdk:    {volID: "java", cat: types.SharedVolumeCache},
		types.ModuleGolang:         {volID: "golang", cat: types.SharedVolumeCache},
		types.ModulePython:         {volID: "python", cat: types.SharedVolumeCache},
		types.ModuleNodejs:         {volID: "nodejs", cat: types.SharedVolumeCache},
		types.ModulePnpm:           {volID: "pnpm", cat: types.SharedVolumeCache},
		types.ModuleYarn:           {volID: "yarn", cat: types.SharedVolumeCache},
		types.ModuleBun:            {volID: "bun", cat: types.SharedVolumeCache},
		types.ModuleRust:           {volID: "rust", cat: types.SharedVolumeCache},
	}

	var gotCount int
	for _, mod := range DockerfileModules {
		if mod.SharedVolume == nil {
			continue
		}
		gotCount++
		want, ok := wantModuleToVol[mod.ID]
		if !ok {
			t.Errorf("unexpected module %q declaring SharedVolume", mod.ID)
			continue
		}
		spec := mod.SharedVolume()
		if spec == nil || spec.ID != want.volID || spec.Category != want.cat {
			t.Errorf("module %q SharedVolume = %+v, want ID=%q cat=%q", mod.ID, spec, want.volID, want.cat)
		}
	}
	if gotCount != len(wantModuleToVol) {
		t.Errorf("expected %d modules declaring SharedVolume, got %d", len(wantModuleToVol), gotCount)
	}

	yarnSpec, ok := SharedVolumeByID("yarn")
	if !ok {
		t.Fatal("expected yarn shared volume")
	}
	var hasBerry, hasClassic bool
	for _, e := range yarnSpec.Entries {
		if e.Target == ".yarn/berry/cache" {
			hasBerry = true
		}
		if e.Target == ".cache/yarn" {
			hasClassic = true
		}
	}
	if !hasBerry || !hasClassic {
		t.Errorf("yarn shared volume must include both .yarn/berry/cache and .cache/yarn, got %+v", yarnSpec.Entries)
	}
}

func TestJavaModulesShareJavaVolumeAndRespectMavenOption(t *testing.T) {
	temurin := ResolveModuleSharedVolumes([]types.SelectedModule{{ID: types.ModuleJavaTemurin}})
	openjdk := ResolveModuleSharedVolumes([]types.SelectedModule{{ID: types.ModuleJavaOpenjdk}})

	hasJava := func(specs []types.SharedVolumeSpec) (types.SharedVolumeSpec, bool) {
		for _, s := range specs {
			if s.ID == "java" {
				return s, true
			}
		}
		return types.SharedVolumeSpec{}, false
	}

	s1, ok1 := hasJava(temurin)
	s2, ok2 := hasJava(openjdk)
	if !ok1 || !ok2 {
		t.Fatalf("expected both java modules to declare 'java' shared volume (temurin=%v, openjdk=%v)", ok1, ok2)
	}
	if len(s1.Entries) != 2 || len(s2.Entries) != 2 {
		t.Fatalf("expected default maven+gradle entries on both java modules, got %+v and %+v", s1.Entries, s2.Entries)
	}

	noMaven := ResolveModuleSharedVolumes([]types.SelectedModule{{
		ID:      types.ModuleJavaTemurin,
		Options: map[string]any{"maven": false},
	}})
	s3, ok3 := hasJava(noMaven)
	if !ok3 {
		t.Fatal("expected 'java' volume even with maven=false")
	}
	// The spec ignores module options: the entrypoint links both entries from
	// the shared catalogue table, so the declared spec must list both too.
	if len(s3.Entries) != 2 {
		t.Errorf("expected .m2 and .gradle entries even when maven=false, got %+v", s3.Entries)
	}
}

func TestResolveModuleSharedVolumes_ExpandsTransitiveRequires(t *testing.T) {
	specs := ResolveModuleSharedVolumes([]types.SelectedModule{{ID: types.ModulePnpm}})
	ids := make([]string, len(specs))
	for i, s := range specs {
		ids[i] = s.ID
	}
	for _, want := range []string{"agents", "aliases", "github-cli", "nodejs", "pnpm"} {
		if !slices.Contains(ids, want) {
			t.Errorf("pnpm requires nodejs -> github-cli; expected %q in %v", want, ids)
		}
	}

	androidSpecs := ResolveModuleSharedVolumes([]types.SelectedModule{{ID: types.ModuleAndroidSdk}})
	androidIDs := make([]string, len(androidSpecs))
	for i, s := range androidSpecs {
		androidIDs[i] = s.ID
	}
	if !slices.Contains(androidIDs, "java") {
		t.Errorf("android-sdk requires java-temurin; expected 'java' in %v", androidIDs)
	}
}

func TestResolveSharedVolumeIDs(t *testing.T) {
	avail := []types.SharedVolumeSpec{
		{ID: "agents"},
		{ID: "aliases"},
		{ID: "java"},
	}
	got := ResolveSharedVolumeIDs([]string{"java", "all", "java"}, avail)
	want := []string{"java", "agents", "aliases"}
	if !slices.Equal(got, want) {
		t.Errorf("ResolveSharedVolumeIDs = %v, want %v", got, want)
	}
}

func TestSharedVolumeModulesAndDefaults(t *testing.T) {
	mods := SharedVolumeModules("java")
	if len(mods) != 2 {
		t.Errorf("expected 2 modules for 'java' volume, got %v", mods)
	}
	defaults := DefaultSyncSharedVolumes()
	if len(defaults) == 0 {
		t.Fatal("expected default sync shared volumes")
	}
	for _, s := range defaults {
		if s.Category != types.SharedVolumeConfig {
			t.Errorf("DefaultSyncSharedVolumes included non-config volume %q (%s)", s.ID, s.Category)
		}
	}
}
