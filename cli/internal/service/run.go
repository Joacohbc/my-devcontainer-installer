package service

import (
	"fmt"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/docker"
)

// RunService spins up a container from a remote image without project files.
// The cli resolves the variant/image and prints the summary and next steps;
// this service owns the docker run/start orchestration.
type RunService struct {
	Report Reporter
}

// QuickRunSpec fully describes a quick-run container to create or resume.
type QuickRunSpec struct {
	// Source is what the container runs, recorded in its quick-run label
	// (see QuickRunSource) so a later run reuses it only for the same source.
	Source        string
	ContainerName string
	Image         string
	Volumes       []string // docker volume specs: name:/path or /host:/container
	Ports         []string // docker port specs: hostport:containerport
	// ExposeAll publishes ports on all interfaces (0.0.0.0). When false (the
	// default), specs without an explicit host IP are bound to 127.0.0.1 so the
	// port is not reachable from the local network.
	ExposeAll bool
	// SharedVolumes lists the reusable per-module shared volume IDs to mount
	// (e.g. "java", "claude-code"). Empty means none.
	SharedVolumes []string
}

// Quick-run sources: a profile's published image or an image definition.
const (
	QuickRunProfile = "profile"
	QuickRunImage   = "image"
)

// QuickRunSource is the quick-run label value for a container started from
// kind (QuickRunProfile or QuickRunImage) named name. The default container
// name dc-<name> is shared by a profile and a definition of the same name, so
// the label keeps the two apart.
func QuickRunSource(kind, name string) string {
	return kind + ":" + name
}

// normalizeQuickRunSource reads a quick-run label: labels written before the
// source was recorded hold a bare profile id.
func normalizeQuickRunSource(label string) string {
	if strings.Contains(label, ":") {
		return label
	}
	return QuickRunSource(QuickRunProfile, label)
}

// Run reuses the container if it already exists and was started by 'run'
// from the same source (starting it when stopped), otherwise creates it from
// the image. A container with the same name that was not created by 'run' (no
// quick-run label), or was started from another source, is left untouched and
// reported as an error instead of being hijacked or renamed. It reports
// progress and returns once the container is running.
func (s RunService) Run(spec QuickRunSpec) error {
	lookup := s.lookupQuickRunContainer(spec.ContainerName)
	if lookup.Exists {
		if err := lookup.reusableFor(spec.ContainerName, spec.Source); err != nil {
			return err
		}
		switch lookup.State {
		case StateRunning:
			s.Report.Success("✓ Container '%s' is already running.", spec.ContainerName)
			return nil
		case StateExited, StateCreated, StatePaused:
			s.Report.Warn("↻ Starting existing container '%s'...", spec.ContainerName)
			status, err := docker.DockerInherit([]string{"start", spec.ContainerName})
			if err != nil {
				return err
			}
			if status != 0 {
				return fmt.Errorf("docker start failed")
			}
			return nil
		}
	}

	args := []string{
		"run", "-d",
		"--name", spec.ContainerName,
		"--label", types.LabelManaged + "=true",
		"--label", types.LabelQuickRun + "=" + spec.Source,
	}
	if len(spec.SharedVolumes) > 0 {
		// Fail instead of letting 'docker run -v' create an unlabelled volume
		// that 'config volume list/clean' would never see.
		if err := EnsureSharedVolumes(spec.SharedVolumes); err != nil {
			return fmt.Errorf("%w (create them with 'devcontainer-cli config volume create %s')", err, strings.Join(spec.SharedVolumes, " "))
		}
		for _, id := range spec.SharedVolumes {
			args = append(args, "-v", types.SharedVolumeMount(id))
			if vol, ok := catalog.SharedVolumeByID(id); ok {
				for _, kv := range vol.Env {
					args = append(args, "-e", kv)
				}
			}
		}
	}
	for _, v := range spec.Volumes {
		args = append(args, "-v", v)
	}
	for _, p := range spec.Ports {
		if !spec.ExposeAll {
			p = domain.BindLoopback(p)
		}
		args = append(args, "-p", p)
	}
	args = append(args, spec.Image, "sleep", "infinity")

	s.Report.Warn("Pulling and starting container...")
	status, err := docker.DockerInherit(args)
	if err != nil {
		return err
	}
	if status != 0 {
		return fmt.Errorf("docker run failed")
	}
	return nil
}

// CopyAIScripts copies the named AI/dev tool installer scripts into the running
// container's devuser home, reusing InspectService.CopyAsset (which materializes
// the embedded script, docker cp's it and leaves it owned by devuser and
// executable). Names are the copyable asset ids (see assets.CopyableNames).
func (s RunService) CopyAIScripts(container string, names []string) error {
	if len(names) == 0 {
		return nil
	}
	inspectSvc := InspectService{Report: s.Report}
	for _, name := range names {
		s.Report.Info("Copying %s...", name)
		if err := inspectSvc.CopyAsset(container, name, ""); err != nil {
			return fmt.Errorf("copy asset %q: %w", name, err)
		}
	}
	s.Report.Success("✓ Copied %d AI tool script(s) into '%s'.", len(names), container)
	return nil
}

// ValidateContainerName reports an error if name is already used by a
// container that 'run' cannot safely reuse for source: one not created by a
// previous 'run', or one a previous 'run' started from another source. A free
// name, or one belonging to a quick-run container from the same source,
// returns nil. Intended for interactive prompt validation, so the user is
// asked again instead of Run failing on the same check.
func (s RunService) ValidateContainerName(name, source string) error {
	lookup := s.lookupQuickRunContainer(name)
	if !lookup.Exists {
		return nil
	}
	return lookup.reusableFor(name, source)
}

func nameConflictErr(name string) error {
	return fmt.Errorf("container name '%s' is already in use by an existing container that was not created by 'container run'; pick a different name (or remove/rename the existing container) and try again", name)
}

// quickRunLookup describes what's known about an existing container name:
// whether it exists, its execution state, and whether it carries the
// quick-run label (i.e. was created by a previous 'run' invocation and is
// therefore safe to reuse/restart).
type quickRunLookup struct {
	Exists   bool
	State    ContainerState
	QuickRun bool
	// Source is the normalized quick-run label (see QuickRunSource).
	Source string
}

// reusableFor reports whether an existing container may be reused for source:
// only a quick-run container started from that same source.
func (l quickRunLookup) reusableFor(name, source string) error {
	if !l.QuickRun {
		return nameConflictErr(name)
	}
	if l.Source != source {
		return fmt.Errorf("container name '%s' already belongs to a quick-run container started from %s, not %s; pick a different name (or remove that container) and try again", name, l.Source, source)
	}
	return nil
}

// lookupQuickRunContainer inspects name in a single docker call, returning
// both its state and whether it carries the quick-run label. A non-existent
// container yields a zero-value (Exists: false) result.
func (s RunService) lookupQuickRunContainer(name string) quickRunLookup {
	format := `{{.State.Status}}|{{index .Config.Labels "` + types.LabelQuickRun + `"}}`
	status, stdout, _, err := docker.DockerCapture([]string{"inspect", "-f", format, name})
	if err != nil || status != 0 {
		return quickRunLookup{}
	}
	state, label, found := strings.Cut(strings.TrimSpace(stdout), "|")
	if state == "" {
		return quickRunLookup{}
	}
	if !found || label == "" {
		return quickRunLookup{Exists: true, State: ContainerState(state)}
	}
	return quickRunLookup{Exists: true, State: ContainerState(state), QuickRun: true, Source: normalizeQuickRunSource(label)}
}
