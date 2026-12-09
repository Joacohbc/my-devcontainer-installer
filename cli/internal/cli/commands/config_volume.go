package commands

import (
	"fmt"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

func newConfigVolumeCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "volume",
		Short: "Manage reusable per-module shared Docker volumes",
		Long: `devcontainer-cli config volume — list, create, clean, sync, back up and restore
reusable per-module shared Docker volumes (` + types.SharedVolumePrefix + `<id>).

Each Dockerfile module can declare a shared volume for its configuration or
build/package caches (for example: java for ~/.m2 and ~/.gradle, claude-code
for ~/.claude and ~/.claude.json). Volumes are mounted only when opted in with
--shared-volumes, in the workspace wizard, or with shared_volumes: in a profile.

Subcommands:
  list                 List all catalog shared volumes and their Docker status.
  create               Create one or more shared volumes in Docker.
  clean                Remove shared volumes from Docker.
  sync                 Seed shared volumes from this machine's tool configs.
  backup               Back up shared volumes to a zip file.
  restore              Restore shared volumes from a zip made by 'config volume backup'.`,
		Example: `  devcontainer-cli config volume list
  devcontainer-cli config volume create java claude-code
  devcontainer-cli config volume create --all
  devcontainer-cli config volume clean java --yes
  devcontainer-cli config volume sync
  devcontainer-cli config volume backup -o shared-volumes-backup.zip
  devcontainer-cli config volume restore shared-volumes-backup.zip`,
		SilenceUsage: true,
	}
	cmd.AddCommand(newVolumeListCommand())
	cmd.AddCommand(newVolumeCreateCommand())
	cmd.AddCommand(newVolumeCleanCommand())
	cmd.AddCommand(newVolumeSyncCommand())
	cmd.AddCommand(newVolumeBackupCommand())
	cmd.AddCommand(newVolumeRestoreCommand())
	return cmd
}

func newVolumeListCommand() *cobra.Command {
	return &cobra.Command{
		Use:          "list",
		Short:        "List reusable per-module shared volumes",
		Long:         `devcontainer-cli config volume list — print every module shared volume in the catalog, its category, Docker state, owning modules, and home targets.`,
		Example:      `  devcontainer-cli config volume list`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE:         runVolumeList,
	}
}

func runVolumeList(_ *cobra.Command, _ []string) error {
	svc := service.SharedVolumeService{Report: console}
	statuses, err := svc.List()
	if err != nil {
		return err
	}
	console.Header("\nReusable module shared volumes")
	console.NewLine()
	for _, st := range statuses {
		state := "not created"
		if st.Exists {
			state = "created"
		}
		targets := make([]string, len(st.Spec.Entries))
		for i, e := range st.Spec.Entries {
			targets[i] = "~/" + e.Target
		}
		mods := make([]string, len(st.Modules))
		for i, m := range st.Modules {
			mods[i] = string(m)
		}
		console.Print(fmt.Sprintf("  %-16s [%-6s] (%-11s)  %s\n", st.Spec.ID, st.Spec.Category, state, st.VolumeName))
		console.Print(fmt.Sprintf("    modules: %s  |  paths: %s\n", strings.Join(mods, ", "), strings.Join(targets, ", ")))
	}
	console.NewLine()
	return nil
}

func newVolumeCreateCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create [volume...]",
		Short: "Create reusable per-module shared volumes in Docker",
		Long: `devcontainer-cli config volume create — create one or more reusable module
shared volumes (` + types.SharedVolumePrefix + `<id>) in Docker.

Pass one or more volume IDs, --all to create every catalog volume, or run
interactively with no arguments to pick from a checklist.`,
		Example: `  devcontainer-cli config volume create java claude-code
  devcontainer-cli config volume create --all`,
		SilenceUsage:      true,
		ValidArgsFunction: staticCompletion(catalog.SharedVolumeIDs()...),
		RunE:              runVolumeCreate,
	}
	cmd.Flags().BoolP("all", "a", false, "Create every shared volume declared in the catalog")
	addInteractiveFlag(cmd)
	return cmd
}

func runVolumeCreate(cmd *cobra.Command, args []string) error {
	all, _ := cmd.Flags().GetBool("all")
	ids, err := resolveVolumeActionIDs(args, all, interactiveFlag(cmd), "create", false)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}

	svc := service.SharedVolumeService{Report: console}
	created, existing, err := svc.Create(ids)
	if err != nil {
		return err
	}
	for _, id := range created {
		console.Success("  ✓ Created %s (%s)", id, types.SharedVolumeName(id))
	}
	for _, id := range existing {
		console.Info("  - %s (%s): already exists", id, types.SharedVolumeName(id))
	}
	return nil
}

func newVolumeCleanCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "clean [volume...]",
		Short: "Remove reusable per-module shared volumes from Docker",
		Long: `devcontainer-cli config volume clean — remove one or more reusable module
shared volumes (` + types.SharedVolumePrefix + `<id>) from Docker.

Pass one or more volume IDs, --all to target every existing shared volume, or
run interactively with no arguments to pick from existing volumes.`,
		Example: `  devcontainer-cli config volume clean java --yes
  devcontainer-cli config volume clean --all --dry-run
  devcontainer-cli config volume clean --all --yes`,
		SilenceUsage:      true,
		ValidArgsFunction: staticCompletion(catalog.SharedVolumeIDs()...),
		RunE:              runVolumeClean,
	}
	cmd.Flags().BoolP("all", "a", false, "Target all existing shared volumes")
	cmd.Flags().Bool("dry-run", false, "List shared volumes that would be removed without executing")
	addYesFlag(cmd)
	addInteractiveFlag(cmd)
	return cmd
}

func runVolumeClean(cmd *cobra.Command, args []string) error {
	all, _ := cmd.Flags().GetBool("all")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	interactive := interactiveFlag(cmd)

	ids, err := resolveVolumeActionIDs(args, all, interactive, "clean", true)
	if err != nil {
		return err
	}
	if !all && len(ids) == 0 {
		return nil
	}

	svc := service.SharedVolumeService{Report: console, Prompt: console}
	_, err = svc.Clean(ids, service.CleanOptions{
		DryRun:      dryRun,
		All:         all,
		Yes:         yesFlag(cmd),
		Interactive: interactive,
	})
	return err
}

func resolveVolumeActionIDs(args []string, all, interactive bool, verb string, existingOnly bool) ([]string, error) {
	if len(args) > 0 {
		return args, nil
	}
	if all {
		if existingOnly {
			return nil, nil
		}
		return catalog.SharedVolumeIDs(), nil
	}
	if !interactive {
		return nil, fmt.Errorf("specify one or more volume IDs or pass --all (see 'devcontainer-cli config volume list')")
	}

	svc := service.SharedVolumeService{Report: console}
	statuses, err := svc.List()
	if err != nil {
		return nil, err
	}
	var opts []service.Option
	for _, st := range statuses {
		if existingOnly && !st.Exists {
			continue
		}
		state := "not created"
		if st.Exists {
			state = "created"
		}
		opts = append(opts, service.Option{
			Label: fmt.Sprintf("%s (%s, %s) — %s", st.Spec.ID, st.Spec.Category, state, st.Spec.Label),
			Value: st.Spec.ID,
		})
	}
	if len(opts) == 0 {
		console.Info("No existing shared volumes found in Docker.")
		return nil, nil
	}
	picked, err := console.Multiselect(fmt.Sprintf("Select shared volumes to %s:", verb), opts, nil)
	if err != nil {
		return nil, err
	}
	if len(picked) == 0 {
		console.Warn("No volumes selected.")
		return nil, nil
	}
	ids := make([]string, len(picked))
	for i, p := range picked {
		ids[i] = p.Value
	}
	return ids, nil
}
