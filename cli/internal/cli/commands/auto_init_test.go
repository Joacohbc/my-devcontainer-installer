package commands

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
)

func TestAutoInitCommand_RegistrationAndFlags(t *testing.T) {
	cmd := newAutoInitCommand()
	if cmd.Name() != "auto-init" {
		t.Errorf("expected command name 'auto-init', got %s", cmd.Name())
	}

	flags := []string{
		flagMode, flagRegistry, flagModules, flagServices,
		flagWorkspace, flagPorts, flagVolumes, flagForwardPorts,
		flagSharedVolumes, flagProfile, flagNoUp, flagBuild,
	}

	for _, f := range flags {
		if cmd.Flags().Lookup(f) == nil {
			t.Errorf("expected flag --%s to be defined on auto-init command", f)
		}
	}

	for _, removed := range []string{"with", "service", "no-build", "non-interactive", "force"} {
		if cmd.Flags().Lookup(removed) != nil {
			t.Errorf("expected flag --%s to be removed from auto-init command", removed)
		}
	}
}

func TestAutoInitCommand_Execution(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"test-init"}`), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	cmd := newAutoInitCommand()
	cmd.SetArgs([]string{dir, "--build=false", "--no-up"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("cmd.Execute() failed: %v", err)
	}

	cfgPath := filepath.Join(dir, "devcontainer.config.json")
	if _, err := os.Stat(cfgPath); os.IsNotExist(err) {
		t.Errorf("expected devcontainer.config.json to exist at %s", cfgPath)
	}
}

func TestAutoInitCommand_SharedVolumesNoneClearsProfile(t *testing.T) {
	configHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configHome)
	profDir := filepath.Join(configHome, "devcontainer-cli", "profiles", "with-sv")
	if err := os.MkdirAll(profDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profDir, "profile.yml"), []byte("id: with-sv\nmodules:\n  - nodejs\nshared_volumes:\n  - nodejs\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"test-init"}`), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	cmd := newAutoInitCommand()
	cmd.SetArgs([]string{dir, "--profile", "with-sv", "--shared-volumes", "none", "--build=false", "--no-up"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("cmd.Execute() failed: %v", err)
	}

	cfg, err := domain.LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(cfg.Compose.SharedVolumes) != 0 {
		t.Errorf("expected --shared-volumes none to clear profile shared_volumes, got %v", cfg.Compose.SharedVolumes)
	}
}
