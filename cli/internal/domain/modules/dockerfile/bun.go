package dockerfile

import "github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"

var BunModule = &ModuleSpec{
	ID:          types.ModuleBun,
	Label:       "Bun",
	Description: "Bun JavaScript runtime, bundler and package manager.",
	Category:    types.CategoryRuntime,
	UICategory:  types.UICategoryLanguages,
	SharedVolume: func() *types.SharedVolumeSpec {
		return &types.SharedVolumeSpec{
			ID:       "bun",
			Label:    "Bun install cache (~/.bun/install/cache)",
			Category: types.SharedVolumeCache,
			Entries: []types.SharedVolumeEntry{
				{ID: "cache", Target: ".bun/install/cache", Kind: types.SharedVolumeDir},
			},
		}
	},
	Context: func(opts map[string]any) *types.ContextSection {
		return &types.ContextSection{
			Title: "Bun",
			Body: ctxBody(
				"Installed at `~/.bun` and on PATH. Use it for projects that already have a",
				"`bun.lockb`; for everything else the JS package manager here is pnpm.",
			),
		}
	},
	ProvidesEnv: func(opts map[string]any) ContainerEnv {
		return ContainerEnv{
			Assignments: []EnvVar{{Name: "BUN_INSTALL", Value: "$HOME/.bun"}},
			PathEntries: []PathEntry{"$HOME/.bun/bin"},
		}
	},
	Render: func(opts map[string]any) string {
		return `##
## BUN
##
RUN su - devuser -c "curl -fsSL https://bun.sh/install | bash"
`
	},
}
