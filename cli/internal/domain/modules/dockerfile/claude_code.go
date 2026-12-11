package dockerfile

import (
	"fmt"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

var ClaudeCodeModule = &ModuleSpec{
	ID:          types.ModuleClaudeCode,
	Label:       "Claude Code (native standalone installer)",
	Description: "Anthropic's Claude Code agent CLI; config and sessions can persist in a shared volume.",
	Category:    types.CategoryInfra,
	UICategory:  types.UICategoryAITools,
	PostScriptFiles: func(opts map[string]any) []string {
		return []string{"install-claude-code.sh"}
	},
	PostScriptAutoStart: true,
	SharedVolume: func() *types.SharedVolumeSpec {
		return &types.SharedVolumeSpec{
			ID:       "claude-code",
			Label:    "Claude Code config & sessions (~/.claude, ~/.claude.json)",
			Category: types.SharedVolumeConfig,
			Entries: []types.SharedVolumeEntry{
				{ID: "claude", Target: ".claude", Kind: types.SharedVolumeDir},
				{ID: "claude.json", Target: ".claude.json", Kind: types.SharedVolumeFile},
			},
		}
	},
	Context: func(opts map[string]any) *types.ContextSection {
		return agentCtx("Claude Code", "Run it with `claude`.", true,
			"Its config and session history live in `~/.claude` and `~/.claude.json`,",
			"persisted when the `claude-code` shared volume is mounted.")
	},
	Render: func(opts map[string]any) string {
		return fmt.Sprintf("##\n## Claude Code — install script shipped under %s\n##\n", types.PostScriptDir)
	},
}
