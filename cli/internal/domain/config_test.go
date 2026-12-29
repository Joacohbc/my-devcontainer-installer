package domain_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

func TestLoadConfig_NotExistReturnsNil(t *testing.T) {
	cfg, err := domain.LoadConfig(t.TempDir())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg != nil {
		t.Errorf("expected nil config for missing file, got %+v", cfg)
	}
}

func TestSaveAndLoadConfig_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	want := domain.DefaultConfig(dir)
	want.Image = "myimg:local"
	want.Env = map[string]string{"FOO": "bar"}
	want.Compose.Ports = []string{"8080:80", "0.0.0.0:5432:5432"}

	if err := domain.SaveConfig(want, dir); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, types.ConfigFile)); err != nil {
		t.Fatalf("config file not written: %v", err)
	}

	got, err := domain.LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if got == nil {
		t.Fatal("expected loaded config, got nil")
	}
	if got.Image != want.Image {
		t.Errorf("Image = %q, want %q", got.Image, want.Image)
	}
	if got.Env["FOO"] != "bar" {
		t.Errorf("Env not round-tripped: %+v", got.Env)
	}
	if got.Mode != types.BuildModeCustom {
		t.Errorf("Mode = %q, want %q", got.Mode, types.BuildModeCustom)
	}
	if strings.Join(got.Compose.Ports, ",") != strings.Join(want.Compose.Ports, ",") {
		t.Errorf("Ports = %v, want %v", got.Compose.Ports, want.Compose.Ports)
	}
}

func TestLoadConfig_MigratesLegacyModes(t *testing.T) {
	for _, legacy := range []string{"custom", "standalone", "local-cached", ""} {
		dir := t.TempDir()
		body := `{"mode":"` + legacy + `","image":"x:local","workspace":"ws"}`
		if err := os.WriteFile(filepath.Join(dir, types.ConfigFile), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := domain.LoadConfig(dir)
		if err != nil {
			t.Fatalf("LoadConfig(%q): %v", legacy, err)
		}
		if cfg.Mode != types.BuildModeCustom {
			t.Errorf("legacy mode %q migrated to %q, want %q", legacy, cfg.Mode, types.BuildModeCustom)
		}
	}
}

// The pre-rename spelling of the profile-pull mode must still load as its
// current name.
func TestLoadConfig_MigratesLegacyRemoteMode(t *testing.T) {
	dir := t.TempDir()
	body := `{"mode":"remote","image":"x:remote","workspace":"ws","remote":{"variant":"nodejs"}}`
	if err := os.WriteFile(filepath.Join(dir, types.ConfigFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := domain.LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Mode != types.BuildModeProfiles {
		t.Errorf("legacy mode %q migrated to %q, want %q", "remote", cfg.Mode, types.BuildModeProfiles)
	}
}

func TestLoadConfig_MigratesLegacyDbclients(t *testing.T) {
	cases := []struct {
		name string
		body string
		want []string
	}{
		{
			name: "explicit clients",
			body: `{"mode":"local-cached","image":"x:local","workspace":"ws","dockerfile":{"modules":[{"id":"dbclients","options":{"clients":["postgres","redis"]}}]}}`,
			want: []string{"postgres-client", "redis-client"},
		},
		{
			name: "missing clients option defaults to psql/redis/mongo",
			body: `{"mode":"local-cached","image":"x:local","workspace":"ws","dockerfile":{"modules":[{"id":"dbclients"}]}}`,
			want: []string{"postgres-client", "redis-client", "mongo-client"},
		},
		{
			name: "none selected drops the module",
			body: `{"mode":"local-cached","image":"x:local","workspace":"ws","dockerfile":{"modules":[{"id":"dbclients","options":{"clients":["none"]}}]}}`,
			want: []string{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, types.ConfigFile), []byte(tc.body), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg, err := domain.LoadConfig(dir)
			if err != nil {
				t.Fatalf("LoadConfig: %v", err)
			}
			var got []string
			for _, m := range cfg.Dockerfile.Modules {
				got = append(got, string(m.ID))
				if m.ID == "dbclients" {
					t.Errorf("legacy dbclients module survived migration")
				}
			}
			if len(got) != len(tc.want) {
				t.Fatalf("modules = %v, want %v", got, tc.want)
			}
			for i, id := range tc.want {
				if got[i] != id {
					t.Errorf("module[%d] = %q, want %q", i, got[i], id)
				}
			}
		})
	}
}

// The "tunnel" compose service was replaced by the "cloudflared" Dockerfile
// module. Configs written before the swap must keep generating: the service is
// dropped (it no longer exists in the catalog, so it would be a hard error) and
// the module takes its place, with TUNNEL_TOKEN carried over untouched.
func TestLoadConfig_MigratesLegacyTunnelService(t *testing.T) {
	cases := []struct {
		name        string
		body        string
		wantModules []string
	}{
		{
			name:        "local-cached gains the module",
			body:        `{"mode":"local-cached","image":"x:local","workspace":"ws","compose":{"services":[{"id":"mongo"},{"id":"tunnel"}]},"env":{"TUNNEL_TOKEN":"tok"}}`,
			wantModules: []string{"cloudflared"},
		},
		{
			name:        "module already present is not duplicated",
			body:        `{"mode":"local-cached","image":"x:local","workspace":"ws","dockerfile":{"modules":[{"id":"cloudflared"}]},"compose":{"services":[{"id":"tunnel"}]}}`,
			wantModules: []string{"cloudflared"},
		},
		{
			name:        "remote mode only drops the service",
			body:        `{"mode":"remote","image":"x:latest","workspace":"ws","compose":{"services":[{"id":"tunnel"}]}}`,
			wantModules: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, types.ConfigFile), []byte(tc.body), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg, err := domain.LoadConfig(dir)
			if err != nil {
				t.Fatalf("LoadConfig: %v", err)
			}
			for _, s := range cfg.Compose.Services {
				if s.ID == "tunnel" {
					t.Error("legacy tunnel service survived migration")
				}
			}
			var got []string
			for _, m := range cfg.Dockerfile.Modules {
				got = append(got, string(m.ID))
			}
			if len(got) != len(tc.wantModules) {
				t.Fatalf("modules = %v, want %v", got, tc.wantModules)
			}
			for i, id := range tc.wantModules {
				if got[i] != id {
					t.Errorf("module[%d] = %q, want %q", i, got[i], id)
				}
			}
			// The migrated config must still generate rather than fail on the
			// service that no longer exists.
			if _, err := domain.GenerateCompose(cfg); err != nil {
				t.Errorf("GenerateCompose after migration: %v", err)
			}
		})
	}

	// A config that never used the tunnel keeps its services untouched.
	dir := t.TempDir()
	body := `{"mode":"local-cached","image":"x:local","workspace":"ws","compose":{"services":[{"id":"mongo"}]}}`
	if err := os.WriteFile(filepath.Join(dir, types.ConfigFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := domain.LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(cfg.Compose.Services) != 1 || cfg.Compose.Services[0].ID != "mongo" {
		t.Errorf("services = %v, want [mongo]", cfg.Compose.Services)
	}
	if len(cfg.Dockerfile.Modules) != 0 {
		t.Errorf("modules = %v, want none", cfg.Dockerfile.Modules)
	}
}

func TestLoadConfig_KeepsRemoteMode(t *testing.T) {
	dir := t.TempDir()
	body := `{"mode":"remote","image":"x:local","workspace":"ws"}`
	if err := os.WriteFile(filepath.Join(dir, types.ConfigFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := domain.LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Mode != types.BuildModeProfiles {
		t.Errorf("Mode = %q, want remote", cfg.Mode)
	}
}

func TestLoadConfig_DefaultsWorkspaceFromDir(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "My Cool Project")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"mode":"remote","image":"x:local"}`
	if err := os.WriteFile(filepath.Join(dir, types.ConfigFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := domain.LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Workspace != "my-cool-project" {
		t.Errorf("Workspace = %q, want sanitized %q", cfg.Workspace, "my-cool-project")
	}
}

func TestLoadConfig_InvalidJSONErrors(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, types.ConfigFile), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := domain.LoadConfig(dir); err == nil {
		t.Error("expected parse error for invalid JSON")
	}
}

func TestDefaultConfig(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := domain.DefaultConfig(dir)
	if cfg.Mode != types.BuildModeCustom {
		t.Errorf("Mode = %q, want local-cached", cfg.Mode)
	}
	if cfg.Workspace != "proj" {
		t.Errorf("Workspace = %q, want proj", cfg.Workspace)
	}
	if cfg.Compose.Subnet == "" {
		t.Error("expected a default subnet")
	}
	if cfg.Env == nil || cfg.Dockerfile.Modules == nil {
		t.Error("expected non-nil Env and Modules slices")
	}
}

// The persisted config is what every later command regenerates from, so an
// invalid published port must be refused before it reaches disk.
func TestSaveConfig_RejectsInvalidPortSpec(t *testing.T) {
	dir := t.TempDir()
	cfg := domain.DefaultConfig(dir)
	cfg.Compose.Ports = []string{"100.102.62.110:2222"}

	if err := domain.SaveConfig(cfg, dir); err == nil {
		t.Fatal("expected SaveConfig to reject an IP:PORT spec")
	}
	if _, err := os.Stat(domain.ConfigPath(dir)); !os.IsNotExist(err) {
		t.Errorf("config must not be written when invalid, stat err = %v", err)
	}
}

// Redis support was removed without a migration: a stored config that still names
// it must stop with an error that names the replacement, never silently swap the
// server behind the project's data and hostname.
func TestRemovedRedisIDsFailAndPointAtValkey(t *testing.T) {
	dir := t.TempDir()
	body := `{"mode":"custom","image":"x:local","workspace":"ws","dockerfile":{"modules":[{"id":"redis-client"}]},"compose":{"services":[{"id":"redis"}]}}`
	if err := os.WriteFile(filepath.Join(dir, types.ConfigFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := domain.LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if _, err := domain.GenerateCompose(cfg); err == nil || !strings.Contains(err.Error(), "--services valkey") {
		t.Errorf("service error = %v, want a pointer to valkey", err)
	}
	if _, err := domain.GenerateDockerfile(cfg); err == nil || !strings.Contains(err.Error(), "--modules valkey-client") {
		t.Errorf("module error = %v, want a pointer to valkey-client", err)
	}
}
