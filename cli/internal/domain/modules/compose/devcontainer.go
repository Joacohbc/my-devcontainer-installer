package compose

import (
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

const SSHServiceName = "devcontainer-ssh"

var DevcontainerService = &ServiceSpec{
	ID:     types.ServiceDevcontainer,
	Label:  SSHServiceName + " (main)",
	Always: true,
	Context: func(ctx RenderContext) *types.ContextSection {
		lines := []string{
			"You are in the `" + SSHServiceName + "` container. It runs `sleep infinity` with an",
			"sshd alongside, so there is no application process to keep alive — start and",
			"stop whatever you need.",
		}
		if len(ctx.Ports) > 0 {
			lines = append(lines, "", "Ports published to the host (`host:container`):", "")
			for _, p := range ctx.Ports {
				lines = append(lines, "- `"+p+"`")
			}
			lines = append(lines,
				"",
				"**Only these ports are reachable from the host.** Binding any other port",
				"inside the container does not expose it; the project has to be regenerated",
				"with the port added.")
		} else {
			lines = append(lines,
				"",
				"**No ports are published to the host.** A server you start here is reachable",
				"from sibling containers but not from the host browser, until the project is",
				"regenerated with a port mapping.")
		}
		if len(ctx.SharedVolumes) > 0 {
			lines = append(lines,
				"",
				"Reusable per-module shared volumes mounted in this container:")
			for _, sv := range ctx.SharedVolumes {
				targets := make([]string, len(sv.Entries))
				for i, e := range sv.Entries {
					targets[i] = "`~/" + e.Target + "`"
				}
				lines = append(lines, "- `"+sv.ID+"` (`"+types.SharedVolumeMountPath(sv.ID)+"` → "+strings.Join(targets, ", ")+")")
			}
		}
		return &types.ContextSection{Title: "This container", Body: ctxBody(lines...)}
	},
	Render: func(ctx RenderContext) *ServiceDef {
		workspaceDir := ctx.WorkspaceDir
		if workspaceDir == "" {
			workspaceDir = "/workspace"
		}
		volumes := []string{"../..:" + workspaceDir}
		volumes = append(volumes, ctx.SharedVolumeMounts...)

		var environment any
		if len(ctx.ModuleEnv) > 0 {
			environment = ctx.ModuleEnv
		}

		return &ServiceDef{
			Image:         ctx.ImageName,
			Build:         &BuildDef{Context: "."},
			ContainerName: SSHServiceName,
			Command:       "sleep infinity",
			Environment:   environment,
			Volumes:       volumes,
			Ports:         ctx.Ports,
			Networks:      []string{"local-network"},
		}
	},
}
