package service

import (
	"fmt"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/docker"
)

// LifecycleService runs docker compose lifecycle verbs and container-targeted
// start/stop/remove operations for a project. The cli resolves the compose
// file, workspace and flags; this service owns the docker calls and progress.
type LifecycleService struct {
	Report Reporter
}

// Compose runs "docker compose <verb>" (start/stop/restart) for the project.
func (s LifecycleService) Compose(composeFile, verb string) error {
	s.Report.Warn("\nRunning 'docker compose %s'...", verb)
	return docker.DockerComposeOrThrow(composeFile, []string{verb}, nil)
}

// Passthrough runs an arbitrary "docker compose" subcommand for the project,
// forwarding args verbatim after "-f <composeFile> [--env-file <envFile>]". It
// backs the "compose"/"dc" escape hatch: any compose verb the CLI does not wrap
// (exec, ps, top, config, kill, run, …) reaches every service in the generated
// stack — including database services like postgres/valkey/mongo — scoped to this
// project. envFile is prepended as a top-level --env-file flag (before the
// subcommand) when non-empty; pass "" to let compose fall back to its own .env
// autoload. args is forwarded exactly as the user typed it.
func (s LifecycleService) Passthrough(composeFile, envFile string, args []string) error {
	composeArgs := args
	if envFile != "" {
		composeArgs = append([]string{"--env-file", envFile}, args...)
	}
	status, err := docker.DockerCompose(composeFile, composeArgs, nil)
	if err != nil {
		return err
	}
	if status != 0 {
		return fmt.Errorf("docker compose exited with code %d", status)
	}
	return nil
}

// Up brings the stack up detached, optionally building images first.
func (s LifecycleService) Up(composeFile, workspace string, build bool) error {
	args := []string{"up", "-d"}
	if build {
		args = append(args, "--build")
	}
	if err := checkSubnetFree(composeFile, workspace); err != nil {
		return err
	}
	s.Report.Warn("\nBringing up '%s'...", workspace)
	if err := EnsureComposeSharedVolumes(composeFile); err != nil {
		return err
	}
	status, err := BuilderService{Report: s.Report}.ComposeUp(composeFile, build)
	if err != nil {
		return err
	}
	if status != 0 {
		return fmt.Errorf("docker compose -f %s %s failed", composeFile, strings.Join(args, " "))
	}
	if build {
		// The container now runs the rebuilt image; the one it replaced is unused.
		PruneService{Report: s.Report}.CollectProjectImages()
	}
	return nil
}

// Down brings the stack down, optionally removing named volumes (deletes data).
// A compose file docker can no longer parse (e.g. an invalid port mapping from
// an older or hand-edited config) must not strand the stack, so on failure it
// retries by project name: compose then finds the stack's resources by their
// com.docker.compose.project label instead of reading the file.
func (s LifecycleService) Down(composeFile, workspace string, removeVolumes bool) error {
	args := []string{"down"}
	suffix := ""
	if removeVolumes {
		args = append(args, "-v")
		suffix = " (with volumes)"
	}
	s.Report.Warn("\nBringing down '%s'%s...", workspace, suffix)
	err := docker.DockerComposeOrThrow(composeFile, args, nil)
	if err == nil {
		return nil
	}
	s.Report.Warn("%v; retrying by project name '%s'", err, workspace)
	return docker.DockerComposeProjectOrThrow(workspace, args)
}

// StartContainer starts a single named container.
func (s LifecycleService) StartContainer(name string) error {
	s.Report.Warn("\nStarting container '%s'...", name)
	status, err := docker.DockerInherit([]string{"start", name})
	if err != nil {
		return err
	}
	if status != 0 {
		return fmt.Errorf("docker start failed")
	}
	return nil
}

// StopContainer stops a single named container.
func (s LifecycleService) StopContainer(name string) error {
	s.Report.Warn("\nStopping container '%s'...", name)
	status, err := docker.DockerInherit([]string{"stop", name})
	if err != nil {
		return err
	}
	if status != 0 {
		return fmt.Errorf("docker stop failed")
	}
	return nil
}

// RestartContainer restarts a single named container.
func (s LifecycleService) RestartContainer(name string) error {
	s.Report.Warn("\nRestarting container '%s'...", name)
	status, err := docker.DockerInherit([]string{"restart", name})
	if err != nil {
		return err
	}
	if status != 0 {
		return fmt.Errorf("docker restart failed")
	}
	return nil
}

// RemoveContainer stops then removes a single named container.
func (s LifecycleService) RemoveContainer(name string) error {
	s.Report.Warn("\nStopping and removing container '%s'...", name)
	_, _ = docker.DockerInherit([]string{"stop", name})
	status, err := docker.DockerInherit([]string{"rm", name})
	if err != nil {
		return err
	}
	if status != 0 {
		return fmt.Errorf("docker rm failed")
	}
	return nil
}
