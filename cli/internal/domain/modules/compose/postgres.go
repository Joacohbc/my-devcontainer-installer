package compose

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

// defaultPostgresVersion is the image tag used when no version is selected. It
// is shared by the option default, the rendered compose service and the
// ~/CONTEXT.md section, so the document can never name a version the container
// was not built with.
const defaultPostgresVersion = "17-alpine"

// postgresVersionedDataMajor is the first major whose image keeps its data in a
// per-major directory and refuses to start with a volume mounted at the old path.
const postgresVersionedDataMajor = 18

// postgresDataMount returns the directory the data volume must be mounted at for
// an image tag. A tag without a leading major, such as "latest", is a current
// release.
func postgresDataMount(version string) string {
	major, _, _ := strings.Cut(version, "-")
	major, _, _ = strings.Cut(major, ".")
	if n, err := strconv.Atoi(major); err == nil && n < postgresVersionedDataMajor {
		return "/var/lib/postgresql/data"
	}
	return "/var/lib/postgresql"
}

var PostgresService = &ServiceSpec{
	ID:          types.ServicePostgres,
	Label:       "PostgreSQL",
	Description: "PostgreSQL server as a companion container on the project network.",
	UICategory:  types.UICategoryDatabases,
	IsDatabase:  true,
	Volumes:     []string{"postgres_data"},
	Options: []types.ModuleOption{
		{
			ID:    "version",
			Label: "PostgreSQL version",
			Type:  types.ModuleOptionSelect,
			Choices: []types.ModuleOptionChoice{
				{Value: defaultPostgresVersion, Label: "PostgreSQL 17"},
				{Value: "19-alpine", Label: "PostgreSQL 19"},
				{Value: "18-alpine", Label: "PostgreSQL 18"},
				{Value: "16-alpine", Label: "PostgreSQL 16"},
			},
			Default: defaultPostgresVersion,
		},
	},
	Context: func(ctx RenderContext) *types.ContextSection {
		version := types.StringOpt(ctx.Options, "version", defaultPostgresVersion)
		user, password := dbCredentials(ctx)
		return &types.ContextSection{
			Title: "PostgreSQL (sibling container)",
			Body: ctxBody(
				"Running as a separate container on the project network — **not** on",
				"`localhost`. Reach it at host `postgres`, port `5432`.",
				"",
				"- image: `postgres:"+version+"`",
				"- database: `devdb`",
				"- user: `"+user+"`",
				"- password: `"+password+"`",
				"",
				"    psql -h postgres -U "+user+" devdb   # needs the postgres-client module",
				"",
				"Its data lives in the `postgres_data` volume, so it survives a restart but",
				"is deleted by `devcontainer-cli workspace down -v` and `workspace destroy`.",
			),
		}
	},
	Render: func(ctx RenderContext) *ServiceDef {
		version := types.StringOpt(ctx.Options, "version", defaultPostgresVersion)
		user, password := dbCredentials(ctx)
		return &ServiceDef{
			Image:         fmt.Sprintf("postgres:%s", version),
			ContainerName: "postgres",
			Environment: map[string]string{
				"POSTGRES_USER":     user,
				"POSTGRES_PASSWORD": password,
				"POSTGRES_DB":       "devdb",
			},
			Volumes:  []string{"postgres_data:" + postgresDataMount(version)},
			Networks: []string{"local-network"},
		}
	},
}
