package service

import (
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/sshdefaults"
)

// infra/sshdefaults keeps its own copies of two domain constants because infra
// may not import domain (the 4-layer rule); this pins them to the domain values.
func TestSSHDefaultsMatchTheDomainContract(t *testing.T) {
	if sshdefaults.KeyName != types.SSHKeyName {
		t.Errorf("sshdefaults.KeyName = %q, types.SSHKeyName = %q", sshdefaults.KeyName, types.SSHKeyName)
	}
	if sshdefaults.DevUserHome != types.DevUserHome {
		t.Errorf("sshdefaults.DevUserHome = %q, types.DevUserHome = %q", sshdefaults.DevUserHome, types.DevUserHome)
	}
}
