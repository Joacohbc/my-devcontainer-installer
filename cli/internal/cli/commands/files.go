package commands

import (
	"encoding/json"
	"fmt"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/cli/ui"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

func newFilesCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "files [container_path]",
		Short: "List files inside the devcontainer",
		Long: `devcontainer-cli access files — list files and directories inside the running devcontainer,
a convenience wrapper over 'ls' run via docker exec.

The optional path is interpreted inside the container and defaults to the current
working directory there; paths tab-complete in real time. -a shows hidden entries
and -l switches to a long listing. --json returns one object per entry with its
name and whether it is a directory, which is easier for scripts and agents to
consume than parsing 'ls' output.`,
		Example: `  # List the default working dir
  devcontainer-cli access files

  # Long listing of a path, including hidden files
  devcontainer-cli access files -la /home/devuser

  # Structured output for scripts and agents
  devcontainer-cli access files /home/devuser --json -a`,
		SilenceUsage:      true,
		ValidArgsFunction: runFilesCompletion,
		RunE:              runFiles,
	}
	addFilesFlags(cmd)
	cmd.MarkFlagsMutuallyExclusive("json", "long")
	return cmd
}

func addFilesFlags(cmd *cobra.Command) {
	cmd.Flags().BoolP("all", "a", false, "Show hidden files (ls -a)")
	cmd.Flags().BoolP("long", "l", false, "Use a long listing format (ls -l)")
	cmd.Flags().Bool("json", false, "Emit one JSON object per entry (name, dir) instead of the raw ls listing")
	addContainerFlag(cmd)
}

func runFiles(cmd *cobra.Command, args []string) error {
	containerPath := "."
	if len(args) > 0 {
		containerPath = args[0]
	}

	containerName, err := resolveContainer(cmd)
	if err != nil {
		return err
	}

	all, _ := cmd.Flags().GetBool("all")
	long, _ := cmd.Flags().GetBool("long")
	asJSON, _ := cmd.Flags().GetBool("json")

	svc := service.InspectService{Report: ui.Console{}}
	if !asJSON {
		return svc.Ls(containerName, containerPath, all, long)
	}
	entries, err := svc.ListDirEntries(containerName, containerPath, all)
	if err != nil {
		return err
	}
	out, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	return nil
}

func runFilesCompletion(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) != 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	containerName, err := resolveContainer(cmd)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return completeContainerPath(containerName, toComplete)
}
