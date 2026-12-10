package commands

import (
	"fmt"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

func newWorkspaceUpdateCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update (pull or rebuild) a project's container images",
		Long: `devcontainer-cli workspace update — refresh the container images for a devcontainer.

What it does depends on the project's build mode: 'profiles' projects pull the
newest image from the registry, while 'custom' projects run 'docker compose
build' on the generated Dockerfile, pulling newer base images unless --rebuild
is given. It does not regenerate the Dockerfile: to pick up new modules or
generator changes, re-run 'devcontainer-cli agent create'. An 'image' project is
skipped: refresh an image definition with 'devcontainer-cli image build <name>'
or 'devcontainer-cli image pull <name>' (see 'devcontainer-cli image list'), and
a registry reference with -c <container> then 'devcontainer-cli workspace up'.
By default it updates the project in the current
directory and records the new image.

-c/--container instead pulls the registry image of that one container, in any
state; a locally built devcontainer-cli/* image cannot be pulled. It ignores
--all, --pull and --rebuild and does not recreate the container: recreate a
project container with 'devcontainer-cli workspace up', and a throwaway one by
running 'devcontainer-cli container run' again.

Note: this updates container IMAGES, not the CLI. To update the CLI binary
itself, run 'devcontainer-cli config upgrade-cli'.`,
		Example: `  # Update the current project's images
  devcontainer-cli workspace update

  # Update every recorded project
  devcontainer-cli workspace update --all

  # Rebuild from the build cache without pulling newer base images
  devcontainer-cli workspace update --rebuild`,
		SilenceUsage: true,
		RunE:         runUpdateImages,
	}
	cmd.Flags().BoolP("all", "a", false, "Update images for every project tracked in images.json")
	cmd.Flags().Bool("pull", false, "Pull newer base images even with --rebuild (mode=custom already pulls by default)")
	cmd.Flags().Bool("rebuild", false, "Rebuild from the build cache without pulling newer base images (no-op for mode=profiles)")
	addContainerFlag(cmd)
	return cmd
}

func updateService() service.UpdateService {
	return service.UpdateService{Report: console}
}

func runUpdateImages(cmd *cobra.Command, _ []string) error {
	all, _ := cmd.Flags().GetBool("all")
	pull, _ := cmd.Flags().GetBool("pull")
	rebuild, _ := cmd.Flags().GetBool("rebuild")

	if cmd.Flags().Changed("container") {
		return updateContainerImage(cmd)
	}

	svc := updateService()
	if all {
		updated, skipped, failed := svc.UpdateAll(pull, rebuild)
		console.Info("--- %d updated, %d skipped, %d failed", updated, skipped, failed)
		if failed > 0 {
			return fmt.Errorf("%d project(s) failed to update", failed)
		}
		return nil
	}

	cwd, err := currentDir()
	if err != nil {
		return err
	}
	config, _ := domain.LoadConfig(cwd)
	if config == nil {
		return fmt.Errorf("no devcontainer.config.json found in %s. Run 'devcontainer-cli agent create' to generate one first, or pass --all to update every recorded project", cwd)
	}
	if svc.SkipsImageMode(config) {
		return nil
	}
	image, ok := svc.UpdateOne(cwd, config, pull, rebuild)
	if !ok {
		return fmt.Errorf("update failed")
	}
	domain.RecordProject(cwd, config, image)
	return nil
}

func updateContainerImage(cmd *cobra.Command) error {
	containerName, err := resolveContainer(cmd)
	if err != nil {
		return err
	}
	_, err = updateService().UpdateContainer(containerName)
	return err
}
