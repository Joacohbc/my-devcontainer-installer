package commands

import "github.com/spf13/cobra"

func init() {
	register(newWorkspaceCommand())
	register(newContainerCommand())
	register(newAccessCommand())
	register(newInspectCommand())
}

func newWorkspaceCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "workspace",
		Short: "Manage project workspace lifecycle and containers",
		Long: `devcontainer-cli workspace — manage the complete lifecycle of project devcontainers.

Provides subcommands to initialize (init, auto-init), bring the stack up or
down, start, stop or restart its containers, destroy it, pass through to docker
compose, update the project's image (update), and import or export
configurations for the current project workspace.`,
		Example: `  # Create a workspace configuration with the interactive wizard
  devcontainer-cli workspace init

  # Detect the stack and initialize without prompts
  devcontainer-cli workspace auto-init

  # Bring up containers
  devcontainer-cli workspace up

  # Stop the containers without removing them, then resume them
  devcontainer-cli workspace stop
  devcontainer-cli workspace start

  # Stop and remove containers
  devcontainer-cli workspace down

  # Run docker compose passthrough
  devcontainer-cli workspace compose ps`,
		SilenceUsage: true,
	}

	cmd.AddCommand(
		newInitCommand(),
		newAutoInitCommand(),
		newUpCommand(),
		newDownCommand(),
		newDestroyCommand(),
		newComposeCommand(),
		newWorkspaceUpdateCommand(),
		newWorkspaceExportCommand(),
		newWorkspaceImportCommand(),
	)
	cmd.AddCommand(newWorkspaceLifecycleCommands()...)

	return cmd
}

func newContainerCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "container",
		Short: "Run, start, stop, restart, and destroy individual containers",
		Long: `devcontainer-cli container — spin up throwaway containers and control the
lifecycle of one container at a time (start, stop, restart, destroy).

Use 'container run' for a one-off container without project files, or use
'start', 'stop', 'restart', and 'destroy' against a specific container, named as
an argument or with --container. They always need a container: for the current
project's whole stack use 'workspace start', 'workspace stop' and
'workspace restart'.`,
		Example: `  # Spin up a throwaway Python container
  devcontainer-cli container run --profile python

  # Start or stop a specific container
  devcontainer-cli container start dc-python
  devcontainer-cli container stop dc-python

  # Restart one container
  devcontainer-cli container restart dc-python

  # Destroy a standalone container
  devcontainer-cli container destroy dc-python --yes`,
		SilenceUsage: true,
	}

	cmd.AddCommand(newRunCommand())
	cmd.AddCommand(newContainerLifecycleCommands()...)
	cmd.AddCommand(newContainerDestroyCommand())

	return cmd
}

func newAccessCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "access",
		Short: "Connect to and interact with running devcontainers",
		Long: `devcontainer-cli access — connect to and interact with running devcontainers.

Provides interactive shells, SSH connectivity, port forwarding, routing, network
linking, file copy and listing, and password management for active containers.`,
		Example: `  # Open a shell in the container
  devcontainer-cli access shell

  # Connect over SSH
  devcontainer-cli access ssh

  # Forward a port
  devcontainer-cli access forward 3000

  # Copy files into or out of container
  devcontainer-cli access copy ./file.txt devcontainer:/tmp/`,
		SilenceUsage: true,
	}

	cmd.AddCommand(
		newShellCommand(),
		newSshCommand(),
		newPortForwardCommand(),
		newRouteCommand(),
		newNetworkCommand(),
		newCopyCommand(),
		newFilesCommand(),
		newPasswordCommand(),
	)

	return cmd
}

func newInspectCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "inspect",
		Short: "Inspect container status, logs, files, and context",
		Long: `devcontainer-cli inspect — observability and inspection commands for devcontainers.

Check container status, inspect container metadata and network configuration,
tail logs, and examine container context. To list files inside a container use
'access files'.`,
		Example: `  # Check project container status
  devcontainer-cli inspect status

  # View container metadata
  devcontainer-cli inspect info

  # Tail container logs
  devcontainer-cli inspect logs -f`,
		SilenceUsage: true,
	}

	cmd.AddCommand(
		newStatusCommand(),
		newInfoCommand(),
		newLogsCommand(),
		newContextCommand(),
	)

	return cmd
}
