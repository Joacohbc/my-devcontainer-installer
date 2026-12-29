package commands

import (
	"fmt"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

func newSystemUpgradeCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "upgrade",
		Short: "Self-update the CLI binary from the latest GitHub release",
		Long: `devcontainer-cli system upgrade — replace the running CLI binary with the latest
release published on GitHub.

It fetches the release list, picks the right asset for your OS/architecture,
verifies its SHA-256 checksum, and atomically swaps the binary in place. Restart
any running session afterwards to use the new binary.

By default the latest stable release is installed; a newer pre-release is only
offered (prompted) unless you pass --pre-release to opt in. This updates the CLI
itself — to update a project's container images use 'devcontainer-cli workspace update'.

Read 'devcontainer-cli system upgrade changelog' first to see the changes,
including the breaking ones.

Environment:
  GITHUB_TOKEN    Optional token to avoid GitHub's 60 req/hour anonymous limit.`,
		Example: `  # See whether an update is available
  devcontainer-cli system upgrade --check

  # Read what changed since the installed version
  devcontainer-cli system upgrade changelog

  # Install the latest stable release
  devcontainer-cli system upgrade

  # Opt into the latest pre-release
  devcontainer-cli system upgrade --pre-release`,
		// Reject a mistyped subcommand instead of upgrading.
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE:         runSelfUpdate,
	}
	cmd.Flags().Bool("check", false, "Print current vs latest CLI and host skill status and exit (no download)")
	cmd.Flags().Bool("force", false, "Reinstall even if the current version matches latest")
	cmd.Flags().Bool("pre-release", false, "Install the latest pre-release (testing) if it is newer")
	addInteractiveFlag(cmd)
	cmd.AddCommand(newSystemUpgradeChangelogCommand())
	return cmd
}

func runSelfUpdate(cmd *cobra.Command, _ []string) error {
	check, _ := cmd.Flags().GetBool("check")
	force, _ := cmd.Flags().GetBool("force")
	wantPreRelease, _ := cmd.Flags().GetBool("pre-release")
	interactive := interactiveFlag(cmd)

	svc := service.UpgradeService{Report: console}

	current := version
	console.Info("Current version: %s", current)
	console.Info("Fetching releases...")
	top, stable, err := svc.UpgradeTargets()
	if err != nil {
		return err
	}

	// The normal upgrade target is the latest stable release; pre-releases are
	// opt-in. An explicit --pre-release targets the newest release overall
	// (top), regardless of whether it is strictly newer, so --force reinstalls
	// the pre-release rather than the stable build.
	preReleaseAvailable := svc.PreReleaseAvailable(current, top)
	target := svc.ResolveTarget(top, stable, wantPreRelease)

	if check {
		printUpgradeCheck(svc, current, target)
		if preReleaseAvailable && !wantPreRelease {
			console.Warn("Pre-release version available: %s (install with --pre-release)", top.Tag)
		}
		reportHostSkill(current, target)
		return nil
	}

	// Offer a newer pre-release only when the user didn't already opt in.
	if preReleaseAvailable && !wantPreRelease {
		if interactive {
			ok, err := console.ConfirmDefault(
				fmt.Sprintf("Pre-release version %s is available (latest stable: %s). Install the pre-release version?", top.Tag, tagOrNone(stable)),
				false,
			)
			if err != nil {
				return err
			}
			if ok {
				target = top
			}
		} else {
			console.Info("Pre-release version %s available; installing latest stable (pass --pre-release to opt in).", top.Tag)
		}
	}

	if target == nil {
		return fmt.Errorf("no installable release found")
	}

	cmp := -1
	if current != "dev" {
		cmp = svc.CompareVersions(current, target.Tag)
	}
	if cmp >= 0 && !force {
		console.Success("Already up to date.")
		reportHostSkill(current, target)
		return nil
	}

	if err := svc.Install(target); err != nil {
		return err
	}
	service.UpdateCheckService{Report: console}.RecordCLITag(target.Tag)

	console.Success("Updated to %s. Restart any running session to use the new binary.", target.Tag)
	reportHostSkill(current, target)
	return nil
}

func reportHostSkill(current string, target *service.Release) {
	checkSvc := service.UpdateCheckService{
		Report: console,
		FetchLatestCLI: func() (string, error) {
			if target == nil {
				return "", nil
			}
			return target.Tag, nil
		},
	}
	reportHostSkillStatus(checkSvc.Check(current, true))
}

func printUpgradeCheck(svc service.UpgradeService, current string, target *service.Release) {
	if target == nil {
		console.Warn("No stable release found.")
		return
	}
	console.Info("Latest version : %s", target.Tag)
	cmp := -1
	if current != "dev" {
		cmp = svc.CompareVersions(current, target.Tag)
	}
	switch {
	case cmp < 0:
		console.Warn("Update available: %s → %s", current, target.Tag)
		console.Info("See the changes : devcontainer-cli system upgrade changelog")
	case cmp == 0:
		console.Success("Already up to date.")
	default:
		console.Warn("Current version is ahead of latest release.")
	}
}

func tagOrNone(r *service.Release) string {
	if r == nil {
		return "(none)"
	}
	return r.Tag
}
