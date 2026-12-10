package commands

import (
	"os"

	"github.com/charmbracelet/log"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/cli/logger"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

// NewRootCommand builds the full command tree. The root command itself only
// prints the CLI version or its help; generating lives in 'workspace init'.
func NewRootCommand(v string) *cobra.Command {
	version = v
	types.CLIVersion = v
	root := &cobra.Command{
		Use:   "devcontainer-cli",
		Short: "Generate and manage reproducible Docker devcontainers",
		Long: `devcontainer-cli — generate and manage reproducible Docker devcontainers.

Start a project with 'workspace init' (interactive wizard) or 'workspace
auto-init' (detects the stack, no questions). Generated files are written under
.dc_<workspace>/ next to your project and the result is recorded so the other
commands can find it.

Commands are grouped by the resource they act on:
  workspace    The current project and its compose stack (init, auto-init, up, down, start, stop, restart, destroy, compose, update, export, import)
  container    One container, named explicitly, or a throwaway one (run, start, stop, restart, destroy)
  access       Reach a running devcontainer (shell, ssh, forward, route, network, copy, files, password)
  inspect      Observe containers (status, info, logs, context)
  profile      Reusable module bundles (list, info, create, copy, remove)
  image        Reusable, named devcontainer images (list, info, create, build, pull, export, remove)
  skill        Agent skills installed into projects (list, info, add, remove, install)
  volume       Reusable per-module shared volumes (list, create, remove, sync, backup, restore)
  system       Machine-wide maintenance (clean, builder, upgrade)
  config       Global settings applied to every project (registry, git-init, db-user, db-password, ssh-key, ssh-config-file, alias)
  agent        Unattended, never-interactive facade for AI assistants

AI assistants start with the agent facade (agent cli-info, create, run, exec, forward, destroy).

Run 'devcontainer-cli <command> --help' for any command.`,
		Example: `  # Design a devcontainer for the current directory with the wizard
  devcontainer-cli workspace init

  # Non-interactive generation with explicit modules and a database service
  devcontainer-cli workspace init --modules nodejs,golang --services postgres --no-interactive --force

  # Run a throwaway container from a prebuilt remote image (no project files)
  devcontainer-cli container run --profile nodejs

  # Bring the project up, open a shell, forward a port
  devcontainer-cli workspace up
  devcontainer-cli access shell
  devcontainer-cli access forward 3000

  # Inspect the project's containers
  devcontainer-cli inspect status
  devcontainer-cli inspect logs -f`,
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          runRoot,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if err := configureRootLogger(cmd); err != nil {
				return err
			}
			checkStartupUpdates(cmd, version, service.UpdateCheckService{Report: console}, os.Stderr)
			return nil
		},
	}
	root.PersistentFlags().Bool("verbose", false, "Enable debug logging (shortcut for --log-level debug)")
	root.PersistentFlags().String("log-level", "warn", "Log level: debug|info|warn|error")
	root.PersistentFlags().Bool(flagNoInteractive, false, "Fail if any value is missing instead of prompting")
	root.Flags().Bool(flagVersion, false, "Print the CLI version")

	for _, c := range subcommands {
		root.AddCommand(c)
	}

	var initInherited func(*cobra.Command)
	initInherited = func(c *cobra.Command) {
		_ = c.InheritedFlags()
		for _, child := range c.Commands() {
			initInherited(child)
		}
	}
	initInherited(root)

	return root
}

func configureRootLogger(cmd *cobra.Command) error {
	verbose, _ := cmd.Flags().GetBool("verbose")
	if verbose {
		logger.SetLevel(log.DebugLevel)
		return nil
	}
	raw, _ := cmd.Flags().GetString("log-level")
	lvl, err := logger.ParseLevel(raw)
	if err != nil {
		return err
	}
	logger.SetLevel(lvl)
	return nil
}

func runRoot(cmd *cobra.Command, _ []string) error {
	if v, _ := cmd.Flags().GetBool(flagVersion); v {
		console.Info("%s", version)
		return nil
	}
	return cmd.Help()
}
