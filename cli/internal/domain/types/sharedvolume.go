package types

import "strings"

// SharedVolumeKind distinguishes a directory entry from a single-file entry: a
// dir entry is mkdir'd in the volume, a file entry is touch'd, before symlinking.
type SharedVolumeKind string

const (
	SharedVolumeDir  SharedVolumeKind = "dir"
	SharedVolumeFile SharedVolumeKind = "file"
)

// SharedVolumeCategory classifies a shared volume as tool configuration (synced
// by default with `config volume sync`) or build/dependency cache.
type SharedVolumeCategory string

const (
	SharedVolumeConfig SharedVolumeCategory = "config"
	SharedVolumeCache  SharedVolumeCategory = "cache"
)

// SharedVolumeEntry maps one path inside a module's shared volume to its
// location in devuser's home directory.
type SharedVolumeEntry struct {
	ID     string           // subpath inside the volume, e.g. "claude"
	Target string           // path relative to DevUserHome, e.g. ".claude"
	Kind   SharedVolumeKind // dir -> mkdir+symlink; file -> touch+symlink
}

// SharedVolumeSpec declares a reusable, daemon-level Docker volume owned by
// one or more Dockerfile modules.
type SharedVolumeSpec struct {
	ID       string               // short volume id, e.g. "java", "claude-code"
	Label    string               // human-readable description for wizards & list
	Category SharedVolumeCategory // config or cache
	Entries  []SharedVolumeEntry  // paths projected into DevUserHome
	// Env holds "NAME=value" container variables a tool needs once its data
	// lives on the volume (another filesystem), set only when it is mounted.
	Env []string
}

// SharedVolumesEnv returns the Env of every spec, in order.
func SharedVolumesEnv(specs []SharedVolumeSpec) []string {
	var env []string
	for _, spec := range specs {
		env = append(env, spec.Env...)
	}
	return env
}

const (
	// SharedVolumePrefix is prepended to a module shared-volume ID to form the
	// daemon-level Docker volume name (e.g. devcontainer-vol-java).
	SharedVolumePrefix = "devcontainer-vol-"

	// SharedVolumesMountRoot is the parent directory inside containers where
	// opted-in module shared volumes are mounted (<root>/<id>).
	SharedVolumesMountRoot = "/mnt/shared"

	// SharedVolumesLibDir is where the image keeps the shell library and the
	// rendered catalogue it reads, outside devuser's home.
	SharedVolumesLibDir = "/usr/local/lib/devcontainer"

	// SharedVolumesLibFile is the embedded asset holding the shared-volumes
	// shell library. Listed in cleanup.CopyFiles so edits rebuild the image.
	SharedVolumesLibFile = "shared-volumes.sh"

	// SharedVolumesTableFileName is the generated catalogue file written into the
	// build directory and folded into the image fingerprint.
	SharedVolumesTableFileName = "shared-volumes-entries"

	// SharedVolumeAliasesID is the shared volume ID for user-defined aliases.
	SharedVolumeAliasesID = "aliases"

	// SharedVolumeAliasEntryID is the entry ID of the user's shell alias file.
	SharedVolumeAliasEntryID = "alias.sh"

	// SharedVolumeAliasTarget is where that entry is symlinked inside the
	// container, relative to DevUserHome.
	SharedVolumeAliasTarget = ".alias.sh"
)

// SharedVolumeName returns the Docker volume name for a shared volume ID.
func SharedVolumeName(id string) string {
	return SharedVolumePrefix + id
}

// IsSharedVolumeName reports whether name is a CLI-managed per-module shared
// volume name.
func IsSharedVolumeName(name string) bool {
	return strings.HasPrefix(name, SharedVolumePrefix)
}

// SharedVolumeMountPath returns the in-container mount path for a shared volume.
func SharedVolumeMountPath(id string) string {
	return SharedVolumesMountRoot + "/" + id
}

// SharedVolumeMount returns the docker volume mount spec ("name:path") for id.
func SharedVolumeMount(id string) string {
	return SharedVolumeName(id) + ":" + SharedVolumeMountPath(id)
}

// RenderSharedVolumesTable renders the catalogue in a simple whitespace-delimited
// format consumed by POSIX `while read -r vol_id entry_id kind target`:
// "<vol_id> <entry_id> <kind> <target>", one entry per line.
func RenderSharedVolumesTable(specs []SharedVolumeSpec) string {
	var b strings.Builder
	for _, spec := range specs {
		for _, e := range spec.Entries {
			b.WriteString(spec.ID)
			b.WriteByte(' ')
			b.WriteString(e.ID)
			b.WriteByte(' ')
			b.WriteString(string(e.Kind))
			b.WriteByte(' ')
			b.WriteString(e.Target)
			b.WriteByte('\n')
		}
	}
	return b.String()
}
