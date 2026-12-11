package commands

import "github.com/spf13/cobra"

func newInitCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Create a devcontainer for the current project with the interactive wizard",
		Long: `devcontainer-cli workspace init — walk the interactive wizard to design the
devcontainer for the current directory: workspace name, build mode (and the
profile or image it needs), Dockerfile modules and compose services with their
options, network subnet, published ports, extra and shared volumes, agent
skills and the variables the chosen modules need.

Each step shows its section, its progress and a short help; esc goes back one
step (on an answer opened from the review, back to the review, undoing the
change). The wizard ends on a review of every answer: confirm to generate, pick
an answer to edit it, or cancel. Nothing is written until you confirm;
cancelling (or esc on the first step) exits without writing anything.

The wizard opens only for a new project (one with no devcontainer.config.json
yet) or with --force-prompt. --modules, --mode, or a --profile that lists
modules, skip it; --mode profiles without --profile still asks for the profile,
and an interactive custom-mode run still asks for agent skills unless --skills
or --profile is given. When the wizard opens anyway, --profile pre-fills it and
is applied again after the review: its modules, services, skills, ports,
volumes, shared volumes, env and image, and every other flag given alongside
the wizard, override or extend the matching answers. Use '--no-interactive' to
fail instead of prompting; it cannot be combined with --force-prompt. After the build or pull it asks whether to run
'docker compose up -d', and then which session to open: SSH (ephemeral, or
creating the key and registering the host), a shell, or none.

To detect the project stack and generate everything without questions, use
'workspace auto-init'.`,
		Example: `  # Open the wizard in the current directory
  devcontainer-cli workspace init

  # Skip the wizard: generate from explicit modules (still asks for skills)
  devcontainer-cli workspace init --modules nodejs,golang

  # Build the image right after generating
  devcontainer-cli workspace init --build`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE:         runGenerate,
	}

	addGenerateFlags(cmd)
	return cmd
}
