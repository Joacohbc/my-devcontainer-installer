package types

import (
	"strings"
	"testing"
)

func TestSharedVolumeNaming(t *testing.T) {
	if got, want := SharedVolumeName("java"), "devcontainer-vol-java"; got != want {
		t.Errorf("SharedVolumeName(java) = %q, want %q", got, want)
	}
	if !IsSharedVolumeName("devcontainer-vol-java") {
		t.Error("expected IsSharedVolumeName to return true for devcontainer-vol-java")
	}
	if IsSharedVolumeName("myproj_postgres_data") {
		t.Error("expected IsSharedVolumeName to return false for workspace volume")
	}
	if got, want := SharedVolumeMountPath("java"), "/mnt/shared/java"; got != want {
		t.Errorf("SharedVolumeMountPath(java) = %q, want %q", got, want)
	}
	if got, want := SharedVolumeMount("java"), "devcontainer-vol-java:/mnt/shared/java"; got != want {
		t.Errorf("SharedVolumeMount(java) = %q, want %q", got, want)
	}
	if strings.Contains(SharedVolumePrefix, "_") {
		t.Errorf("SharedVolumePrefix %q must not contain '_'", SharedVolumePrefix)
	}
}

func TestRenderSharedVolumesTable(t *testing.T) {
	specs := []SharedVolumeSpec{
		{
			ID:       "java",
			Label:    "Java caches",
			Category: SharedVolumeCache,
			Entries: []SharedVolumeEntry{
				{ID: "m2", Target: ".m2", Kind: SharedVolumeDir},
				{ID: "gradle", Target: ".gradle", Kind: SharedVolumeDir},
			},
		},
		{
			ID:       "aliases",
			Label:    "Shell aliases",
			Category: SharedVolumeConfig,
			Entries: []SharedVolumeEntry{
				{ID: "alias.sh", Target: ".alias.sh", Kind: SharedVolumeFile},
			},
		},
	}

	got := RenderSharedVolumesTable(specs)
	want := "java m2 dir .m2\njava gradle dir .gradle\naliases alias.sh file .alias.sh\n"
	if got != want {
		t.Errorf("RenderSharedVolumesTable =\n%q\nwant:\n%q", got, want)
	}
}
