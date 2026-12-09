package commands

import (
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/sshdefaults"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

// collectSetupSshFlags turns the 'access ssh' flags into the request the SSH
// setup flow (service.SshSetupService) runs. Targeting, key install and config
// writing all live in the service.
func collectSetupSshFlags(cmd *cobra.Command) (*service.SshSetupRequest, error) {
	f := cmd.Flags()
	cwd, err := currentDir()
	if err != nil {
		return nil, err
	}
	interactive := interactiveFlag(cmd)
	req := &service.SshSetupRequest{
		Cwd:               cwd,
		Alias:             sshdefaults.Alias,
		KnownHosts:        domain.ManagedKnownHostsPath(),
		ContainerExplicit: f.Changed("container"),
		Service:           sshdefaults.ServiceName,
		ComposeFile:       defaultComposeFile(cwd),
		Interactive:       interactive,
		AssumeYes:         yesFlag(cmd) || !interactive,
	}
	if f.Lookup("setup-external") != nil {
		req.Remote, _ = f.GetString("setup-external")
	}
	key, _ := f.GetString("key")
	req.Key = domain.ResolveSSHKeyPath(key)
	req.Container, _ = f.GetString("container")
	req.User, _ = f.GetString("user")
	req.PickContainer = func() (string, error) {
		picked, err := pickManagedContainer("Select devcontainer to set up SSH for:", pickContainerOptions{
			Interactive: !req.AssumeYes,
			AssumeYes:   req.AssumeYes,
		})
		return picked.Name, err
	}
	return req, nil
}

// runSshSetupWithTarget runs the SSH setup flow for 'access ssh' (and its 'via'
// form, which passes the remote host and container) and returns the configured
// alias.
func runSshSetupWithTarget(cmd *cobra.Command, via, container string) (string, error) {
	req, err := collectSetupSshFlags(cmd)
	if err != nil {
		return "", err
	}
	if via != "" {
		req.Via = via
		req.Container = container
		req.ContainerExplicit = strings.TrimSpace(container) != ""
	}
	return service.SshSetupService{UI: console}.Run(*req)
}
