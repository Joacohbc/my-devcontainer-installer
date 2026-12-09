package commands

import (
	"fmt"
	"os"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

func newVolumeSyncCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sync [volume...]",
		Short: "Seed shared volumes from this machine's tool configs or caches",
		Long: `devcontainer-cli config volume sync — copy configs/caches already on this
machine (e.g. ~/.claude, ~/.config/gh, ~/.m2) into their per-module shared
volumes (` + types.SharedVolumePrefix + `<id>).

With no arguments, all config-category shared volumes are synced. Pass one or
more volume IDs to sync only those, or --all to include cache-category volumes
too. By default only empty volume entries are filled — use --force to replace
existing volume data. The aliases volume is the exception: its alias.sh is
always rewritten from 'config alias', which is its source of truth.

Cache volumes (--all, or IDs such as java) copy whole host directories, which
can be several GB and may hold credentials: ~/.m2/settings.xml and
~/.gradle/gradle.properties often carry repository passwords.

Known volumes: ` + strings.Join(catalog.SharedVolumeIDs(), ", ") + `.`,
		Example: `  # Seed all config shared volumes not yet populated
  devcontainer-cli config volume sync

  # Sync specific volumes (including caches)
  devcontainer-cli config volume sync claude-code github-cli java

  # Overwrite existing volume data unattended
  devcontainer-cli config volume sync --force --yes`,
		SilenceUsage:      true,
		RunE:              runVolumeSync,
		ValidArgsFunction: staticCompletion(catalog.SharedVolumeIDs()...),
	}
	cmd.Flags().BoolP("all", "a", false, "Include cache-category volumes in addition to config volumes (large; may copy credentials such as ~/.m2/settings.xml)")
	cmd.Flags().Bool("force", false, "Replace entries that already have data in the volume with the host copy")
	addYesFlag(cmd)
	addInteractiveFlag(cmd)
	return cmd
}

func runVolumeSync(cmd *cobra.Command, args []string) error {
	all, _ := cmd.Flags().GetBool("all")
	specs, err := resolveSharedVolumeSpecsArgs(args, all)
	if err != nil {
		return err
	}

	var hostSpecs []types.SharedVolumeSpec
	aliasRequested := false
	for _, spec := range specs {
		if spec.ID == types.SharedVolumeAliasesID {
			aliasRequested = true
			continue
		}
		hostSpecs = append(hostSpecs, spec)
	}

	force, _ := cmd.Flags().GetBool("force")
	if force && !yesFlag(cmd) {
		if !interactiveFlag(cmd) {
			return fmt.Errorf("--force replaces volume data; pass --yes to confirm in non-interactive mode")
		}
		proceed, perr := console.ConfirmDefault("Replace existing volume data with the host copies?", false)
		if perr != nil {
			return perr
		}
		if !proceed {
			console.Cancelled()
			return nil
		}
	}

	volSvc := service.SharedVolumeService{Report: console}
	if aliasRequested {
		cfgSvc := service.ConfigService{Report: console}
		if err := volSvc.SyncAliases(cfgSvc.RenderedAliases()); err != nil {
			return err
		}
		console.Success("Pushed %d alias(es) into %s.", len(cfgSvc.Aliases()), types.SharedVolumeName(types.SharedVolumeAliasesID))
	}
	if len(hostSpecs) == 0 {
		return nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("could not resolve home directory: %w", err)
	}

	console.Header("\nSync host paths → shared volumes")
	console.NewLine()
	for _, spec := range hostSpecs {
		for _, e := range spec.Entries {
			console.Info("  %s/%s  (~/%s)", spec.ID, e.ID, e.Target)
		}
	}
	console.NewLine()

	res, err := volSvc.SyncFromHost(hostSpecs, home, force)
	if err != nil {
		return err
	}

	console.NewLine()
	console.Success("Synced %d entr%s into shared volumes (%d skipped, %d not on host).",
		len(res.Copied), pluralY(len(res.Copied)), len(res.Skipped), len(res.Missing))
	if len(res.Copied) > 0 {
		console.Info("Restart containers (or start new ones) to pick up the seeded symlinks.")
	}
	return nil
}

func resolveSharedVolumeSpecsArgs(args []string, all bool) ([]types.SharedVolumeSpec, error) {
	if len(args) == 0 {
		if all {
			return catalog.AllSharedVolumes(), nil
		}
		return catalog.DefaultSyncSharedVolumes(), nil
	}
	seen := make(map[string]bool, len(args))
	specs := make([]types.SharedVolumeSpec, 0, len(args))
	for _, id := range args {
		if seen[id] {
			continue
		}
		seen[id] = true
		spec, ok := catalog.SharedVolumeByID(id)
		if !ok {
			return nil, fmt.Errorf("unknown shared volume: %s. Expected one of: %s", id, strings.Join(catalog.SharedVolumeIDs(), ", "))
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

func pluralY(n int) string {
	if n == 1 {
		return "y"
	}
	return "ies"
}
