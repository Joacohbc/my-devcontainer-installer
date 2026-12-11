package commands

import (
	"fmt"
	"slices"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/cli/pick"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/sshdefaults"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

func newPortForwardCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "forward [port_mapping]",
		Short: "Forward host ports into a running container over SSH",
		Long: `devcontainer-cli access forward — open SSH tunnels between your machine and
a running container, in either direction. A listener binds 127.0.0.1 unless the
mapping names another address, so a tunnel is only exposed on another
interface when you ask for it. The session stays in the foreground; press
Ctrl+C to close the tunnels.

By default a tunnel goes here -> container: it listens on this machine and
reaches a port inside the container. Prefix a mapping with 'reverse:' (or pass
--reverse) to turn it around, so the container listens and reaches a service
running on this machine — a database, an API, another project's published port.
A reverse tunnel is bound by the container's SSH session, which runs as devuser,
so its container-side port must be 1024 or above.

By default it connects ephemerally, straight to the container with the shared
key, writing nothing under ~/.ssh/. --alias (or --ephemeral=false) tunnels
through a Host alias configured with 'access ssh --setup' instead.
A sibling compose service is reached through the devcontainer with the
LOCAL:HOST:CONTAINER form (e.g. 5432:postgres:5432), ephemerally. Only picking a
non-devcontainer container itself as the tunnel target needs a configured alias
to jump through (--alias or --ephemeral=false).

The port fields mean the same thing in both directions — the first is always
this machine's port, the last always the container's — so only the arrow flips:
  PORT                     127.0.0.1:PORT here -> container:PORT
  LOCAL:CONTAINER          127.0.0.1:LOCAL here -> container:CONTAINER
  LOCAL:HOST:CONTAINER     127.0.0.1:LOCAL here -> HOST:CONTAINER, HOST resolved
                           inside the container network (e.g. a compose service)
  reverse:PORT             127.0.0.1:PORT in the container -> this machine:PORT
  reverse:LOCAL:CONTAINER  127.0.0.1:CONTAINER in the container ->
                           this machine:LOCAL
  reverse:LOCAL:HOST:CONTAINER
                           127.0.0.1:CONTAINER in the container -> HOST:LOCAL,
                           HOST resolved from this machine (e.g. a LAN address)
  BIND:<any forward form>  the same tunnel, listening on BIND here instead of
                           127.0.0.1 (an IP of this machine, 0.0.0.0 for every
                           interface, [::] for IPv6) — like ssh -L BIND:...
                           Only a forward tunnel takes one: a reverse tunnel
                           listens inside the container, where its SSH server
                           confines it to the loopback, so 'reverse:' with a
                           bind address is rejected.

With no argument it opens the project's configured forward_ports (from a
profile or --forward-ports), if any. Otherwise it runs an interactive picker:
choose any running container, enter one or more ports, optionally repeat for
other containers, then all tunnels are opened in parallel after you confirm.
Under --no-interactive with no forward_ports configured, a mapping is required.`,
		Example: `  # Interactive multi-container picker
  devcontainer-cli access forward

  # 127.0.0.1:3000 -> container:3000
  devcontainer-cli access forward 3000

  # 127.0.0.1:8080 -> container:80
  devcontainer-cli access forward 8080:80

  # Reach the 'postgres' service inside the container network
  devcontainer-cli access forward 5432:postgres:5432
  devcontainer-cli access forward 5432 --service postgres

  # The other way round: container:5432 -> this machine's 5432
  devcontainer-cli access forward reverse:5432
  devcontainer-cli access forward 5432 --reverse

  # This machine's 5432, answering on container:15432
  devcontainer-cli access forward reverse:5432:15432

  # container:5432 -> a host on your LAN, as seen from this machine
  devcontainer-cli access forward reverse:5432:192.168.1.20:5432

  # Listen on this machine's 100.102.62.110 (e.g. its Tailscale IP) so other
  # machines on that network reach container:8000; 0.0.0.0 = every interface
  devcontainer-cli access forward 100.102.62.110:8000:8000

  # Pin the SSH alias to tunnel through
  devcontainer-cli access forward 3000 --alias my-custom-host`,
		Args:              cobra.MaximumNArgs(1),
		SilenceUsage:      true,
		ValidArgsFunction: completeForwardArgs,
		RunE:              runPortForward,
	}
	addForwardFlags(cmd)
	cmd.AddCommand(newPortForwardViaCommand())
	return cmd
}

func newPortForwardViaCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "via <host> <container> [port_mapping]",
		Short: "Forward ports to a container on a remote Docker host over SSH",
		Long: `devcontainer-cli access forward via — open an SSH tunnel to a container running
on a remote Docker host over SSH.

By default it runs in ephemeral mode (-J <host>), without modifying ~/.ssh/config.
Pass --ephemeral=false to reuse or auto-configure a persistent ProxyCommand Host
block in the CLI-managed ~/.ssh/devcontainer-cli.config.

If [port_mapping] is omitted in interactive mode, you are prompted for it.`,
		Example: `  # Ephemeral forward to container:3000 via remote Docker host
  devcontainer-cli access forward via me@docker-host dc-base 3000

  # Ephemeral forward with custom local:container port
  devcontainer-cli access forward via me@docker-host dc-base 8080:80

  # Persistent mode (reuses or configures a ProxyCommand block in ~/.ssh/devcontainer-cli.config)
  devcontainer-cli access forward via me@docker-host dc-base 3000 --ephemeral=false`,
		Args:              cobra.RangeArgs(2, 3),
		SilenceUsage:      true,
		ValidArgsFunction: completeForwardViaArgs,
		RunE:              runPortForwardVia,
	}
	addForwardViaFlags(cmd)
	return cmd
}

func addForwardViaFlags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.String("alias", "", "SSH config alias to use in persistent mode (--ephemeral=false)")
	f.BoolP("reverse", "r", false, "Reverse tunnel: container listens and dials this machine")
	f.Bool("ephemeral", true, "Connect directly via SSH (-J) without modifying ~/.ssh/config")
	f.StringP("key", "k", "", "Path to SSH private key for ephemeral or setup connections")
	f.StringP("user", "u", "", "Remote container SSH user")
	addYesFlag(cmd)
	addInteractiveFlag(cmd)
	_ = cmd.RegisterFlagCompletionFunc("alias", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return listSshHosts(), cobra.ShellCompDirectiveNoFileComp
	})
	registerViaUserCompletion(cmd)
}

// filterPortSuggestions filters port candidates against toComplete, preserving
// any leading "reverse:" or "r:" direction prefix typed by the user.
func filterPortSuggestions(ports []string, toComplete string) []string {
	prefix := ""
	for _, candidatePrefix := range service.ReversePrefixes {
		if len(toComplete) >= len(candidatePrefix) && strings.EqualFold(toComplete[:len(candidatePrefix)], candidatePrefix) {
			prefix = toComplete[:len(candidatePrefix)]
			break
		}
	}
	var suggestions []string
	for _, p := range ports {
		candidate := p
		if prefix != "" && !service.HasReversePrefix(p) {
			candidate = prefix + p
		}
		if strings.HasPrefix(candidate, toComplete) {
			suggestions = append(suggestions, candidate)
		}
	}
	return suggestions
}

func containerPortsFor(host, containerName string) []string {
	for _, c := range listAllContainersForCompletion(host) {
		if c.Name == containerName {
			return service.ExtractContainerPorts(c.Ports)
		}
	}
	return nil
}

// completeForwardViaArgs completes `<host>`, `<container>`, and `[port_mapping]`
// for `access forward via` and `agent forward via`.
func completeForwardViaArgs(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) < 2 {
		return completeViaArgs(cmd, args, toComplete)
	}
	if len(args) > 2 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return filterPortSuggestions(containerPortsFor(args[0], args[1]), toComplete), cobra.ShellCompDirectiveNoFileComp
}

// completeForwardArgs completes `[port_mapping]` for `access forward` and
// `agent forward` from the target container's exposed TCP ports and the current
// project's configured `forward_ports`.
func completeForwardArgs(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	containerName, err := resolveContainer(cmd)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	var ports []string
	seen := make(map[string]bool)
	addPort := func(p string) {
		p = strings.TrimSpace(p)
		if p != "" && !seen[p] {
			seen[p] = true
			ports = append(ports, p)
		}
	}

	for _, p := range containerPortsFor("", containerName) {
		addPort(p)
	}

	if cwd, cerr := currentDir(); cerr == nil {
		if cfg, lerr := domain.LoadConfig(cwd); lerr == nil && cfg != nil {
			for _, p := range cfg.ForwardPorts {
				addPort(p)
			}
		}
	}

	return filterPortSuggestions(ports, toComplete), cobra.ShellCompDirectiveNoFileComp
}

func ownSSHAlias(containerName string, aliases []string) string {
	candidate := pick.ContainerWorkspace(containerName)
	if candidate == "" {
		candidate = containerName
	}
	for _, a := range aliases {
		if a == candidate {
			return candidate
		}
	}
	return ""
}

func jumpHostAliases(containers []pick.Container, aliases []string) []string {
	var result []string
	seen := map[string]bool{}
	for _, c := range containers {
		if !c.Managed {
			continue
		}
		if a := ownSSHAlias(c.Name, aliases); a != "" && !seen[a] {
			seen[a] = true
			result = append(result, a)
		}
	}
	return result
}

// runningContainers filters a container list down to the running ones.
func runningContainers(containers []pick.Container) []pick.Container {
	var out []pick.Container
	for _, c := range containers {
		if c.State == "running" {
			out = append(out, c)
		}
	}
	return out
}

func resolveTarget(container pick.Container, aliases []string, containers []pick.Container, jumpHost *string, interactive bool) (alias, targetHost string, err error) {
	if container.Managed {
		if own := ownSSHAlias(container.Name, aliases); own != "" {
			return own, "localhost", nil
		}
	}
	if *jumpHost == "" {
		candidates := jumpHostAliases(containers, aliases)
		switch {
		case len(candidates) == 1:
			*jumpHost = candidates[0]
			console.Info("Using SSH jump host '%s'.", *jumpHost)
		case len(candidates) > 1:
			if !interactive {
				return "", "", fmt.Errorf("multiple SSH jump hosts available; specify --alias")
			}
			choices := make([]service.Option, len(candidates))
			for i, a := range candidates {
				choices[i] = service.Option{Value: a, Label: a, Description: fmt.Sprintf("Reach '%s' through the devcontainer behind 'ssh %s'.", container.Name, a)}
			}
			sel, serr := console.Select("Select the devcontainer SSH host to tunnel through:", choices, choices[0])
			if serr != nil {
				return "", "", serr
			}
			*jumpHost = sel.Value
		default:
			if !interactive {
				return "", "", fmt.Errorf("no devcontainer SSH alias found to tunnel through '%s'. Configure one with 'devcontainer-cli access ssh --setup --no-interactive -- true' or specify --alias <name>", container.Name)
			}
			in, ierr := console.AskDefault(fmt.Sprintf("No devcontainer SSH alias found to reach '%s'. Enter SSH alias to tunnel through:", container.Name), "", func(v string) error {
				if strings.TrimSpace(v) == "" {
					return fmt.Errorf("SSH alias cannot be empty")
				}
				return nil
			})
			if ierr != nil {
				return "", "", ierr
			}
			*jumpHost = in
		}
	}
	return *jumpHost, container.Name, nil
}

type forwardOptions struct {
	cmd         *cobra.Command
	ephemeral   bool
	alias       string
	serviceFlag string
	reverse     bool
	interactive bool
	user        string
	keyPath     string
}

func resolveForwardEphemeral(cmd *cobra.Command) (ephemeral bool, alias string, err error) {
	ephemeral, _ = cmd.Flags().GetBool("ephemeral")
	alias, _ = cmd.Flags().GetString("alias")
	if alias != "" {
		if cmd.Flags().Changed("ephemeral") && ephemeral {
			return false, "", fmt.Errorf("--alias cannot be used with --ephemeral=true: --alias selects a configured SSH host block")
		}
		ephemeral = false
	}
	return ephemeral, alias, nil
}

func buildTunnelsInteractive(opts forwardOptions) ([]service.Tunnel, error) {
	// You can only forward into a running container, so filter the unified list
	// down to running ones here.
	containers := runningContainers(pick.ListAll())
	if len(containers) == 0 {
		return nil, fmt.Errorf("no running containers found. Start one with 'devcontainer-cli workspace up', or create a project first with 'devcontainer-cli agent create'")
	}
	var aliases []string
	if !opts.ephemeral {
		aliases = knownSSHAliases()
	}
	var tunnels []service.Tunnel
	jumpHost := opts.alias
	pfSvc := service.PortForwardService{Report: console}

	for {
		container, err := pickContainer(containers, "Select a container to forward from:", pickContainerOptions{Interactive: opts.interactive})
		if err != nil {
			return nil, err
		}

		var alias string
		targetHost := "localhost"
		if !opts.ephemeral {
			var terr error
			alias, targetHost, terr = resolveTarget(container, aliases, containers, &jumpHost, opts.interactive)
			if terr != nil {
				return nil, terr
			}
		}

		portsStr, ierr := console.AskDefault(fmt.Sprintf("Ports to forward from '%s' (e.g. 3000, 8080:80, 100.64.0.1:8080:80, reverse:5432):", container.Name), "", func(v string) error {
			_, e := service.ParseTunnelSpecs(v, opts.reverse)
			return e
		})
		if ierr != nil {
			return nil, ierr
		}
		mappings, _ := service.ParseTunnelSpecs(portsStr, opts.reverse)
		for _, mapping := range mappings {
			// A reverse tunnel is opened by the SSH server, so it can only ever
			// listen inside the container the alias connects to. Reaching
			// another container through it as a jump host works one way only.
			if mapping.Reverse && targetHost != "localhost" {
				return nil, fmt.Errorf("cannot open a reverse tunnel into '%s': it is reached through the jump host '%s', and a reverse tunnel listens inside the container it connects to. Select a devcontainer with its own SSH alias instead", container.Name, alias)
			}
			tunnelTargetHost := targetHost
			if targetHost == "localhost" {
				tunnelTargetHost = mapping.TargetHost
			} else if mapping.TargetHost != "localhost" && mapping.TargetHost != targetHost {
				return nil, fmt.Errorf("conflicting target hosts: mapping specifies '%s' but selected container target is '%s'", mapping.TargetHost, targetHost)
			}
			tunnel := service.Tunnel{
				BindAddress:    mapping.BindAddress,
				LocalPort:      mapping.LocalPort,
				ContainerPort:  mapping.ContainerPort,
				Reverse:        mapping.Reverse,
				TargetHost:     tunnelTargetHost,
				Alias:          alias,
				ContainerName:  container.Name,
				IsDevcontainer: container.Managed,
			}
			if opts.ephemeral {
				built, berr := pfSvc.BuildEphemeralTunnel(tunnel, opts.user, opts.keyPath)
				if berr != nil {
					return nil, berr
				}
				tunnel = built
			}
			tunnels = append(tunnels, tunnel)
		}

		more, merr := console.ConfirmDefault("Add ports from another container?", false)
		if merr != nil {
			return nil, merr
		}
		if !more {
			break
		}
	}
	return tunnels, nil
}

func printTunnelPlan(tunnels []service.Tunnel) {
	console.Info("\nPort forwarding plan:")
	for _, t := range tunnels {
		tag := "              "
		if t.IsDevcontainer {
			tag = console.SuccessS("(devcontainer)")
		}
		via := console.Subtle(fmt.Sprintf("(via %s)", t.Alias))
		if t.Ephemeral {
			via = console.Subtle("(ephemeral)")
		}
		// The listening side is highlighted and always written first, so a
		// reverse tunnel reads as what it is: the container listening.
		if t.Reverse {
			console.Info("  %s  %s  %s → %s:%d  %s",
				t.ContainerName, tag,
				console.WarnS("container 127.0.0.1:%d", t.ContainerPort),
				t.TargetHost, t.LocalPort,
				via)
			continue
		}
		console.Info("  %s  %s  %s → %s:%d  %s",
			t.ContainerName, tag,
			console.WarnS("%s:%d", t.ListenAddress(), t.LocalPort),
			t.TargetHost, t.ContainerPort,
			via)
	}
	warnPrivilegedReversePorts(tunnels)
	warnExposedTunnels(tunnels)
	console.NewLine()
}

// warnExposedTunnels says out loud that a tunnel listens beyond the loopback:
// anything that can reach that address reaches the container port, with no
// authentication of its own in between.
func warnExposedTunnels(tunnels []service.Tunnel) {
	for _, t := range tunnels {
		if t.Exposed() {
			console.Warn("Port %d listens on %s, not only on 127.0.0.1: anything that can reach that address reaches the container's port %d.",
				t.LocalPort, t.ListenAddress(), t.ContainerPort)
		}
	}
}

// privilegedPort is the first port a non-root user may bind.
const privilegedPort = 1024

// needsPrivilegedBind reports whether the tunnel asks the container's SSH
// session to bind a port only root may take.
func needsPrivilegedBind(t service.Tunnel) bool {
	return t.Reverse && t.ContainerPort < privilegedPort
}

// warnPrivilegedReversePorts flags the one failure ssh reports in terms of
// nothing the user typed ("remote port forwarding failed for listen port 80"):
// the container side of a reverse tunnel is bound by the SSH session, which
// runs as devuser and cannot take a privileged port. It stays a warning rather
// than a rejection because the session's user is configurable.
func warnPrivilegedReversePorts(tunnels []service.Tunnel) {
	for _, t := range tunnels {
		if needsPrivilegedBind(t) {
			console.Warn("Container port %d is privileged: the SSH session binds it as '%s', so this tunnel will be refused unless that user may bind ports below %d. Map it to a higher container port instead (e.g. reverse:%d:%d).",
				t.ContainerPort, sshdefaults.User, privilegedPort, t.LocalPort, t.ContainerPort+8000)
		}
	}
}

func runPortForward(cmd *cobra.Command, args []string) error {
	ephemeral, alias, err := resolveForwardEphemeral(cmd)
	if err != nil {
		return err
	}
	serviceFlag, _ := cmd.Flags().GetString("service")
	reverse, _ := cmd.Flags().GetBool("reverse")
	keyPath, _ := cmd.Flags().GetString("key")
	user, _ := cmd.Flags().GetString("user")
	opts := forwardOptions{
		cmd:         cmd,
		ephemeral:   ephemeral,
		alias:       alias,
		serviceFlag: serviceFlag,
		reverse:     reverse,
		interactive: interactiveFlag(cmd),
		user:        user,
		keyPath:     keyPath,
	}

	var portMapping string
	if len(args) == 1 {
		portMapping = args[0]
	}

	// With no argument, a project that configured its tunnels (from a profile or
	// --forward-ports) gets those instead of the picker: that is what makes them
	// automatic. Passing a mapping still overrides them.
	if portMapping == "" {
		opened, err := forwardConfiguredPorts(opts)
		if err != nil {
			return err
		}
		if opened {
			return nil
		}
		if !opts.interactive {
			return fmt.Errorf("port mapping is required in non-interactive mode")
		}
		return openInteractiveTunnels(opts)
	}

	return openSingleTunnel(opts, portMapping)
}

func openInteractiveTunnels(opts forwardOptions) error {
	tunnels, err := buildTunnelsInteractive(opts)
	if err != nil {
		return err
	}
	printTunnelPlan(tunnels)
	ok, cerr := console.ConfirmDefault(fmt.Sprintf("Open %d tunnel(s) now?", len(tunnels)), true)
	if cerr != nil {
		return cerr
	}
	if !ok {
		console.Warn("Aborted. No tunnels were opened.")
		return nil
	}
	console.Success("Press Ctrl+C to terminate the port forwarding session.\n")
	return service.PortForwardService{Report: console}.OpenTunnels(tunnels)
}

func openSingleTunnel(opts forwardOptions, portMapping string) error {
	mapping, err := service.ParseTunnelSpec(portMapping, opts.serviceFlag, opts.reverse)
	if err != nil {
		return err
	}

	pfSvc := service.PortForwardService{Report: console}
	var tunnel service.Tunnel
	if opts.ephemeral {
		containerName, cerr := resolveContainer(opts.cmd)
		if cerr != nil {
			return cerr
		}
		tunnel, err = pfSvc.BuildEphemeralTunnel(service.Tunnel{
			BindAddress:   mapping.BindAddress,
			LocalPort:     mapping.LocalPort,
			ContainerPort: mapping.ContainerPort,
			Reverse:       mapping.Reverse,
			TargetHost:    mapping.TargetHost,
			ContainerName: containerName,
		}, opts.user, opts.keyPath)
		if err != nil {
			return err
		}
	} else {
		alias, containerName, terr := resolveTunnelTarget(opts.alias, mapping.TargetHost, opts.interactive)
		if terr != nil {
			return terr
		}
		tunnel = service.Tunnel{
			BindAddress:    mapping.BindAddress,
			LocalPort:      mapping.LocalPort,
			ContainerPort:  mapping.ContainerPort,
			Reverse:        mapping.Reverse,
			TargetHost:     mapping.TargetHost,
			Alias:          alias,
			ContainerName:  containerName,
			IsDevcontainer: true,
		}
	}

	printTunnelPlan([]service.Tunnel{tunnel})
	console.Success("Press Ctrl+C to terminate the port forwarding session.\n")
	return pfSvc.OpenTunnels([]service.Tunnel{tunnel})
}

func runPortForwardVia(cmd *cobra.Command, args []string) error {
	viaHost := args[0]
	containerName := args[1]
	var portMapping string
	if len(args) == 3 {
		portMapping = args[2]
	}

	ephemeral, _ := cmd.Flags().GetBool("ephemeral")
	alias, _ := cmd.Flags().GetString("alias")
	reverse, _ := cmd.Flags().GetBool("reverse")
	interactive := interactiveFlag(cmd)

	if portMapping == "" {
		if !interactive {
			return fmt.Errorf("port mapping is required in non-interactive mode (e.g. 'devcontainer-cli access forward via <host> <container> <port_mapping>')")
		}
		var err error
		portMapping, err = console.AskDefault("Port mapping (e.g. 3000, 8080:80, reverse:5432):", "", func(v string) error {
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("port mapping is required")
			}
			_, perr := service.ParseTunnelSpec(v, "", reverse)
			return perr
		})
		if err != nil {
			return err
		}
	}

	mapping, err := service.ParseTunnelSpec(portMapping, "", reverse)
	if err != nil {
		return err
	}

	if ephemeral {
		keyPath, _ := cmd.Flags().GetString("key")
		user, _ := cmd.Flags().GetString("user")
		svc := service.PortForwardService{Report: console}
		tunnel, err := svc.BuildEphemeralTunnelVia(service.Tunnel{
			BindAddress:   mapping.BindAddress,
			LocalPort:     mapping.LocalPort,
			ContainerPort: mapping.ContainerPort,
			Reverse:       mapping.Reverse,
			TargetHost:    mapping.TargetHost,
			ContainerName: containerName,
		}, user, keyPath, viaHost)
		if err != nil {
			return err
		}
		printTunnelPlan([]service.Tunnel{tunnel})
		console.Success("Press Ctrl+C to terminate the port forwarding session.\n")
		return svc.OpenTunnels([]service.Tunnel{tunnel})
	}

	if alias == "" {
		alias, err = runSshSetupWithTarget(cmd, viaHost, containerName)
		if err != nil {
			return err
		}
	}

	tunnel := service.Tunnel{
		BindAddress:    mapping.BindAddress,
		LocalPort:      mapping.LocalPort,
		ContainerPort:  mapping.ContainerPort,
		Reverse:        mapping.Reverse,
		TargetHost:     mapping.TargetHost,
		Alias:          alias,
		ContainerName:  containerName,
		IsDevcontainer: true,
	}
	printTunnelPlan([]service.Tunnel{tunnel})
	console.Success("Press Ctrl+C to terminate the port forwarding session.\n")
	return service.PortForwardService{Report: console}.OpenTunnels([]service.Tunnel{tunnel})
}

// forwardConfiguredPorts opens the tunnels the current project declared, and
// reports whether it opened any. A directory that is not a generated project,
// or one that declared none, falls through to the usual paths.
func forwardConfiguredPorts(opts forwardOptions) (bool, error) {
	cwd, err := currentDir()
	if err != nil {
		return false, nil
	}
	config, err := domain.LoadConfig(cwd)
	if err != nil || config == nil || len(config.ForwardPorts) == 0 {
		return false, nil
	}

	mappings := make([]service.TunnelSpec, 0, len(config.ForwardPorts))
	for _, spec := range config.ForwardPorts {
		mapping, perr := service.ParseTunnelSpec(spec, opts.serviceFlag, opts.reverse)
		if perr != nil {
			return false, fmt.Errorf("configured forward port %q: %w", spec, perr)
		}
		mappings = append(mappings, mapping)
	}

	pfSvc := service.PortForwardService{Report: console}
	tunnels := make([]service.Tunnel, 0, len(mappings))
	if opts.ephemeral {
		containerName, cerr := resolveContainer(opts.cmd)
		if cerr != nil {
			return false, cerr
		}
		for _, mapping := range mappings {
			built, berr := pfSvc.BuildEphemeralTunnel(service.Tunnel{
				BindAddress:   mapping.BindAddress,
				LocalPort:     mapping.LocalPort,
				ContainerPort: mapping.ContainerPort,
				Reverse:       mapping.Reverse,
				TargetHost:    mapping.TargetHost,
				ContainerName: containerName,
			}, opts.user, opts.keyPath)
			if berr != nil {
				return false, berr
			}
			tunnels = append(tunnels, built)
		}
	} else {
		alias, containerName, terr := resolveTunnelTarget(opts.alias, mappings[0].TargetHost, opts.interactive)
		if terr != nil {
			return false, terr
		}
		for _, mapping := range mappings {
			tunnels = append(tunnels, service.Tunnel{
				BindAddress:    mapping.BindAddress,
				LocalPort:      mapping.LocalPort,
				ContainerPort:  mapping.ContainerPort,
				Reverse:        mapping.Reverse,
				TargetHost:     mapping.TargetHost,
				Alias:          alias,
				ContainerName:  containerName,
				IsDevcontainer: true,
			})
		}
	}

	console.Info("Forwarding this project's configured ports: %s", strings.Join(config.ForwardPorts, ", "))
	printTunnelPlan(tunnels)
	console.Success("Press Ctrl+C to terminate the port forwarding session.\n")
	return true, pfSvc.OpenTunnels(tunnels)
}

// resolveTunnelTarget settles which container to tunnel into and which SSH alias
// to reach it through. With an explicit --alias both are already known; without
// one it picks a managed container and then matches it to an alias, asking when
// the match is ambiguous.
func resolveTunnelTarget(alias, fallbackContainer string, interactive bool) (string, string, error) {
	if alias != "" {
		return alias, alias, nil
	}

	container, err := pickManagedContainer("Select devcontainer to forward into:", pickContainerOptions{Interactive: interactive})
	if err != nil {
		return "", "", err
	}
	containerName := container.Name
	candidate := pick.ContainerWorkspace(container.Name)
	if candidate == "" {
		candidate = container.Name
	}

	aliases := knownSSHAliases()
	switch {
	case slices.Contains(aliases, candidate):
		return candidate, containerName, nil
	case len(aliases) == 0:
		if !interactive {
			return "", "", fmt.Errorf("no SSH aliases found in config. Configure one with 'devcontainer-cli access ssh --setup --no-interactive -- true' or specify --alias <name>")
		}
		entered, aerr := console.AskDefault(fmt.Sprintf("No SSH alias found for '%s'. Enter alias manually:", container.Name), candidate, func(v string) error {
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("SSH alias cannot be empty")
			}
			return nil
		})
		if aerr != nil {
			return "", "", aerr
		}
		return entered, containerName, nil
	case len(aliases) == 1:
		console.Info("Using SSH alias '%s'.", aliases[0])
		return aliases[0], containerName, nil
	default:
		if !interactive {
			return "", "", fmt.Errorf("SSH alias '%s' not found in any SSH config. Specify --alias <name>", candidate)
		}
		choices := make([]service.Option, len(aliases))
		for i, a := range aliases {
			choices[i] = service.Option{Value: a, Label: a, Description: fmt.Sprintf("Forward the ports over 'ssh %s'.", a)}
		}
		chosen, serr := console.Select(fmt.Sprintf("Select SSH alias for container '%s':", container.Name), choices, choices[0])
		if serr != nil {
			return "", "", serr
		}
		return chosen.Value, containerName, nil
	}
}

// knownSSHAliases lists the Host aliases of both the CLI-managed SSH config
// and the user's ~/.ssh/config, where the managed blocks are not.
func knownSSHAliases() []string {
	return service.SshService{Report: console}.ConfigHostAliasesFromDisk()
}
