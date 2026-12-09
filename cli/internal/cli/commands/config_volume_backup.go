package commands

import (
	"fmt"
	"strings"
	"time"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

func newVolumeBackupCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "backup [volume...]",
		Short: "Back up shared volumes to a zip file",
		Long: `devcontainer-cli config volume backup — save the current content of one or more
reusable module shared volumes to a zip file on this machine, so they can be
restored later with 'config volume restore'.

With no arguments, all config-category volumes are included; pass --all to
include cache volumes as well, or pass explicit volume IDs. Volumes absent from
Docker are skipped. An existing output file is never overwritten.

The zip is readable only by you (0600): config volumes hold tokens, and cache
volumes may too (~/.m2/settings.xml, ~/.gradle/gradle.properties). Keep it private.

Known volumes: ` + strings.Join(catalog.SharedVolumeIDs(), ", ") + `.`,
		Example: `  # Back up all config shared volumes to a timestamped zip
  devcontainer-cli config volume backup

  # Back up all shared volumes (including caches) to a specific file
  devcontainer-cli config volume backup --all -o shared-volumes-backup.zip

  # Back up only specific volumes
  devcontainer-cli config volume backup claude-code github-cli -o claude-gh-backup.zip`,
		SilenceUsage:      true,
		RunE:              runVolumeBackup,
		ValidArgsFunction: staticCompletion(catalog.SharedVolumeIDs()...),
	}
	cmd.Flags().BoolP("all", "a", false, "Include cache-category volumes in addition to config volumes (large; may include credentials such as ~/.m2/settings.xml)")
	cmd.Flags().StringP("output", "o", "", "Destination zip file, which must not exist yet (default: shared-volumes-backup-<timestamp>.zip in the current directory)")
	return cmd
}

func runVolumeBackup(cmd *cobra.Command, args []string) error {
	all, _ := cmd.Flags().GetBool("all")
	specs, err := resolveSharedVolumeSpecsArgs(args, all)
	if err != nil {
		return err
	}

	out, _ := cmd.Flags().GetString("output")
	if out == "" {
		out = fmt.Sprintf("shared-volumes-backup-%s.zip", time.Now().Format("20060102-150405"))
	}

	console.Header("\nBack up shared volumes → %s", out)
	console.NewLine()

	svc := service.SharedVolumeService{Report: console}
	res, err := svc.BackupToZip(specs, out)
	if err != nil {
		return err
	}

	console.NewLine()
	console.Success("Backed up %d volume(s) to %s (%d absent/empty).",
		len(res.Included), out, len(res.Missing))
	return nil
}
