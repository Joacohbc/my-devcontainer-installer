package commands

import (
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

func newSystemUpgradeChangelogCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "changelog",
		Short: "Show and validate the changes an upgrade would bring",
		Long: `devcontainer-cli system upgrade changelog — show what changed between the
installed version and the latest release, without installing anything.

It reads the CHANGELOG.md attached to the release and fails if the file is
missing, malformed, or has no section for that release. Releases up to 1.27.0
have no changelog. Breaking changes are pointed out at the end.

When the installed version is already the latest, use --release to read its
changes.

With --file it checks a local changelog instead, without network access; the
release workflow uses it to reject a release that its changelog does not cover.

Environment:
  GITHUB_TOKEN    Optional token to avoid GitHub's 60 req/hour anonymous limit.`,
		Example: `  # Read what changed since the installed version
  devcontainer-cli system upgrade changelog

  # Read the changes of one release
  devcontainer-cli system upgrade changelog --release v1.28.0

  # Validate a local changelog, and that it covers a release
  devcontainer-cli system upgrade changelog --file CHANGELOG.md --release v1.28.0`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE:         runUpgradeChangelog,
	}
	cmd.Flags().String("release", "", "Show only this release (e.g. v1.28.0)")
	cmd.Flags().String("file", "", "Validate this local changelog instead of a published one")
	cmd.Flags().Bool("pre-release", false, "Compare with the latest pre-release (testing) if it is newer")
	cmd.MarkFlagsMutuallyExclusive("file", "pre-release")
	cmd.MarkFlagsMutuallyExclusive("release", "pre-release")
	return cmd
}

func runUpgradeChangelog(cmd *cobra.Command, _ []string) error {
	release, _ := cmd.Flags().GetString("release")
	file, _ := cmd.Flags().GetString("file")
	preRelease, _ := cmd.Flags().GetBool("pre-release")

	result, err := service.ChangelogService{}.Read(service.ChangelogRequest{
		Current:    version,
		Release:    release,
		File:       file,
		PreRelease: preRelease,
	})
	if err != nil {
		return err
	}
	printChangelog(result, version, file)
	return nil
}

func printChangelog(result service.ChangelogResult, installed, file string) {
	if result.UpToDate {
		console.Success("Already up to date (%s).", installed)
		console.Info("See its changes : devcontainer-cli system upgrade changelog --release v%s", strings.TrimPrefix(installed, "v"))
		return
	}

	var breaking []string
	for _, r := range result.Releases {
		console.Print(r.Markdown + "\n\n")
		if r.Breaking {
			breaking = append(breaking, r.Version)
		}
	}
	if len(breaking) > 0 {
		console.Warn("Breaking changes in: %s", strings.Join(breaking, ", "))
	}
	if file != "" {
		console.Success("%s is valid.", file)
	}
}
