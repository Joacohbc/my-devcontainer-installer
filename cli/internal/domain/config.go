package domain

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

func ConfigPath(cwd string) string {
	return filepath.Join(cwd, types.ConfigFile)
}

func LoadConfig(cwd string) (*types.DevcontainerConfig, error) {
	p := ConfigPath(cwd)
	data, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var cfg types.DevcontainerConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse %s: %w", types.ConfigFile, err)
	}

	if cfg.Workspace == "" {
		cfg.Workspace = SanitizeDockerName(filepath.Base(cwd), "devcontainer")
	}

	// "custom"/"standalone" are the ancient spellings of the full local build;
	// "local-cached" was its spelling before this rename, and now collides with
	// nothing since BuildModeCustom's own value is "custom". "remote" was the old
	// spelling of the profile-pull mode, now BuildModeProfiles ("profiles").
	isLegacyLocalMode := cfg.Mode == "" || cfg.Mode == "custom" || cfg.Mode == "standalone" || cfg.Mode == "local-cached"
	if isLegacyLocalMode {
		cfg.Mode = types.BuildModeCustom
	} else if cfg.Mode == "remote" {
		cfg.Mode = types.BuildModeProfiles
	}

	cfg.Dockerfile.Modules = migrateDbclients(cfg.Dockerfile.Modules)
	migrateTunnel(&cfg)

	return &cfg, nil
}

// legacyTunnelService is the id of the removed "tunnel" compose service, which
// ran cloudflared in a sibling container.
const legacyTunnelService = "tunnel"

// migrateTunnel rewrites the legacy "tunnel" compose service into the
// "cloudflared" Dockerfile module, which installs the same binary inside the
// devcontainer instead of beside it. Without this an older config would fail to
// generate ("unknown compose service: tunnel"). The project's TUNNEL_TOKEN is
// left untouched in cfg.Env, so it still reaches the generated .env — but
// nothing injects it into the container any more: the module declares no
// RequiresEnv, and a token is handed to `cloudflared tunnel run --token` inside
// the container instead.
func migrateTunnel(cfg *types.DevcontainerConfig) {
	remainingServices, hadTunnelService := removeService(cfg.Compose.Services, legacyTunnelService)
	if !hadTunnelService {
		return
	}
	cfg.Compose.Services = remainingServices

	// Remote-mode configs carry no modules (the prebuilt image decides what is
	// installed), so there is nothing to migrate the service into.
	if cfg.Mode == types.BuildModeProfiles {
		return
	}
	if hasModule(cfg.Dockerfile.Modules, types.ModuleCloudflared) {
		return
	}
	cfg.Dockerfile.Modules = append(cfg.Dockerfile.Modules, types.SelectedModule{
		ID:      types.ModuleCloudflared,
		Options: map[string]any{},
	})
}

// legacyRedisService and legacyRedisClient are the ids of the removed Redis
// compose service and client module. They are not migrated: Valkey changes the
// hostname and cannot load data written by Redis 7.4 or later, so the project
// has to opt in. The ids only exist to name the replacement in the error.
const (
	legacyRedisService types.ServiceID = "redis"
	legacyRedisClient  types.ModuleID  = "redis-client"
)

func removeService(services []types.SelectedService, id types.ServiceID) (remaining []types.SelectedService, removed bool) {
	remaining = make([]types.SelectedService, 0, len(services))
	for _, s := range services {
		if s.ID == id {
			removed = true
			continue
		}
		remaining = append(remaining, s)
	}
	return remaining, removed
}

func hasModule(modules []types.SelectedModule, id types.ModuleID) bool {
	for _, m := range modules {
		if m.ID == id {
			return true
		}
	}
	return false
}

// dbclientLegacyIDs maps the legacy "dbclients" module's per-client option
// values to the individual client modules that replaced it.
var dbclientLegacyIDs = map[string]types.ModuleID{
	"postgres": types.ModulePostgresClient,
	"redis":    legacyRedisClient,
	"mongo":    types.ModuleMongoClient,
}

// migrateDbclients expands the legacy combined "dbclients" module (a single
// module carrying a "clients" multiselect) into the individual per-client
// modules so configs written before the split keep working.
func migrateDbclients(modules []types.SelectedModule) []types.SelectedModule {
	out := make([]types.SelectedModule, 0, len(modules))
	for _, m := range modules {
		if m.ID != "dbclients" {
			out = append(out, m)
			continue
		}
		clients := types.CoerceStrings(m.Options["clients"])
		if len(clients) == 0 {
			clients = []string{"postgres", "redis", "mongo"}
		}
		for _, c := range clients {
			if id, ok := dbclientLegacyIDs[c]; ok {
				out = append(out, types.SelectedModule{ID: id, Options: map[string]any{}})
			}
		}
	}
	return out
}

func SaveConfig(config *types.DevcontainerConfig, cwd string) error {
	if err := ValidatePortSpecs(config.Compose.Ports); err != nil {
		return fmt.Errorf("compose ports: %w", err)
	}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(ConfigPath(cwd), data, 0644)
}

func DefaultConfig(cwd string) *types.DevcontainerConfig {
	workspace := SanitizeDockerName(filepath.Base(cwd), "devcontainer")
	return &types.DevcontainerConfig{
		Mode:      types.BuildModeCustom,
		Image:     workspace + ":local",
		Workspace: workspace,
		Dockerfile: types.DockerfileConfig{
			Modules: []types.SelectedModule{},
		},
		Compose: types.ComposeConfig{
			Services: []types.SelectedService{},
			Subnet:   "172.25.0.0/28",
		},
		Env: map[string]string{},
	}
}
