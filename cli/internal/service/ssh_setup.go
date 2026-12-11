package service

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/sshdefaults"
)

// SshSetupUI is what the SSH setup flow needs from the terminal: the Reporter,
// raw printing for config blocks and the export snippet (which must stay
// copy-pasteable), and prompts with a default answer.
type SshSetupUI interface {
	Reporter
	Print(s string)
	Ok(s string)
	Log(s string)
	Select(prompt string, choices []Option, initial Option) (Option, error)
	ConfirmDefault(prompt string, initial bool) (bool, error)
	AskDefault(prompt string, initial string, validate func(string) error) (string, error)
}

// AliasPrompter is the subset of SshSetupUI used to resolve an existing-alias
// conflict, carved out so tests can script the decision.
type AliasPrompter interface {
	Select(prompt string, choices []Option, initial Option) (Option, error)
	AskDefault(prompt string, initial string, validate func(string) error) (string, error)
}

// SshSetupRequest is the resolved input of the SSH setup flow ('access ssh
// --setup', '--setup-external', the 'via' variants and the automatic bootstrap
// 'access ssh' runs when no managed alias exists yet). The command layer fills
// it from flags; PickContainer is how it asks the user for a managed container
// when the directory has no project compose file.
type SshSetupRequest struct {
	Cwd               string
	Remote            string
	Via               string
	Alias             string
	Key               string
	KnownHosts        string
	AssumeYes         bool
	Interactive       bool
	Container         string
	ContainerExplicit bool
	Service           string
	ComposeFile       string
	User              string
	PickContainer     func() (string, error)
}

// NoWorkspace is the placeholder logged in place of a workspace name when SSH
// targets a loose container.
const NoWorkspace = "(none)"

const containerStartTimeoutSeconds = 20

// SshSetupService runs the SSH setup flow: resolve the target, make sure the
// stack runs, install the shared key, write (or, for --setup-external, print)
// the managed Host block, pin host keys and verify the target.
type SshSetupService struct {
	UI SshSetupUI
}

func (s SshSetupService) ssh() SshService { return SshService{Report: s.UI} }

// RelativeComposeFile is the compose path of a workspace, relative to the
// project directory.
func RelativeComposeFile(workspace string) string {
	return fmt.Sprintf(".dc_%s/build/docker-compose.yml", workspace)
}

// Run resolves and configures the target and returns the configured alias. In
// --setup-external mode the alias targets another machine and must not be
// dialled from here.
func (s SshSetupService) Run(req SshSetupRequest) (string, error) {
	if req.Via != "" && !req.ContainerExplicit {
		return "", fmt.Errorf("a remote host jump requires a target container name")
	}
	mode := detectSetupMode(req)
	if err := s.checkPrereqs(); err != nil {
		return "", err
	}

	workspace, err := s.resolveTarget(&req)
	if err != nil {
		return "", err
	}

	if req.Remote == "" && !req.AssumeYes {
		chosen, err := s.UI.AskDefault("SSH connection name (alias):", req.Alias, ValidateAliasName)
		if err != nil {
			return "", err
		}
		req.Alias = chosen
	}

	if err := s.perform(&req, mode, workspace); err != nil {
		return "", err
	}
	return req.Alias, nil
}

func detectSetupMode(req SshSetupRequest) sshdefaults.Mode {
	if req.Remote != "" {
		return sshdefaults.ModeRemote
	}
	return sshdefaults.ModeLocal
}

func (s SshSetupService) checkPrereqs() error {
	for _, tool := range []string{"ssh", "ssh-keygen", "docker"} {
		if !s.ssh().CommandExists(tool) {
			return fmt.Errorf("missing tool: %s", tool)
		}
	}
	return nil
}

// resolveTarget keeps the two targeting paths apart: an explicit --container
// fully determines the target with no workspace logic, while workspace mode
// discovers the devcontainer from the project compose file.
func (s SshSetupService) resolveTarget(req *SshSetupRequest) (string, error) {
	if req.ContainerExplicit {
		req.ComposeFile = ""
		req.Service = sshdefaults.ServiceName
		if req.Alias == sshdefaults.Alias {
			req.Alias = req.Container
		}
		return NoWorkspace, nil
	}
	target, err := s.resolveTargetService(req)
	if err != nil {
		return "", err
	}
	req.Service = target.Service
	req.Container = target.Container
	workspace := DeriveSetupWorkspace(req.Cwd)
	ApplyWorkspaceDefaults(req, workspace)
	return workspace, nil
}

func (s SshSetupService) resolveTargetService(req *SshSetupRequest) (ComposeTarget, error) {
	composePath := filepath.Join(req.Cwd, req.ComposeFile)
	services := ReadComposeServices(composePath)
	if services == nil {
		if req.PickContainer == nil {
			return ComposeTarget{}, fmt.Errorf("no project compose file at %s; pass --container to target a container", composePath)
		}
		name, err := req.PickContainer()
		if err != nil {
			return ComposeTarget{}, err
		}
		return ComposeTarget{Service: sshdefaults.ServiceName, Container: name}, nil
	}
	if target, ok := PickDevcontainerService(services); ok {
		return target, nil
	}
	return s.selectComposeService(req, services, composePath)
}

func (s SshSetupService) selectComposeService(req *SshSetupRequest, services map[string]ComposeService, composePath string) (ComposeTarget, error) {
	keys := make([]string, 0, len(services))
	for key := range services {
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return ComposeTarget{}, fmt.Errorf("no services found in %s", composePath)
	}
	if req.AssumeYes {
		first := keys[0]
		return ComposeTarget{Service: first, Container: ContainerOf(services[first], first)}, nil
	}
	choices := make([]Option, len(keys))
	for i, key := range keys {
		label := key
		if services[key].ContainerName != "" {
			label = fmt.Sprintf("%s (container: %s)", key, services[key].ContainerName)
		}
		choices[i] = Option{Value: key, Label: label, Description: fmt.Sprintf("Set up SSH access to the compose service %q.", key)}
	}
	chosen, err := s.UI.Select("Select SSH service:", choices, Option{Value: keys[0]})
	if err != nil {
		return ComposeTarget{}, err
	}
	return ComposeTarget{Service: chosen.Value, Container: ContainerOf(services[chosen.Value], chosen.Value)}, nil
}

// DeriveSetupWorkspace is the workspace of the project in cwd: the configured
// name, else the sanitized directory name.
func DeriveSetupWorkspace(cwd string) string {
	if cfg, _ := domain.LoadConfig(cwd); cfg != nil && cfg.Workspace != "" {
		return cfg.Workspace
	}
	return domain.SanitizeDockerName(filepath.Base(cwd), "devcontainer")
}

// ApplyWorkspaceDefaults points the alias, container and compose file at the
// workspace. The shared managed key is never rewritten per workspace.
func ApplyWorkspaceDefaults(req *SshSetupRequest, workspace string) {
	if workspace == "" {
		return
	}
	if req.Alias == sshdefaults.Alias {
		req.Alias = workspace
	}
	req.Container = workspace + "-" + sshdefaults.ServiceName
	req.ComposeFile = RelativeComposeFile(workspace)
}

func (s SshSetupService) perform(req *SshSetupRequest, mode sshdefaults.Mode, workspace string) error {
	s.UI.Log(fmt.Sprintf("Mode: %s   Workspace: %s   Alias: %s   Key: %s", mode, workspace, req.Alias, req.Key))
	s.UI.Log(fmt.Sprintf("Service: %s   Container: %s   Compose: %s", req.Service, req.Container, req.ComposeFile))

	return WithHostOverride(req.Via, func() error {
		if err := s.ensureStack(req); err != nil {
			return err
		}
		if err := s.ensureKey(req.Key); err != nil {
			return err
		}
		hostname, err := s.installKey(req, mode)
		if err != nil {
			return err
		}

		kind, ref := sshdefaults.KindWorkspace, workspace
		if req.ContainerExplicit {
			kind, ref = sshdefaults.KindContainer, req.Container
		}
		if mode == sshdefaults.ModeRemote {
			return s.EmitRemoteConfig(*req, kind, ref)
		}
		if err := s.updateSshConfig(req, mode, hostname, kind, ref); err != nil {
			return err
		}
		s.pinHostKeys(*req, hostname)
		s.verifyTarget(*req)
		s.UI.Ok(fmt.Sprintf("Done. Connect with:  ssh %s", req.Alias))
		return nil
	})
}

func (s SshSetupService) ensureStack(req *SshSetupRequest) error {
	ssh := s.ssh()
	if ssh.ContainerRunning(req.Container) {
		s.UI.Ok(fmt.Sprintf("Container '%s' is running.", req.Container))
		return nil
	}
	s.UI.Warn("Container '%s' not running.", req.Container)

	if req.ContainerExplicit || req.ComposeFile == "" {
		if state, _, err := ssh.ContainerLiveness(req.Container); err == nil && state == TargetAbsent {
			return ContainerNotFoundError(req.Container, req.Via, false)
		}
		return ContainerStoppedError(req.Container, req.Via)
	}
	composePath := filepath.Join(req.Cwd, req.ComposeFile)
	if _, err := os.Stat(composePath); err != nil {
		return fmt.Errorf("compose file not found: %s\nRun 'devcontainer-cli agent create' first to generate it", composePath)
	}
	if !req.AssumeYes {
		ok, err := s.UI.ConfirmDefault("Start it now with docker compose up -d?", true)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("aborting — stack must be running")
		}
	}
	if err := ssh.ComposeUp(req.ComposeFile); err != nil {
		return err
	}
	for remaining := containerStartTimeoutSeconds; remaining > 0 && !ssh.ContainerRunning(req.Container); remaining-- {
		time.Sleep(time.Second)
	}
	if !ssh.ContainerRunning(req.Container) {
		return fmt.Errorf("container failed to start")
	}
	return nil
}

func (s SshSetupService) ensureKey(keyPath string) error {
	created, err := s.ssh().EnsureKey(keyPath)
	if err != nil {
		return err
	}
	if created {
		s.UI.Ok(fmt.Sprintf("Generated ed25519 key at %s", keyPath))
		return nil
	}
	s.UI.Ok(fmt.Sprintf("Key already exists: %s", keyPath))
	return nil
}

// containerIP resolves one usable IP, asking which network to use when the
// container is attached to several.
func (s SshSetupService) containerIP(req *SshSetupRequest) (string, error) {
	entries, err := s.ssh().ContainerIPs(req.Container)
	if err != nil {
		return "", err
	}
	switch len(entries) {
	case 0:
		return "", nil
	case 1:
		return entries[0].IP, nil
	}
	if req.AssumeYes {
		s.UI.Warn("Container '%s' is on %d networks; using '%s' (%s).", req.Container, len(entries), entries[0].Network, entries[0].IP)
		return entries[0].IP, nil
	}
	choices := make([]Option, len(entries))
	for i, entry := range entries {
		choices[i] = Option{
			Value:       entry.IP,
			Label:       fmt.Sprintf("%s (%s)", entry.Network, entry.IP),
			Description: fmt.Sprintf("SSH reaches the container at %s, its address on the network %s.", entry.IP, entry.Network),
		}
	}
	sel, err := s.UI.Select("Container is on multiple networks. Select one:", choices, choices[0])
	return sel.Value, err
}

// installKey puts the shared public key into the container and returns the
// container IP for a local block. --via keeps ModeLocal for orchestration but
// its docker calls hit the remote daemon, so it can still resolve the IP to pin
// a host key; the rendered block re-resolves it live on every connect.
func (s SshSetupService) installKey(req *SshSetupRequest, mode sshdefaults.Mode) (string, error) {
	pub, err := os.ReadFile(req.Key + ".pub")
	if err != nil {
		return "", err
	}
	spec := InstallKeySpec{PublicKey: pub, User: req.User, Container: req.Container, Script: sshdefaults.AuthorizedKeysInstallScript()}

	if mode != sshdefaults.ModeLocal && req.Via == "" {
		s.UI.Log(fmt.Sprintf("Installing public key into %s via docker exec...", req.Container))
		return "", s.ssh().InstallKeyLocal(spec)
	}
	ip, err := s.containerIP(req)
	if err != nil {
		return "", err
	}
	if ip == "" {
		return "", fmt.Errorf("could not resolve container IP")
	}
	s.UI.Log(fmt.Sprintf("Installing public key into %s (%s) via docker exec...", req.Container, ip))
	return ip, s.ssh().InstallKeyLocal(spec)
}

// BuildConfigBlock renders the Host stanza. --via renders as ModeRemote
// (Remote: the via host) although orchestration stays ModeLocal.
func BuildConfigBlock(mode sshdefaults.Mode, req SshSetupRequest, hostname string, kind sshdefaults.Kind, ref string) (string, error) {
	renderMode, remote := mode, req.Remote
	if req.Via != "" {
		renderMode, remote = sshdefaults.ModeRemote, req.Via
	}
	return sshdefaults.BuildConfigBlock(sshdefaults.ConfigBlockOptions{
		Mode:           renderMode,
		Alias:          req.Alias,
		User:           req.User,
		KeyPath:        req.Key,
		Hostname:       hostname,
		Remote:         remote,
		Container:      req.Container,
		KnownHostsFile: req.KnownHosts,
		Kind:           kind,
		Ref:            ref,
	})
}

// pinHostKeys records the container's current host keys so the first
// connection, and every one after a rebuild, verifies instead of failing with
// "REMOTE HOST IDENTIFICATION HAS CHANGED". A local block is checked under the
// container IP; a --via block (ProxyCommand, no HostName) under the alias.
// Best-effort: ssh falls back to accept-new.
func (s SshSetupService) pinHostKeys(req SshSetupRequest, hostname string) {
	host := hostname
	if req.Via != "" {
		host = req.Alias
	}
	if host == "" {
		return
	}
	if err := s.ssh().PinContainerHostKeys(req.Container, host); err != nil {
		s.UI.Warn("Could not pin the container host key (%v); ssh will trust it on first use.", err)
		return
	}
	s.UI.Ok(fmt.Sprintf("Pinned host key of %s in %s", host, req.KnownHosts))
}

// AliasAction is the decision taken when the target Host alias already exists.
type AliasAction int

const (
	AliasOverwrite AliasAction = iota
	AliasRename
	AliasSkip
)

// ResolveAliasConflict asks whether to overwrite an existing Host alias, write
// under a new one (updating req.Alias), or skip; under assume-yes it
// overwrites.
func ResolveAliasConflict(p AliasPrompter, req *SshSetupRequest) (AliasAction, error) {
	if req.AssumeYes {
		return AliasOverwrite, nil
	}
	overwrite := Option{Value: "overwrite", Label: "Overwrite the existing alias", Description: fmt.Sprintf("Write this container as 'Host %s' in the managed SSH config, replacing a managed entry or taking precedence over yours; 'ssh %s' then reaches it.", req.Alias, req.Alias)}
	choice, err := p.Select(
		fmt.Sprintf("Host '%s' already exists. What do you want to do?", req.Alias),
		[]Option{
			overwrite,
			{Value: "rename", Label: "Choose a new alias", Description: fmt.Sprintf("Keep 'Host %s' as it is and write this container under another name.", req.Alias)},
			{Value: "skip", Label: "Skip ssh config update", Description: "Write no Host block for this container; the key is still installed."},
		},
		overwrite,
	)
	if err != nil {
		return AliasSkip, err
	}
	switch choice.Value {
	case "rename":
		alias, err := p.AskDefault("New SSH connection name (alias):", req.Alias, ValidateAliasName)
		if err != nil {
			return AliasSkip, err
		}
		req.Alias = strings.TrimSpace(alias)
		return AliasRename, nil
	case "skip":
		return AliasSkip, nil
	default:
		return AliasOverwrite, nil
	}
}

// updateSshConfig writes the Host block into the CLI-managed SSH config. The
// user's ~/.ssh/config only gains the Include (after lifting out managed
// blocks older versions left there); conflicts are checked against both files
// so the CLI never silently shadows a Host the user wrote.
func (s SshSetupService) updateSshConfig(req *SshSetupRequest, mode sshdefaults.Mode, hostname string, kind sshdefaults.Kind, ref string) error {
	ssh := s.ssh()
	moved, err := ssh.MigrateManagedBlocks()
	if err != nil {
		return err
	}
	for _, m := range moved {
		s.UI.Ok(fmt.Sprintf("Moved managed Host '%s' out of %s", m.Alias, domain.UserSSHConfigPath()))
	}
	added, err := ssh.EnsureInclude()
	if err != nil {
		return err
	}
	configPath, current, err := ssh.ReadManagedConfig()
	if err != nil {
		return err
	}
	if added {
		s.UI.Ok(fmt.Sprintf("Added 'Include' for %s to %s", configPath, domain.UserSSHConfigPath()))
	}

	for {
		block, err := BuildConfigBlock(mode, *req, hostname, kind, ref)
		if err != nil {
			return err
		}
		conflict, err := ssh.FindHostAliasConflict(req.Alias)
		if err != nil {
			return err
		}
		if conflict == nil {
			if err := ssh.AppendHostBlock(configPath, current, block); err != nil {
				return err
			}
			s.UI.Ok(fmt.Sprintf("Appended Host '%s' to %s", req.Alias, configPath))
			return nil
		}
		s.showConflict(conflict, configPath, req.Alias, block)
		action, err := ResolveAliasConflict(s.UI, req)
		if err != nil {
			return err
		}
		switch action {
		case AliasRename:
			continue
		case AliasSkip:
			s.UI.Warn("Skipping ssh config update.")
			return nil
		}
		backupPath, err := ssh.ReplaceHostBlock(configPath, current, req.Alias, block)
		if err != nil {
			return err
		}
		s.UI.Ok(fmt.Sprintf("Backup saved: %s", backupPath))
		s.UI.Ok(fmt.Sprintf("Replaced Host '%s' in %s", req.Alias, configPath))
		return nil
	}
}

func (s SshSetupService) showConflict(conflict *HostAliasConflict, configPath, alias, block string) {
	s.UI.Warn("Host '%s' already defined in %s", alias, conflict.Path)
	if !conflict.Managed {
		s.UI.Warn("That is your own config, which this CLI never rewrites. Overwriting writes the")
		s.UI.Warn("block to %s instead, which wins because the Include sits above your blocks.", configPath)
	}
	s.UI.Info("---- existing ----")
	s.UI.Print(conflict.Block + "\n")
	s.UI.Info("---- proposed ----")
	s.UI.Print(block + "\n")
}

// verifyTarget first checks, with no SSH and no side effects, that the
// container is up; only then does it offer a real SSH probe, which is never
// opened non-interactively and is confirmed unless -y.
func (s SshSetupService) verifyTarget(req SshSetupRequest) {
	ssh := s.ssh()
	if !ssh.ContainerRunning(req.Container) {
		s.UI.Warn("Container '%s' is not running; 'ssh %s' will fail until it is started.", req.Container, req.Alias)
		return
	}
	if !req.Interactive {
		return
	}
	if !req.AssumeYes {
		proceed, err := s.UI.ConfirmDefault(fmt.Sprintf("Verify now by opening a real SSH connection to '%s'?", req.Alias), true)
		if err != nil || !proceed {
			return
		}
	}
	s.UI.Log(fmt.Sprintf("Testing ssh %s ...", req.Alias))
	switch ssh.TestConnection(req.Alias) {
	case SSHTestOK:
		s.UI.Ok(fmt.Sprintf("SSH alias '%s' works.", req.Alias))
	case SSHTestTimeout:
		s.UI.Warn("SSH test timed out after 15s. Try manually:  ssh %s", req.Alias)
	default:
		s.UI.Warn("SSH test inconclusive. Try manually:  ssh %s", req.Alias)
	}
}

// EmitRemoteConfig hands the shared managed key to the machine the user
// connects FROM: one self-contained snippet that writes the key there and
// appends the ProxyCommand block. The block uses ~ paths, since it is pasted
// into another machine's home. The snippet contains a PRIVATE key.
func (s SshSetupService) EmitRemoteConfig(req SshSetupRequest, kind sshdefaults.Kind, ref string) error {
	rendered := req
	rendered.Key = "~/.ssh/" + sshdefaults.KeyName
	rendered.KnownHosts = sshdefaults.RemoteKnownHostsPath
	block, err := BuildConfigBlock(sshdefaults.ModeRemote, rendered, "", kind, ref)
	if err != nil {
		return err
	}
	ssh := s.ssh()
	if _, err := ssh.EnsureKey(req.Key); err != nil {
		return err
	}
	priv, err := ssh.PrivateKey(req.Key)
	if err != nil {
		return fmt.Errorf("could not read private key: %w", err)
	}
	pub, err := ssh.PublicKey(req.Key)
	if err != nil {
		return fmt.Errorf("could not read public key: %w", err)
	}
	script := sshdefaults.RemoteExportScript(sshdefaults.RemoteExportOptions{PrivateKey: priv, PublicKey: pub, ConfigBlock: block})

	s.UI.Print("\n")
	s.UI.Log("Remote setup — run these steps on the machine you'll connect FROM:")
	s.UI.Print("\n")
	s.UI.Warn("The snippet below contains a PRIVATE key — treat it as a secret.")
	s.UI.Print("\n")
	s.UI.Info("Install the shared key + ssh config (paste on the connecting machine):")
	s.UI.Print(script + "\n")
	s.UI.Print("\n")
	s.UI.Success("Then connect with:  ssh %s", req.Alias)
	return nil
}

// ValidateAliasName rejects a blank SSH alias.
func ValidateAliasName(v string) error {
	if strings.TrimSpace(v) == "" {
		return fmt.Errorf("name cannot be empty")
	}
	return nil
}
