package dockerfile

import (
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

var YarnModule = &ModuleSpec{
	ID:          types.ModuleYarn,
	Label:       "Yarn (via Corepack, for devuser)",
	Description: "Yarn package manager through Corepack (needs Node.js, added automatically).",
	Category:    types.CategoryRuntime,
	UICategory:  types.UICategoryLanguages,
	Requires:    []types.ModuleID{types.ModuleNodejs},
	SharedVolume: func() *types.SharedVolumeSpec {
		return &types.SharedVolumeSpec{
			ID:       "yarn",
			Label:    "Yarn caches (~/.yarn/berry/cache, ~/.cache/yarn)",
			Category: types.SharedVolumeCache,
			Entries: []types.SharedVolumeEntry{
				{ID: "berry", Target: ".yarn/berry/cache", Kind: types.SharedVolumeDir},
				{ID: "yarn", Target: ".cache/yarn", Kind: types.SharedVolumeDir},
			},
		}
	},
	Context: func(opts map[string]any) *types.ContextSection {
		return &types.ContextSection{
			Title: "Yarn",
			Body: ctxBody(
				"Enabled through Corepack and pinned to the stable release. Use it for projects",
				"that already have a `yarn.lock`; otherwise prefer pnpm.",
			),
		}
	},
	Render: func(opts map[string]any) string {
		// Yarn comes from Corepack, installed from npm because Node 25+ no
		// longer bundles it. We source the node init script
		// (.nodejs_init.sh, written by the nodejs module for both nvm and fnm)
		// so `node`/`npm` are on PATH at build time, then enable Corepack
		// and pin the stable Yarn release. The Corepack shims live in the
		// node-manager bin dir, so they are picked up by the same shell init at
		// runtime — no extra shell-init fragment is needed here.
		return `##
## YARN (devuser, via Corepack)
##
RUN su - devuser -c '. "$HOME/.nodejs_init.sh" && npm install -g corepack && corepack enable && corepack prepare yarn@stable --activate'
`
	},
}
