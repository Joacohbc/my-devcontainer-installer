package compose

import (
	"fmt"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

// defaultValkeyVersion is the image tag used when no version is selected. It is
// shared by the option default, the rendered compose service and the
// ~/CONTEXT.md section, so the document can never name a version the container
// was not built with.
const defaultValkeyVersion = "9.2-alpine"

var ValkeyService = &ServiceSpec{
	ID:          types.ServiceValkey,
	Label:       "Valkey",
	Description: "Valkey server (open-source Redis replacement, same protocol) as a companion container on the project network.",
	UICategory:  types.UICategoryDatabases,
	IsDatabase:  true,
	Volumes:     []string{"valkey_data"},
	Options: []types.ModuleOption{
		{
			ID:    "version",
			Label: "Valkey version",
			Type:  types.ModuleOptionSelect,
			Choices: []types.ModuleOptionChoice{
				{Value: defaultValkeyVersion, Label: "Valkey 9.2"},
				{Value: "8.1-alpine", Label: "Valkey 8.1"},
				{Value: "7.2-alpine", Label: "Valkey 7.2 (closest to Redis OSS 7.2)"},
			},
			Default: defaultValkeyVersion,
		},
	},
	Context: func(ctx RenderContext) *types.ContextSection {
		version := types.StringOpt(ctx.Options, "version", defaultValkeyVersion)
		return &types.ContextSection{
			Title: "Valkey (sibling container)",
			Body: ctxBody(
				"Running as a separate container on the project network — **not** on",
				"`localhost`. Reach it at host `valkey`, port `6379`, image `valkey/valkey:"+version+"`.",
				"",
				"It speaks the Redis protocol, so Redis client libraries and `redis://` URLs",
				"work unchanged. No password is set.",
				"",
				"    valkey-cli -h valkey   # needs the valkey-client module",
				"",
				"Its data lives in the `valkey_data` volume, so it survives a restart but is",
				"deleted by `devcontainer-cli workspace down -v` and `workspace destroy`.",
			),
		}
	},
	Render: func(ctx RenderContext) *ServiceDef {
		version := types.StringOpt(ctx.Options, "version", defaultValkeyVersion)
		return &ServiceDef{
			Image:         fmt.Sprintf("valkey/valkey:%s", version),
			ContainerName: "valkey",
			Volumes:       []string{"valkey_data:/data"},
			Networks:      []string{"local-network"},
		}
	},
}
