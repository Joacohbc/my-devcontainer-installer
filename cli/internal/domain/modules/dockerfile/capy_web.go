package dockerfile

import (
	"fmt"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

// capyWebScript is both the service the entrypoint starts and the command that
// prints the address, so the port and the token file have one owner.
const capyWebScript = "service-capy-web.sh"

// CapyWebModule keeps capy-web running so the container's terminals can be
// followed from a browser on another machine. It declares no SharedVolume: its
// state describes the terminals of one container and must never be shared.
var CapyWebModule = &ModuleSpec{
	ID:          types.ModuleCapyWeb,
	Label:       "capy-web (terminals and agents in the browser)",
	Description: "Serves the container's terminals, files and git to a browser on port 7474, behind a token.",
	Category:    types.CategoryInfra,
	UICategory:  types.UICategoryAITools,
	ServiceFiles: func(opts map[string]any) []string {
		return []string{capyWebScript}
	},
	Context: func(opts map[string]any) *types.ContextSection {
		return &types.ContextSection{
			Title: "capy-web (terminals in the browser)",
			Body: ctxBody(
				"capy-web listens on port 7474 and starts with the container. It is installed",
				"in the background on the first start; its log is under `~/.post-script-state/`.",
				"",
				"`~/post-script/"+capyWebScript+" url` prints the address with its token.",
				"**Whoever has that address controls this container's terminals**: show it only",
				"to the user, and never write it to a file, a commit or a log.",
				"",
				"The port is not published by default. From the machine that runs the container",
				"the user can reach it with `devcontainer-cli access forward 7474`.",
			),
		}
	},
	Render: func(opts map[string]any) string {
		return fmt.Sprintf("##\n## capy-web — service script shipped under %s\n##\n", types.PostScriptServicesDir)
	},
}
