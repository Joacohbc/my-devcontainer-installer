package commands

import (
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

func newSystemBuilderCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "builder",
		Short: "Inspect the devcontainer-cli BuildKit builder and its build cache",
		Long: `devcontainer-cli system builder — inspect the CLI's own BuildKit builder.

Every image the CLI builds (workspace init --build, workspace up when it has to
build, workspace update, image build, agent create/run) runs on a dedicated
docker-container builder named devcontainer-cli, created on first use. Its layer
cache lives in the builder's own state volume, isolated from Docker's default
builder; prune it with
'system clean build-cache'.

Subcommands:
  status    Show the builder's driver, state and build cache usage.`,
		Example:      `  devcontainer-cli system builder status`,
		SilenceUsage: true,
	}
	cmd.AddCommand(newSystemBuilderStatusCommand())
	return cmd
}

func newSystemBuilderStatusCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show the devcontainer-cli builder state and build cache usage",
		Long: `devcontainer-cli system builder status — print the devcontainer-cli builder's driver,
state and build cache usage. It never creates the builder, and it reports the cache
size only while the builder is running, since measuring a stopped one would boot it.`,
		Example:      `  devcontainer-cli system builder status`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE:         runConfigBuilderStatus,
	}
}

func runConfigBuilderStatus(_ *cobra.Command, _ []string) error {
	status := service.BuilderService{Report: console}.Status()
	console.Header("\nBuildKit builder %s", status.Name)
	if !status.Exists {
		if status.Unavailable {
			console.Warn("  docker buildx is unavailable: builds use Docker's default builder")
			return nil
		}
		console.Info("  not created yet: the next image build creates it")
		return nil
	}
	console.Info("  driver:       %s", status.Driver)
	console.Info("  state:        %s", status.State)
	console.Info("  endpoint:     %s", status.Endpoint)
	if status.State != "running" {
		console.Info("  build cache:  size unknown while the builder is not running")
		return nil
	}
	if status.Total == "" {
		console.Info("  build cache:  empty")
		return nil
	}
	console.Info("  build cache:  %s total, %s reclaimable", status.Total, status.Reclaimable)
	console.Info("  prune it with 'devcontainer-cli system clean build-cache --yes'")
	return nil
}
