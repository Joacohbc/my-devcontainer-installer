package dockerfile

import (
	"fmt"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

var GithubCliModule = &ModuleSpec{
	ID:          types.ModuleGithubCli,
	Label:       "GitHub CLI (gh)",
	Description: "GitHub CLI (gh) for pull requests, issues and auth; its login can persist in a shared volume.",
	Category:    types.CategoryInfra,
	UICategory:  types.UICategoryDevTools,
	SharedVolume: func() *types.SharedVolumeSpec {
		return &types.SharedVolumeSpec{
			ID:       "github-cli",
			Label:    "GitHub CLI auth & config (~/.config/gh)",
			Category: types.SharedVolumeConfig,
			Entries: []types.SharedVolumeEntry{
				{ID: "gh", Target: ".config/gh", Kind: types.SharedVolumeDir},
			},
		}
	},
	Context: func(opts map[string]any) *types.ContextSection {
		return &types.ContextSection{
			Title: "GitHub CLI",
			Body: ctxBody(
				"`gh` is installed. Its credentials live in `~/.config/gh` (persisted when the",
				"`github-cli` shared volume is mounted) — check with `gh auth status` before",
				"assuming you need to log in again.",
				"",
				"Run `~/post-script/login-github-cli.sh` for the interactive web login; it also",
				"runs `gh auth setup-git` and sets the global git identity.",
			),
		}
	},
	Render: func(opts map[string]any) string {
		return fmt.Sprintf(`##
## GITHUB CLI
##
RUN mkdir -p -m 755 /etc/apt/keyrings && \
    wget -nv -O /tmp/githubcli-archive-keyring.gpg https://cli.github.com/packages/githubcli-archive-keyring.gpg && \
    cat /tmp/githubcli-archive-keyring.gpg | tee /etc/apt/keyrings/githubcli-archive-keyring.gpg > /dev/null && \
    chmod go+r /etc/apt/keyrings/githubcli-archive-keyring.gpg && \
    echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/githubcli-archive-keyring.gpg] https://cli.github.com/packages stable main" | tee /etc/apt/sources.list.d/github-cli.list > /dev/null && \
    apt-get update && \
    apt-get install -y --no-install-recommends gh && \
    %s
`, aptCleanup())
	},
}
