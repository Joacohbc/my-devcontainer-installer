package catalog

import (
	"slices"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

// AllSharedVolumes returns every unique shared volume declared across all
// Dockerfile modules in catalog order (using default module options).
func AllSharedVolumes() []types.SharedVolumeSpec {
	seen := make(map[string]bool)
	var out []types.SharedVolumeSpec
	for _, m := range DockerfileModules {
		if m.SharedVolume == nil {
			continue
		}
		spec := m.SharedVolume(nil)
		if spec == nil || seen[spec.ID] {
			continue
		}
		seen[spec.ID] = true
		out = append(out, *spec)
	}
	return out
}

// SharedVolumeByID returns the catalog shared volume spec for id and whether it exists.
func SharedVolumeByID(id string) (types.SharedVolumeSpec, bool) {
	for _, spec := range AllSharedVolumes() {
		if spec.ID == id {
			return spec, true
		}
	}
	return types.SharedVolumeSpec{}, false
}

// SharedVolumeIDs returns all catalog shared volume IDs in catalog order.
func SharedVolumeIDs() []string {
	all := AllSharedVolumes()
	ids := make([]string, len(all))
	for i, s := range all {
		ids[i] = s.ID
	}
	return ids
}

// DefaultSyncSharedVolumes returns all shared volumes of category config
// (the default set synced by `config volume sync`).
func DefaultSyncSharedVolumes() []types.SharedVolumeSpec {
	var out []types.SharedVolumeSpec
	for _, s := range AllSharedVolumes() {
		if s.Category == types.SharedVolumeConfig {
			out = append(out, s)
		}
	}
	return out
}

// SharedVolumeModules returns the module IDs in catalog order that declare the
// given shared volume ID.
func SharedVolumeModules(id string) []types.ModuleID {
	var out []types.ModuleID
	for _, m := range DockerfileModules {
		if m.SharedVolume == nil {
			continue
		}
		spec := m.SharedVolume(nil)
		if spec != nil && spec.ID == id {
			out = append(out, m.ID)
		}
	}
	return out
}

// ResolveModuleSharedVolumes returns the unique shared volume specs declared by
// the given modules, their transitive Requires dependencies, and Always-on
// modules, preserving catalog order and applying each selected module's options.
func ResolveModuleSharedVolumes(modules []types.SelectedModule) []types.SharedVolumeSpec {
	selectedOpts := make(map[types.ModuleID]map[string]any, len(modules))
	active := make(map[types.ModuleID]bool, len(modules))
	var queue []types.ModuleID
	for _, m := range modules {
		selectedOpts[m.ID] = m.Options
		if !active[m.ID] {
			active[m.ID] = true
			queue = append(queue, m.ID)
		}
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		mod := GetDockerfileModule(id)
		if mod == nil {
			continue
		}
		for _, req := range mod.Requires {
			if !active[req] {
				active[req] = true
				queue = append(queue, req)
			}
		}
	}

	seen := make(map[string]bool)
	var out []types.SharedVolumeSpec
	for _, mod := range DockerfileModules {
		if !mod.Always && !active[mod.ID] {
			continue
		}
		if mod.SharedVolume == nil {
			continue
		}
		spec := mod.SharedVolume(selectedOpts[mod.ID])
		if spec == nil || seen[spec.ID] {
			continue
		}
		seen[spec.ID] = true
		out = append(out, *spec)
	}
	return out
}

// ResolveSharedVolumeIDs expands "all" (if present) to all available specs' IDs
// and deduplicates the resulting list while preserving order.
func ResolveSharedVolumeIDs(requested []string, available []types.SharedVolumeSpec) []string {
	var out []string
	for _, id := range requested {
		if id == "all" {
			for _, spec := range available {
				if !slices.Contains(out, spec.ID) {
					out = append(out, spec.ID)
				}
			}
			continue
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// RenderSharedVolumesTable renders the full catalogue table consumed by the
// container entrypoint and sync helper.
func RenderSharedVolumesTable() string {
	return types.RenderSharedVolumesTable(AllSharedVolumes())
}
