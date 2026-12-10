package commands

import (
	"fmt"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/cli/ui"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

type lifecycleVerb struct {
	name           string
	projectSummary string
	projectLong    string
	containerShort string
	containerLong  string
	complete       containerCompletionFunc
	containerOp    func(service.LifecycleService, string) error
}

var lifecycleVerbs = []lifecycleVerb{
	{
		name:           "start",
		projectSummary: "Start the current project's stopped containers",
		projectLong: `devcontainer-cli workspace start — resume the current project's stopped
containers by wrapping 'docker compose -f .dc_<workspace>/build/docker-compose.yml start'.

Unlike 'workspace up' it never creates or recreates containers: it only resumes
ones that are stopped. To start one named container use 'container start'.`,
		containerShort: "Start one stopped container by name",
		containerLong: `devcontainer-cli container start — start one existing, stopped container via
'docker start'. Name it as an argument or with --container.

To resume the whole project stack use 'workspace start'.`,
		complete:    completeStoppedContainers,
		containerOp: service.LifecycleService.StartContainer,
	},
	{
		name:           "stop",
		projectSummary: "Stop the current project's running containers without removing them",
		projectLong: `devcontainer-cli workspace stop — stop the current project's running
containers by wrapping 'docker compose -f .dc_<workspace>/build/docker-compose.yml stop'.

Containers, volumes and networks stay in place so 'workspace start' can resume
them. Use 'workspace down' to remove the project's containers instead.`,
		containerShort: "Stop one running container by name, without removing it",
		containerLong: `devcontainer-cli container stop — stop one running container via
'docker stop', leaving it in place so 'container start' can resume it. Name it
as an argument or with --container.

To stop the whole project stack use 'workspace stop'; to remove a container use
'container destroy'.`,
		complete:    completeRunningContainers,
		containerOp: service.LifecycleService.StopContainer,
	},
	{
		name:           "restart",
		projectSummary: "Restart the current project's containers without recreating them",
		projectLong: `devcontainer-cli workspace restart — restart the current project's containers
by wrapping 'docker compose -f .dc_<workspace>/build/docker-compose.yml restart'.

The containers must already exist (run 'workspace up' first). Configuration
changes in the compose file are NOT applied: use 'workspace up' for that.`,
		containerShort: "Restart one container by name without recreating it",
		containerLong: `devcontainer-cli container restart — restart one existing container via
'docker restart'. Name it as an argument or with --container.

To restart the whole project stack use 'workspace restart'.`,
		complete:    completeContainers,
		containerOp: service.LifecycleService.RestartContainer,
	},
}

func newWorkspaceLifecycleCommands() []*cobra.Command {
	var cmds []*cobra.Command
	for _, v := range lifecycleVerbs {
		cmds = append(cmds, &cobra.Command{
			Use:          v.name,
			Short:        v.projectSummary,
			Long:         v.projectLong,
			Example:      "  devcontainer-cli workspace " + v.name,
			Args:         cobra.NoArgs,
			SilenceUsage: true,
			RunE: func(*cobra.Command, []string) error {
				return runLifecycle(v.name)
			},
		})
	}
	return cmds
}

func newContainerLifecycleCommands() []*cobra.Command {
	var cmds []*cobra.Command
	for _, v := range lifecycleVerbs {
		cmd := &cobra.Command{
			Use:   v.name + " [container]",
			Short: v.containerShort,
			Long:  v.containerLong,
			Example: fmt.Sprintf(`  devcontainer-cli container %[1]s dc-python
  devcontainer-cli container %[1]s --container myproject-postgres`, v.name),
			Args:              cobra.MaximumNArgs(1),
			ValidArgsFunction: completeContainerArg(v.complete),
			SilenceUsage:      true,
			RunE: func(cmd *cobra.Command, args []string) error {
				return runContainerLifecycle(cmd, args, v)
			},
		}
		addContainerFlagFiltered(cmd, v.complete)
		cmds = append(cmds, cmd)
	}
	return cmds
}

func runContainerLifecycle(cmd *cobra.Command, args []string, v lifecycleVerb) error {
	containerName, err := resolveLifecycleContainer(cmd, args)
	if err != nil {
		return err
	}
	if containerName == "" {
		return fmt.Errorf("no container given: pass its name or --container; to %s the current project's stack run 'devcontainer-cli workspace %s'", v.name, v.name)
	}
	if err := v.containerOp(service.LifecycleService{Report: ui.Console{}}, containerName); err != nil {
		return err
	}
	ui.Done()
	return nil
}

func resolveLifecycleContainer(cmd *cobra.Command, args []string) (string, error) {
	var pos string
	if len(args) > 0 {
		pos = strings.TrimSpace(args[0])
		if pos == "" {
			return "", fmt.Errorf("container name cannot be empty")
		}
	}
	if !cmd.Flags().Changed("container") {
		return pos, nil
	}
	rawFlag, _ := cmd.Flags().GetString("container")
	flagName := strings.TrimSpace(rawFlag)
	if flagName == "" {
		return "", fmt.Errorf("container name cannot be empty")
	}
	if pos != "" && pos != flagName {
		return "", fmt.Errorf("cannot specify both a positional container %q and --container %q", pos, flagName)
	}
	return flagName, nil
}

func runLifecycle(verb string) error {
	cwd, err := currentDir()
	if err != nil {
		return err
	}
	composeFile, err := resolveProjectComposeFile(cwd)
	if err != nil {
		return err
	}
	console := ui.Console{}
	svc := service.LifecycleService{Report: console}
	if err := svc.Compose(composeFile, verb); err != nil {
		return err
	}
	console.Done()
	return nil
}
