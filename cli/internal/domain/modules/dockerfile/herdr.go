package dockerfile

import (
	"fmt"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

var HerdrModule = &ModuleSpec{
	ID:          types.ModuleHerdr,
	Label:       "Herdr (herdr.dev CLI agent)",
	Description: "Herdr (herdr.dev), a terminal multiplexer for running and steering coding agents.",
	Category:    types.CategoryInfra,
	UICategory:  types.UICategoryAITools,
	PostScriptFiles: func(opts map[string]any) []string {
		return []string{"install-herdr.sh"}
	},
	PostScriptAutoStart: true,
	SharedVolume: func() *types.SharedVolumeSpec {
		return &types.SharedVolumeSpec{
			ID:       "herdr",
			Label:    "Herdr config (~/.config/herdr)",
			Category: types.SharedVolumeConfig,
			Entries: []types.SharedVolumeEntry{
				{ID: "herdr", Target: ".config/herdr", Kind: types.SharedVolumeDir},
			},
		}
	},
	Context: func(opts map[string]any) *types.ContextSection {
		return agentCtx("Herdr", "Run it with `herdr`.", true,
			"It installs to `~/.local/bin/herdr` and stores its configuration under",
			"`~/.config/herdr` (persisted when the `herdr` shared volume is mounted).")
	},
	Render: func(opts map[string]any) string {
		return fmt.Sprintf("##\n## Herdr — install script shipped under %s\n##\n", types.PostScriptDir)
	},
}
