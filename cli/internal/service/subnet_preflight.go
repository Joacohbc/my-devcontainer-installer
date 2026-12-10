package service

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
)

// checkSubnetFree fails before 'docker compose up' when the stack's subnet
// (DOCKER_SUBNET in the generated .env next to the compose file) is held by a
// Docker network the workspace does not own. Compose would otherwise fail with
// "Pool overlaps", naming neither the clash nor a fix. A config generated
// before D34, or on another machine, keeps whatever subnet it was given.
func checkSubnetFree(composeFile, workspace string) error {
	subnet := envFileValue(filepath.Join(filepath.Dir(composeFile), ".env"), "DOCKER_SUBNET")
	if subnet == "" {
		return nil
	}
	return subnetUpError(subnet, domain.ListUsedSubnets(captureFunc(), domain.WorkspaceNetworkNames(workspace)...))
}

// subnetUpError reports a subnet clash with a free subnet to move to and the
// non-prompting command that regenerates the stack with it.
func subnetUpError(subnet string, used []domain.CidrRange) error {
	clash := domain.SubnetConflict(subnet, used)
	if clash == nil {
		return nil
	}
	free := domain.FindFreeSubnet(subnet, used)
	if free == subnet {
		return fmt.Errorf("subnet %s overlaps with existing Docker network %s and no free subnet is available. Remove the conflicting network", subnet, domain.FormatCidr(*clash))
	}
	return fmt.Errorf("subnet %s overlaps with existing Docker network %s. Set compose.subnet (or env.DOCKER_SUBNET, which wins when set) to %s in devcontainer.config.json, run 'devcontainer-cli workspace init --no-interactive' to regenerate the stack, then 'devcontainer-cli workspace up'; or remove the conflicting network", subnet, domain.FormatCidr(*clash), free)
}

func envFileValue(path, key string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		name, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && strings.TrimSpace(name) == key {
			return strings.Trim(strings.TrimSpace(value), `"'`)
		}
	}
	return ""
}
