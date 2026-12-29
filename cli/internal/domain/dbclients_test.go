package domain

import (
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/modules/dockerfile"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

func clientVersion(modules []types.SelectedModule, id types.ModuleID) string {
	for _, m := range modules {
		if m.ID == id {
			v, _ := m.Options["version"].(string)
			return v
		}
	}
	return "<absent>"
}

func TestMatchDBClientVersions(t *testing.T) {
	cases := []struct {
		name     string
		services []types.SelectedService
		modules  []types.SelectedModule
		client   types.ModuleID
		want     string
	}{
		{
			name:     "postgres service default version matches client",
			services: []types.SelectedService{{ID: "postgres"}},
			modules:  []types.SelectedModule{{ID: types.ModulePostgresClient}},
			client:   types.ModulePostgresClient,
			want:     "17", // catalog default 17-alpine -> 17
		},
		{
			name:     "explicit postgres service version, alpine suffix stripped",
			services: []types.SelectedService{{ID: "postgres", Options: map[string]any{"version": "16-alpine"}}},
			modules:  []types.SelectedModule{{ID: types.ModulePostgresClient, Options: map[string]any{"version": "auto"}}},
			client:   types.ModulePostgresClient,
			want:     "16",
		},
		{
			name:     "explicit client version is not overridden",
			services: []types.SelectedService{{ID: "postgres"}},
			modules:  []types.SelectedModule{{ID: types.ModulePostgresClient, Options: map[string]any{"version": "18"}}},
			client:   types.ModulePostgresClient,
			want:     "18",
		},
		{
			name:     "client on auto with no matching service stays auto",
			services: []types.SelectedService{},
			modules:  []types.SelectedModule{{ID: types.ModulePostgresClient, Options: map[string]any{"version": "auto"}}},
			client:   types.ModulePostgresClient,
			want:     "auto",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &types.DevcontainerConfig{
				Dockerfile: types.DockerfileConfig{Modules: tc.modules},
				Compose:    types.ComposeConfig{Services: tc.services},
			}
			got := MatchDBClientVersions(cfg)
			if v := clientVersion(got, tc.client); v != tc.want {
				t.Errorf("client %s version = %q, want %q", tc.client, v, tc.want)
			}
		})
	}
}

// MatchDBClientVersions must not mutate the caller's config.
func TestMatchDBClientVersionsDoesNotMutateInput(t *testing.T) {
	cfg := &types.DevcontainerConfig{
		Dockerfile: types.DockerfileConfig{Modules: []types.SelectedModule{
			{ID: types.ModulePostgresClient, Options: map[string]any{"version": "auto"}},
		}},
		Compose: types.ComposeConfig{Services: []types.SelectedService{{ID: "postgres"}}},
	}
	_ = MatchDBClientVersions(cfg)
	if v, _ := cfg.Dockerfile.Modules[0].Options["version"].(string); v != "auto" {
		t.Errorf("input config was mutated: version = %q, want auto", v)
	}
}

// A client left on auto must install the psql of the server's own major. A
// service version missing from PostgresClientVersions would silently fall back
// to Ubuntu's older client, so the two lists have to grow together.
func TestEveryPostgresServiceVersionHasAMatchingClient(t *testing.T) {
	svc := catalog.GetComposeService(types.ServicePostgres)
	if svc == nil {
		t.Fatal("postgres service is not in the catalog")
	}
	checked := 0
	for _, opt := range svc.Options {
		if opt.ID != "version" {
			continue
		}
		for _, choice := range opt.Choices {
			checked++
			t.Run(choice.Value, func(t *testing.T) {
				modules := MatchDBClientVersions(&types.DevcontainerConfig{
					Dockerfile: types.DockerfileConfig{Modules: []types.SelectedModule{{ID: types.ModulePostgresClient}}},
					Compose: types.ComposeConfig{Services: []types.SelectedService{
						{ID: types.ServicePostgres, Options: map[string]any{"version": choice.Value}},
					}},
				})
				want := "postgresql-client-" + majorBeforeDash(choice.Value) + " "
				if out := dockerfile.PostgresClientModule.Render(modules[0].Options); !strings.Contains(out, want) {
					t.Errorf("service %s must install %q:\n%s", choice.Value, want, out)
				}
			})
		}
	}
	if checked == 0 {
		t.Fatal("the postgres service offers no versions")
	}
}
