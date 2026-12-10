package commands

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/lipgloss/table"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/cli/pick"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/cli/ui"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/project"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

func newStatusCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show a status table for the project's containers",
		Long: `devcontainer-cli inspect status — print a compact table of the current project's
containers with their service, name, state, published ports and image (similar
to 'docker compose ps'). Services that exist in the compose file but have no
container yet are shown as "not created".

For an exhaustive per-container report use 'inspect info' instead. --container narrows to
one container; --all lists every managed container across all workspaces.
--json prints the same rows as a JSON array (service, name, workspace, state,
status, ports, image), for scripts and agents.`,
		Example: `  # Status of the current project
  devcontainer-cli inspect status

  # Machine-readable status, e.g. to check the devcontainer is running
  devcontainer-cli inspect status --json

  # Every managed container on the machine
  devcontainer-cli inspect status --all`,
		SilenceUsage: true,
		RunE:         runStatus,
	}
	addContainerFlag(cmd)
	cmd.Flags().BoolP("all", "a", false, "Show all CLI-managed containers across all workspaces")
	cmd.Flags().Bool("json", false, "Print the rows as a JSON array instead of a table")
	return cmd
}

// statusRow is one line of 'inspect status'. State is Docker's machine state
// ("running", "exited", ...) or "not created" / "not found"; Status is Docker's
// human text ("Up 3 minutes").
type statusRow struct {
	Service   string `json:"service,omitempty"`
	Name      string `json:"name"`
	Workspace string `json:"workspace,omitempty"`
	State     string `json:"state"`
	Status    string `json:"status,omitempty"`
	Ports     string `json:"ports,omitempty"`
	Image     string `json:"image,omitempty"`
}

func rowFromContainer(c pick.Container) statusRow {
	return statusRow{Name: c.Name, Workspace: c.Workspace, State: c.State, Status: c.Status, Ports: c.Ports, Image: c.Image}
}

func printStatusJSON(rows []statusRow) error {
	if rows == nil {
		rows = []statusRow{}
	}
	out, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	return nil
}

func runStatus(cmd *cobra.Command, _ []string) error {
	svc := service.InspectService{Report: console}
	if err := svc.EnsureDocker(); err != nil {
		return err
	}
	asJSON, _ := cmd.Flags().GetBool("json")

	if !cmd.Flags().Changed("container") {
		if allFlag, _ := cmd.Flags().GetBool("all"); allFlag {
			return statusForAllManaged(svc, asJSON)
		}
	}

	containers, err := svc.ListContainers(false)
	if err != nil {
		return err
	}
	containerMap := make(map[string]pick.Container, len(containers))
	for _, c := range containers {
		containerMap[c.Name] = c
	}

	if cmd.Flags().Changed("container") {
		return statusForContainer(cmd, svc, containerMap, asJSON)
	}
	return statusForProject(containerMap, asJSON)
}

func newStatusTable(headers ...string) *table.Table {
	return table.New().
		Border(lipgloss.NormalBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(ui.ColorSubtle)).
		Headers(headers...).
		StyleFunc(func(row, col int) lipgloss.Style {
			if row == 0 {
				return ui.StyleBold.Foreground(ui.ColorPrimary)
			}
			return lipgloss.NewStyle().Padding(0, 1)
		})
}

func statusForContainer(cmd *cobra.Command, svc service.InspectService, containerMap map[string]pick.Container, asJSON bool) error {
	containerName, err := resolveContainer(cmd)
	if err != nil {
		return err
	}

	row := statusRow{Name: containerName, State: "not found"}
	if c, found := containerMap[containerName]; found {
		row = rowFromContainer(c)
	} else if state, serr := svc.ContainerState(containerName); serr == nil {
		row.State, row.Image = string(state), svc.ContainerImage(containerName)
	}
	if asJSON {
		return printStatusJSON([]statusRow{row})
	}

	t := newStatusTable("CONTAINER NAME", "STATUS", "PORTS", "IMAGE")
	if c, found := containerMap[containerName]; found {
		t.Row(c.Name, pick.StatusLabel(c), c.Ports, c.Image)
	} else {
		t.Row(row.Name, console.ErrorS("%s", row.State), "", row.Image)
	}

	console.NewLine()
	console.Print(t.String())
	console.NewLine()
	return nil
}

func statusForAllManaged(svc service.InspectService, asJSON bool) error {
	managed, err := svc.ListContainers(true)
	if err != nil {
		return err
	}
	if asJSON {
		rows := make([]statusRow, 0, len(managed))
		for _, c := range managed {
			rows = append(rows, rowFromContainer(c))
		}
		return printStatusJSON(rows)
	}

	console.NewLine()
	console.Header("All managed containers")
	console.NewLine()

	if len(managed) == 0 {
		console.Warn("No managed containers found.")
		console.NewLine()
		return nil
	}

	t := newStatusTable("CONTAINER NAME", "WORKSPACE", "STATUS", "PORTS", "IMAGE")
	for _, c := range managed {
		t.Row(c.Name, workspaceTag(c), pick.StatusLabel(c), c.Ports, c.Image)
	}
	console.Print(t.String())
	console.NewLine()
	return nil
}

func statusForProject(containerMap map[string]pick.Container, asJSON bool) error {
	cwd, err := currentDir()
	if err != nil {
		return err
	}
	workspace := resolveWorkspace(cwd)

	paths := project.ProjectPaths(cwd, workspace)
	services := service.ReadComposeServices(paths.ComposeFile)
	if services == nil {
		return fmt.Errorf("no active project compose file found at %s. Run 'devcontainer-cli agent create' to generate one first, or target a specific container via --container", paths.ComposeFile)
	}

	rows := make([]statusRow, 0, len(services))
	for _, serviceKey := range slices.Sorted(maps.Keys(services)) {
		svc := services[serviceKey]
		expectedName := statusContainerName(workspace, svc.ContainerName, serviceKey)
		row := statusRow{Service: serviceKey, Name: expectedName, Workspace: workspace, State: "not created"}
		if c, found := containerMap[expectedName]; found {
			row = rowFromContainer(c)
			row.Service = serviceKey
		}
		rows = append(rows, row)
	}
	if asJSON {
		return printStatusJSON(rows)
	}

	console.NewLine()
	console.Header("Workspace: %s", workspace)
	console.NewLine()
	warnIfBuildStale(cwd, workspace)

	t := newStatusTable("SERVICE", "CONTAINER NAME", "STATUS", "PORTS", "IMAGE")
	for _, row := range rows {
		statusText := console.ErrorS("not created")
		if c, found := containerMap[row.Name]; found {
			statusText = pick.StatusLabel(c)
		}
		t.Row(row.Service, row.Name, statusText, row.Ports, row.Image)
	}

	console.Print(t.String())
	console.NewLine()
	return nil
}

func statusContainerName(workspace, base, serviceKey string) string {
	if base == "" {
		base = serviceKey
	}
	if base == workspace || strings.HasPrefix(base, workspace+"-") {
		return base
	}
	return workspace + "-" + base
}
