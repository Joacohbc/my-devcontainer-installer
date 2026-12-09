package commands

import (
	"fmt"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/sshdefaults"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

func init() { register(newAgentCommand()) }

func newAgentCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "Drive the CLI from an AI agent with a small, non-interactive command set",
		Long: `devcontainer-cli agent — the agent-facing face of this CLI: a handful of
high-level commands that never open a wizard and never wait for an answer.

Every subcommand here is a thinner, safer spelling of a command you can also
run by hand. The difference is the defaults: prompts are off, so a missing
value is an error instead of a question, and no invocation can leave an
unattended session hanging on a TUI. Destructive work still needs --yes.

Start with 'agent cli-info', which prints the live catalogue — modules,
services, profiles, skills, how to add your own scripts — so a create command
can be composed without guessing at ids.

The human commands stay available and are the escape hatch: 'compose' for any
compose verb, 'access ssh via' for another Docker host, 'container run' for a throwaway
container, 'config' for global settings.`,
		Example: `  # Read the catalogue, then create an environment from it
  devcontainer-cli agent cli-info --json
  devcontainer-cli agent create --modules nodejs,pnpm --services postgres

  # Work inside it
  devcontainer-cli agent exec -- go test ./...
  devcontainer-cli inspect ls /home/devuser --json

  # Tear it down
  devcontainer-cli agent destroy --yes`,
		SilenceUsage: true,
	}

	cmd.AddCommand(
		newAgentCLIInfoCommand(),
		newAgentCreateCommand(),
		newAgentRunCommand(),
		newAgentSshCommand(),
		newAgentExecCommand(),
		newAgentForwardCommand(),
		newAgentDestroyCommand(),
	)
	return cmd
}

// agentDefaults flips the flags the agent facade defaults differently from the
// human command, leaving anything the caller passed explicitly alone — so
// '--no-interactive=false' still opts back into prompting.
func agentDefaults(cmd *cobra.Command, values map[string]string) error {
	_ = cmd.InheritedFlags()
	for name, value := range values {
		if cmd.Flags().Changed(name) {
			continue
		}
		if err := cmd.Flags().Set(name, value); err != nil {
			return fmt.Errorf("could not apply the agent default for --%s: %w", name, err)
		}
	}
	return nil
}

// agentNonInteractive is the PreRunE shared by the subcommands whose only
// agent-facing change is that they never prompt.
func agentNonInteractive(cmd *cobra.Command, _ []string) error {
	return agentDefaults(cmd, map[string]string{flagNoInteractive: "true"})
}

func newAgentSshCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ssh [flags] [-- command args...]",
		Short: "Open an SSH session into the project's devcontainer",
		Long: `devcontainer-cli agent ssh — connect to the project's devcontainer over
SSH.

Same as 'access ssh', with prompting off and ephemeral mode on by default (bypassing
~/.ssh/config Host block modifications). Give it a command after '--': without
one it opens an interactive session that never returns, which is of no use to
an agent — 'agent exec' is the better tool for running a command anyway, and
this one is for when the task genuinely needs the SSH path (agent forwarding,
a real tty, a tool that shells out to ssh).`,
		Example: `  # Run a command over SSH
  devcontainer-cli agent ssh -- go version

  # Reach the container on another Docker host
  devcontainer-cli agent ssh via me@docker-host mycontainer -- uname -a`,
		SilenceUsage: true,
		PreRunE:      agentSshDefaults,
		RunE:         runSsh,
	}
	addAgentSshFlags(cmd)
	cmd.AddCommand(newAgentSshViaCommand())
	return cmd
}

func newAgentSshViaCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "via <host> <container> [-- command args...]",
		Short: "Open an SSH session into a container on a remote Docker host",
		Long: `devcontainer-cli agent ssh via — connect to a container on a remote Docker host
over SSH with prompting off and ephemeral mode on by default.`,
		Example: `  # Run a command over SSH on a remote Docker host
  devcontainer-cli agent ssh via me@docker-host mycontainer -- uname -a`,
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completeViaArgs,
		SilenceUsage:      true,
		PreRunE:           agentSshDefaults,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSshWithTarget(cmd, args[0], args[1], true, args[2:])
		},
	}
	addAgentSshSessionFlags(cmd)
	return cmd
}

func agentSshDefaults(cmd *cobra.Command, _ []string) error {
	return agentDefaults(cmd, map[string]string{
		flagNoInteractive: "true",
		"ephemeral":       "true",
	})
}

func addAgentSshSessionFlags(cmd *cobra.Command) {
	addInteractiveFlag(cmd)
	cmd.Flags().Bool("ephemeral", true, "Connect directly via SSH without modifying ~/.ssh/config or relying on existing Host blocks (--ephemeral=false opts into ~/.ssh/devcontainer-cli.config)")
	cmd.Flags().String("key", "", "Private key path (default: the shared managed key under the CLI config dir)")
	cmd.Flags().String("user", sshdefaults.User, "SSH user inside the container")
	_ = cmd.MarkFlagFilename("key")
	registerViaUserCompletion(cmd)
}

func addAgentSshFlags(cmd *cobra.Command) {
	addContainerFlag(cmd)
	addAgentSshSessionFlags(cmd)
}

func newAgentExecCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "exec [flags] -- command args...",
		Short: "Run a command inside the devcontainer",
		Long: `devcontainer-cli agent exec — run a one-off command in the running
devcontainer and propagate its exit code. This is the normal way to do work
inside a container.

Same as 'access shell --', with two differences. A command is required: 'access shell' with no
command opens a login shell, which for an unattended agent is a hang rather than
a session. And it runs as devuser, who owns the workspace files — 'access shell' with a
command runs as root, which silently leaves root-owned files behind in the bind
mount, on the real project directory.

That default is for the project's own devcontainer. Another container in the
stack (a database) has no devuser, so those need an explicit --user.

Against the project's devcontainer the command runs in the workspace mount
(-w is on by default), which is what a build or a test almost always means;
pass --workdir=false to land in the container default ('/') instead. With
-c/--container it is off, because only the devcontainer has that directory.

The command is exec'd directly, NOT through a shell. Wrap it in a login bash —
'agent exec -- bash -lc "pnpm install | tee log"' — whenever it needs pipes,
'&&', globs, or the container's pip/npm indirections. Finding a binary is not one
of those reasons: the image declares its toolchain PATH, so
'agent exec -- uv pip install x' works as it stands. Neither is changing
directory into the project.

Shell operators after '--' are parsed by the host shell first. Unquoted >, >>,
|, && and ; are intercepted before the command reaches the container. Wrap
shell syntax meant for the container in sh -c "..." or bash -lc "...".`,
		Example: `  # A plain command, as devuser, in the project
  devcontainer-cli agent exec -- go test ./...

  # Shell syntax still needs a login bash; the workspace is already the cwd
  devcontainer-cli agent exec -- bash -lc 'pnpm install && pnpm build'

  # In-container redirection/chaining must be wrapped in a shell
  devcontainer-cli agent exec -- sh -c 'echo "hello" >> /home/devuser/file.txt'

  # Host-side redirection writes to a local file
  devcontainer-cli agent exec -T -- cat /etc/os-release > local.txt

  # Something that genuinely needs root
  devcontainer-cli agent exec --user root -- apt-get install -y tree

  # A database container has no devuser (and no workspace): name the user it has
  devcontainer-cli agent exec -c myapp-postgres --user postgres -T -- pg_dump devdb > dump.sql`,
		Args:         agentExecArgs,
		SilenceUsage: true,
		PreRunE:      agentExecProjectDefaults,
		RunE:         runShell,
	}
	addAgentExecFlags(cmd)
	cmd.Flags().Lookup("workdir").Usage = "Run in the project's workspace mount; on by default against the project's devcontainer, off with -c/--container (which has no such directory). --workdir=false runs in the container default"
	cmd.AddCommand(newAgentExecViaCommand())
	return cmd
}

func newAgentExecViaCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "via <host> <container> -- command args...",
		Short: "Run a command inside a container on a remote Docker host",
		Long: `devcontainer-cli agent exec via — run a one-off command in a container on a
remote Docker host reached through an existing SSH connection to <host>.

As with 'agent exec', unquoted shell operators after '--' (>, >>, |, &&, ;) are
consumed by the host shell first. Wrap shell syntax intended for the container
in sh -c "..." or bash -lc "...".`,
		Example: `  # Run a command on a remote Docker host
  devcontainer-cli agent exec via me@docker-host mycontainer -- uname -a

  # In-container redirection/chaining on the remote container
  devcontainer-cli agent exec via me@docker-host mycontainer -- sh -c 'echo "hello" >> /home/devuser/file.txt'

  # Host-side redirection writes to a local file
  devcontainer-cli agent exec via me@docker-host mycontainer -T -- cat /etc/os-release > local.txt`,
		Args:              agentExecViaArgs,
		ValidArgsFunction: completeViaArgs,
		SilenceUsage:      true,
		PreRunE:           agentExecDefaults,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runShellWithTarget(cmd, args[0], args[1], args[2:])
		},
	}
	addAgentExecSessionFlags(cmd)
	return cmd
}

// agentExecDefaults runs the command as devuser unless the caller named another
// user, and enforces non-interactive mode.
func agentExecDefaults(cmd *cobra.Command, _ []string) error {
	return agentDefaults(cmd, map[string]string{
		"user":            sshdefaults.User,
		flagNoInteractive: "true",
	})
}

// agentExecProjectDefaults adds the workspace default to agentExecDefaults for
// 'agent exec' against the project's devcontainer: a build or a test almost
// always means the project directory. Another container (-c) has no such
// directory, so there it stays off.
func agentExecProjectDefaults(cmd *cobra.Command, args []string) error {
	if err := agentExecDefaults(cmd, args); err != nil {
		return err
	}
	if container, _ := cmd.Flags().GetString("container"); container != "" {
		return nil
	}
	return agentDefaults(cmd, map[string]string{"workdir": "true"})
}

func addAgentExecSessionFlags(cmd *cobra.Command) {
	cmd.Flags().String("user", "", "User to run the command as; always honoured, but only an interactive shell defaults it to devuser")
	cmd.Flags().BoolP("no-tty", "T", false, "Disable pseudo-TTY allocation (use when piping output to a file, e.g. a DB dump); implied when stdin is not a terminal")
	cmd.Flags().BoolP("workdir", "w", false, "Run in the project's workspace mount instead of the container default; only the devcontainer has that directory, so a database container needs it left off")
	addInteractiveFlag(cmd)
	registerViaUserCompletion(cmd)
}

func addAgentExecFlags(cmd *cobra.Command) {
	addAgentExecSessionFlags(cmd)
	addContainerFlag(cmd)
}

func agentExecViaArgs(_ *cobra.Command, args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("agent exec via requires <host> <container> -- command args...")
	}
	if len(args) < 3 {
		return fmt.Errorf("agent exec via requires a command, e.g. 'agent exec via me@host mycontainer -- go test ./...'")
	}
	return nil
}

// agentExecArgs requires the command 'shell' treats as optional.
func agentExecArgs(_ *cobra.Command, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("agent exec requires a command, e.g. 'agent exec -- go test ./...'; " +
			"use 'access shell' if you really want an interactive login shell")
	}
	return nil
}

func newAgentForwardCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "forward [port_mapping]",
		Short: "Forward a port between this machine and the running container over SSH",
		Long: `devcontainer-cli agent forward — open an SSH tunnel between 127.0.0.1 here and
a port inside the running container, in either direction. A mapping that starts
with an IP of this machine ('0.0.0.0:8000:8000') listens there instead of on
127.0.0.1, so other machines can reach the tunnel.

Same as 'access forward', with prompting off and ephemeral mode on by default,
so the port mapping is given as an argument and connects directly via SSH.

By default the tunnel listens here and reaches into the container. Prefix the
mapping with 'reverse:' (or pass --reverse) to turn it around, so a service
running on this machine becomes reachable inside the container. A reverse
tunnel takes no bind address: it listens inside the container, where its SSH
server keeps it on the loopback.

It stays in the FOREGROUND until interrupted: run it in the background if you
need to keep working. A port that should always be reachable belongs in the
project instead — regenerate with 'agent create --ports <spec>'.`,
		Example: `  # 127.0.0.1:3000 -> container:3000
  devcontainer-cli agent forward 3000

  # 127.0.0.1:8080 -> container:80
  devcontainer-cli agent forward 8080:80

  # Reach a sibling compose service through the container
  devcontainer-cli agent forward 5432:postgres:5432

  # 100.102.62.110:8000 (an IP of this machine) -> container:8000
  devcontainer-cli agent forward 100.102.62.110:8000:8000

  # Every interface of this machine -> container:8000
  devcontainer-cli agent forward 0.0.0.0:8000:8000

  # container:5432 -> this machine's 5432 (a database running on the host)
  devcontainer-cli agent forward reverse:5432`,
		Args:              cobra.MaximumNArgs(1),
		SilenceUsage:      true,
		ValidArgsFunction: completeForwardArgs,
		PreRunE:           agentForwardDefaults,
		RunE:              runPortForward,
	}
	addForwardFlags(cmd)
	cmd.AddCommand(newAgentForwardViaCommand())
	return cmd
}

func newAgentForwardViaCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "via <host> <container> <port_mapping>",
		Short: "Forward ports to a container on a remote Docker host over SSH",
		Long: `devcontainer-cli agent forward via — open an SSH tunnel to a container running
on a remote Docker host over SSH.

Non-interactive and ephemeral (-J <host>) by default; pass --ephemeral=false
to reuse or configure a persistent ProxyCommand Host block in ~/.ssh/config.`,
		Example: `  # Ephemeral forward to container:3000 via remote Docker host
  devcontainer-cli agent forward via me@docker-host dc-base 3000

  # Ephemeral forward with custom local:container port
  devcontainer-cli agent forward via me@docker-host dc-base 8080:80`,
		Args:              cobra.ExactArgs(3),
		SilenceUsage:      true,
		ValidArgsFunction: completeForwardViaArgs,
		PreRunE:           agentForwardDefaults,
		RunE:              runPortForwardVia,
	}
	addForwardViaFlags(cmd)
	return cmd
}

func agentForwardDefaults(cmd *cobra.Command, _ []string) error {
	defaults := map[string]string{
		flagNoInteractive: "true",
		"ephemeral":       "true",
	}
	if cmd.Flags().Lookup("yes") != nil {
		defaults["yes"] = "true"
	}
	return agentDefaults(cmd, defaults)
}

func newAgentRunCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Spin up an ephemeral container from a prebuilt or named image (no project files)",
		Long: `devcontainer-cli agent run — start a one-off devcontainer from a prebuilt remote
image or one of your image definitions, without generating project files.
Prompting is disabled by default: every value must come from flags (--profile
or --image is required, --name falls back to dc-<profile> or dc-<image>).

--image names an image definition ('image list'): a build definition must be
built first with 'devcontainer-cli image build <name>', a remote one is pulled
and verified. --profile and --image are mutually exclusive, and --registry only
applies to --profile.`,
		Example: `  # Run a throwaway Python container
  devcontainer-cli agent run --profile python --name my-task

  # Expose ports on the LAN
  devcontainer-cli agent run --profile nodejs --ports 8080:80 --expose-all

  # Run one of your image definitions
  devcontainer-cli agent run --image android --name android-task`,
		SilenceUsage: true,
		PreRunE:      agentNonInteractive,
		RunE:         runQuickRun,
	}
	cmd.Flags().String("profile", "", "Single [remote]-tagged profile id to run as a prebuilt image, e.g. base, nodejs, python (it or --image is required); see 'profile list'")
	cmd.Flags().String("name", "", "Container name (default: dc-<profile> or dc-<image>); if it belongs to a quick-run container started from the same source it is reused/restarted, but a name already used by any other container is rejected")
	cmd.Flags().StringSlice("volumes", nil, "Volume mounts (e.g. myvol:/workspace); repeatable or comma-separated")
	cmd.Flags().StringSlice("ports", nil, "Port mappings (e.g. 2222:22); bound to 127.0.0.1 unless --expose-all; repeatable or comma-separated")
	cmd.Flags().Bool("expose-all", false, "Publish ports on all interfaces (0.0.0.0) instead of binding to 127.0.0.1")
	addSharedVolumesFlag(cmd)
	cmd.Flags().String("registry", "", "Registry prefix override for --profile")
	addInteractiveFlag(cmd)
	addRunImageFlag(cmd)

	_ = cmd.RegisterFlagCompletionFunc("profile", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return profileIDs(true), cobra.ShellCompDirectiveNoFileComp
	})

	return cmd
}

func newAgentDestroyCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "destroy",
		Short: "Destroy the current project and remove what it left behind",
		Long: `devcontainer-cli agent destroy — tear down the project in the current directory
and remove the resources it owns. This cannot be undone.

It brings the stack down with its volumes (all data in them is deleted),
deletes the generated .dc_<workspace>/ directory and devcontainer.config.json,
prunes the project's managed SSH host block and pinned host keys, and removes
the image built for it. An image pulled from a registry is left alone: other
projects on the same profile share it.

Pass -c, --container to instead tear down a standalone or temporal container that
isn't part of a workspace project.

Nothing outside this project is touched. Sweeping every managed resource on
the machine is a human decision: 'config clean all' does it, with its own
confirmations.

Because it is irreversible it requires --yes. Preview with --dry-run first.`,
		Example: `  # See what would go
  devcontainer-cli agent destroy --dry-run

  # Tear down this project
  devcontainer-cli agent destroy --yes

  # Tear down a single container
  devcontainer-cli agent destroy --container dc-python --yes`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		PreRunE:      agentNonInteractive,
		RunE:         runAgentDestroy,
	}
	addYesFlag(cmd)
	addInteractiveFlag(cmd)
	addContainerFlag(cmd)
	cmd.Flags().Bool("dry-run", false, "Report what would be removed without removing anything")
	return cmd
}

func runAgentDestroy(cmd *cobra.Command, _ []string) error {
	if cmd.Flags().Changed("container") {
		container, _ := cmd.Flags().GetString("container")
		if dryRun, _ := cmd.Flags().GetBool("dry-run"); dryRun {
			return service.AgentService{Report: console}.PreviewContainerDestroy(container)
		}
		return runDestroyContainer(cmd, console, container)
	}

	cwd, err := currentDir()
	if err != nil {
		return err
	}
	target, cfg := destroyTargetFor(cwd)

	image := ""
	if cfg != nil {
		image = cfg.Image
	}

	dryRun, _ := cmd.Flags().GetBool("dry-run")

	svc := service.AgentService{Report: console, Prompt: console}
	return svc.Clean(target, image, service.AgentCleanOptions{
		DryRun:      dryRun,
		Yes:         yesFlag(cmd),
		Interactive: interactiveFlag(cmd),
	})
}
