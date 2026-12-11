package dockerfile

import (
	"fmt"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

var AntigravityCliModule = &ModuleSpec{
	ID:          types.ModuleAntigravityCli,
	Label:       "Antigravity CLI (native standalone installer)",
	Description: "Google's Antigravity coding agent CLI; its config can persist in a shared volume.",
	Category:    types.CategoryInfra,
	UICategory:  types.UICategoryAITools,
	PostScriptFiles: func(opts map[string]any) []string {
		return []string{"install-antigravity.sh"}
	},
	PostScriptAutoStart: true,
	SharedVolume: func() *types.SharedVolumeSpec {
		return &types.SharedVolumeSpec{
			ID:       "antigravity-cli",
			Label:    "Antigravity & Gemini CLI config (~/.antigravity, ~/.config/antigravity, ~/.gemini)",
			Category: types.SharedVolumeConfig,
			Entries: []types.SharedVolumeEntry{
				{ID: "antigravity", Target: ".antigravity", Kind: types.SharedVolumeDir},
				{ID: "antigravity-config", Target: ".config/antigravity", Kind: types.SharedVolumeDir},
				{ID: "gemini", Target: ".gemini", Kind: types.SharedVolumeDir},
			},
		}
	},
	Context: func(opts map[string]any) *types.ContextSection {
		return agentCtx("Antigravity CLI", "Run it with `antigravity`.", true,
			"Settings, plugins and skills live under `~/.gemini/antigravity-cli`;",
			"`~/.gemini`, `~/.antigravity` and `~/.config/antigravity` are persisted when",
			"the `antigravity-cli` shared volume is mounted.")
	},
	Render: func(opts map[string]any) string {
		return fmt.Sprintf("##\n## Antigravity CLI — install script shipped under %s\n##\n", types.PostScriptDir)
	},
}
