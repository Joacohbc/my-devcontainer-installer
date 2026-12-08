package commands

import (
	"fmt"
	"os"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

func newRestoreConfigCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "restore <zip-file> [volume...]",
		Short: "Restore shared volumes from a zip backup",
		Long: `devcontainer-cli config volume restore — load a zip file produced by
'config volume backup' back into the corresponding per-module shared volumes.

Pass one or more volume IDs to restore only those; with no arguments every
catalog volume present in the zip is restored. By default only empty entries are
filled — use --force to overwrite existing data.

Known volumes: ` + strings.Join(catalog.SharedVolumeIDs(), ", ") + `.`,
		Example: `  # Restore everything from a backup, without touching existing data
  devcontainer-cli config volume restore shared-volumes-backup.zip

  # Restore only specific volumes, overwriting existing volume data
  devcontainer-cli config volume restore shared-volumes-backup.zip claude-code github-cli --force --yes`,
		Args:         cobra.MinimumNArgs(1),
		SilenceUsage: true,
		RunE:         runRestoreConfig,
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) == 0 {
				return nil, cobra.ShellCompDirectiveDefault
			}
			return catalog.SharedVolumeIDs(), cobra.ShellCompDirectiveNoFileComp
		},
	}
	cmd.Flags().Bool("force", false, "Replace entries that already have data in the volume with the zip's copy")
	addYesFlag(cmd)
	addInteractiveFlag(cmd)
	return cmd
}

func runRestoreConfig(cmd *cobra.Command, args []string) error {
	zipPath := args[0]
	if _, statErr := os.Stat(zipPath); statErr != nil {
		return fmt.Errorf("zip file not found: %s", zipPath)
	}
	specs, err := resolveSharedVolumeSpecsArgs(args[1:], true)
	if err != nil {
		return err
	}
	force, _ := cmd.Flags().GetBool("force")

	console.Header("\nRestore %s → shared volumes", zipPath)
	console.NewLine()

	if force && !yesFlag(cmd) {
		if !interactiveFlag(cmd) {
			return fmt.Errorf("--force replaces volume data; pass --yes to confirm in non-interactive mode")
		}
		proceed, perr := console.ConfirmDefault("Replace existing volume data with the zip's copies?", false)
		if perr != nil {
			return perr
		}
		if !proceed {
			console.Cancelled()
			return nil
		}
	}

	svc := service.SharedVolumeService{Report: console}
	res, err := svc.RestoreFromZip(zipPath, specs, force)
	if err != nil {
		return err
	}

	console.NewLine()
	console.Success("Restored %d entr%s from the backup (%d skipped, %d volume(s) not in the zip).",
		len(res.Restored), pluralY(len(res.Restored)), len(res.Skipped), len(res.Missing))
	if len(res.Restored) > 0 {
		console.Info("Restart containers (or start new ones) to pick up the restored symlinks.")
	}
	return nil
}
