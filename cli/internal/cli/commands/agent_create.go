package commands

import (
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

// flagNoUp opts out of the 'up' that otherwise closes an agent create.
const flagNoUp = "no-up"

func newAgentCreateCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create [flags]",
		Short: "Generate, build and start a devcontainer for the current directory",
		Long: `devcontainer-cli agent create — take the current directory from nothing to a
running devcontainer in one command: generate the Dockerfile, docker-compose.yml
and .env, build (or pull) the image, then start the stack.

It is the wizard's job done from flags. Where a bare 'devcontainer-cli' would
open the wizard and ask, this never prompts: modules, services and ports come
from the flags, files this CLI generated are overwritten (a hand-written
Dockerfile or compose file makes it fail instead), and the build runs without
asking. Re-run it with different flags to change an existing project.

Run 'agent cli-info' first for the module, service, profile and skill ids this
accepts.

The one thing it adds over generation is the start: the containers are running
when it returns, so 'agent exec' works immediately. Pass --no-up to stop after
the build (or pull).`,
		Example: `  # A Node project with a database
  devcontainer-cli agent create --modules nodejs,pnpm --services postgres

  # Pull a prebuilt image instead of building one
  devcontainer-cli agent create --mode profiles --profile nodejs

  # Combine a language profile with an add-on profile
  devcontainer-cli agent create --profile nodejs,my-tools --ports 3000:3000

  # Generate and build, but leave the stack down
  devcontainer-cli agent create --modules golang --no-up`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		PreRunE:      agentCreateDefaults,
		RunE:         runAgentCreate,
	}
	addAgentCreateFlags(cmd)
	cmd.Flags().Bool(flagNoUp, false, "Generate and build only; leave the containers stopped")
	return cmd
}

func addAgentCreateFlags(cmd *cobra.Command) {
	addConfigFlags(cmd)
}

// agentCreateDefaults applies what makes this "create" rather than "generate":
// no prompts, and the build runs unasked (see genFlags.unattendedBuild).
func agentCreateDefaults(cmd *cobra.Command, _ []string) error {
	return agentDefaults(cmd, map[string]string{
		flagNoInteractive: "true",
	})
}

func runAgentCreate(cmd *cobra.Command, args []string) error {
	if err := runGenerate(cmd, args); err != nil {
		return err
	}
	if noUp, _ := cmd.Flags().GetBool(flagNoUp); noUp {
		return nil
	}

	cwd, err := currentDir()
	if err != nil {
		return err
	}
	composeFile, err := resolveProjectComposeFile(cwd)
	if err != nil {
		return err
	}

	// The generate above built (or pulled) the image unasked, so this only has
	// to create and start the containers.
	if err := (service.LifecycleService{Report: console}).Up(composeFile, resolveWorkspace(cwd), false); err != nil {
		return err
	}
	console.Done()
	return nil
}
