package commands

import "github.com/spf13/cobra"

func init() {
	register(newSkillCommand())
	register(newVolumeCommand())
	register(newSystemCommand())
}

func newSystemCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "system",
		Short: "Clean up CLI-managed resources, inspect the builder, and upgrade the CLI",
		Long: `devcontainer-cli system — machine-wide maintenance of what the CLI manages.

Subcommands:
  clean       Remove CLI-managed containers, images, networks, volumes, SSH
              blocks, build cache and stale catalog entries.
  builder     Inspect the devcontainer-cli BuildKit builder and its build cache.
  upgrade     Self-update the CLI binary from the latest GitHub release, or read
              its changes first (changelog).

Shared per-module volumes are never swept by 'system clean'; remove them with
'volume remove'.`,
		Example: `  # Review and remove unused CLI-managed resources
  devcontainer-cli system clean

  # Show the builder's state and cache usage
  devcontainer-cli system builder status

  # Check for and install a CLI update
  devcontainer-cli system upgrade --check
  devcontainer-cli system upgrade changelog
  devcontainer-cli system upgrade`,
		SilenceUsage: true,
	}
	cmd.AddCommand(newCleanCommand(), newSystemBuilderCommand(), newSystemUpgradeCommand())
	return cmd
}
