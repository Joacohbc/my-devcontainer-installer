package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
)

// A stack whose saved subnet another network now holds used to reach
// 'docker compose up' and fail with a bare "Pool overlaps".
func TestUpRefusesASubnetAnotherNetworkHolds(t *testing.T) {
	dir := t.TempDir()
	compose := filepath.Join(dir, "docker-compose.yml")
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("DOCKER_SUBNET="+domain.DefaultSubnet+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	defer useFakeDocker(&takenSubnetRunner{})()

	err := checkSubnetFree(compose, "myws")
	if err == nil {
		t.Fatal("expected the taken subnet to be refused before compose up")
	}
	for _, want := range []string{"overlaps", "devcontainer-cli workspace init --no-interactive", "compose.subnet"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err, want)
		}
	}
}

func TestSubnetUpErrorAcceptsAFreeSubnet(t *testing.T) {
	if err := subnetUpError("172.30.0.0/28", nil); err != nil {
		t.Errorf("free subnet refused: %v", err)
	}
	if err := checkSubnetFree(filepath.Join(t.TempDir(), "docker-compose.yml"), "ws"); err != nil {
		t.Errorf("a stack with no .env must not be checked: %v", err)
	}
}

func TestEnvFileValue(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("# c\nA=1\nDOCKER_SUBNET=\"172.30.0.0/28\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := envFileValue(path, "DOCKER_SUBNET"); got != "172.30.0.0/28" {
		t.Errorf("got %q", got)
	}
}

// ownSubnetRunner reports the workspace's own compose network holding the
// subnet, as on a second 'workspace up' of a running stack.
type ownSubnetRunner struct{ fakeRunner }

func (r *ownSubnetRunner) Run(ctx context.Context, args []string, dir, stdin string, env map[string]string) (int, string, string) {
	if len(args) >= 3 && args[1] == "network" && args[2] == "ls" {
		return 0, "own-net-id\n", ""
	}
	if len(args) >= 3 && args[1] == "network" && args[2] == "inspect" {
		return 0, "myws_myws-network " + domain.DefaultSubnet + "\n", ""
	}
	return r.fakeRunner.Run(ctx, args, dir, stdin, env)
}

func TestUpAcceptsTheWorkspacesOwnNetwork(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("DOCKER_SUBNET="+domain.DefaultSubnet+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	defer useFakeDocker(&ownSubnetRunner{})()
	if err := checkSubnetFree(filepath.Join(dir, "docker-compose.yml"), "myws"); err != nil {
		t.Errorf("the workspace's own network must not count as a clash: %v", err)
	}
}
