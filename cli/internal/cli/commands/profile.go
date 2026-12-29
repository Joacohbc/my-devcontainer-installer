package commands

import (
	"fmt"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/cli/ui"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"github.com/spf13/cobra"
)

func init() {
	register(newProfileCommand())
}

func newProfileCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "profile",
		Short: "Manage reusable devcontainer profiles",
		Long: `devcontainer-cli profile — manage profiles: reusable project templates for a
use case, like a devcontainer.config.json you can apply to any project.

A profile.yml may set:
  modules        Dockerfile modules to build (with image: only those it lacks)
  image          an 'image' definition name or registry reference to start from
  scripts        your own .sh files, copied into the profile directory
  services       companion compose services (postgres, valkey, ...)
  volumes        extra mounts on the devcontainer service
  shared_volumes opt-in reusable module shared volumes (or [all])
  env            environment variables for the project
  ports, forward_ports, skills, skills_mode

Built-in profiles ship with the CLI; your own are saved under ~/.config/devcontainer-cli/profiles/.
Every user profile is an <id>/ directory holding profile.yml and, next to it,
the .sh files it carries (flat <id>.yml files are no longer read). The
configuration directory is a git repository: create, copy and remove each record
one Conventional commit, so the history is yours to inspect, diff or revert;
nothing is ever pushed. Pass one or more profiles to 'devcontainer-cli workspace
init --profile <id1>,<id2>' to compose them: modules, ports, volumes, shared_volumes, skills and
services are unioned, scripts concatenated and env merged (a variable set to two
different values, or two different images, is an error). Explicit flags win over
the profile. Under mode=profiles or 'container run', exactly one profile is accepted.

Every profile builds locally this way, regardless of the [remote]/[local] tag
'profile list' shows: [remote] means it also has a published
ghcr.io/devcontainer-<id> image, so the same --profile <id> can instead be
pulled with '--mode profiles --profile <id>' (or 'container run --profile <id>', which
only ever pulls) instead of built; [local] (e.g. any profile you create yourself)
has no such image, so only mode=custom applies to it — passing it under
mode=profiles fails.

Each script declares when it runs: 'build' bakes it into the image, 'start' runs
it once per container, 'service' runs it in the background on every container
start, 'manual' only copies it to ~/post-script/. Start and service scripts get
DC_WORKSPACE_DIR (the project dir), DC_WORKSPACE and DC_SCRIPT_PHASE; a build
script gets only DC_SCRIPT_PHASE=build, because no project is mounted while the
image builds — the build warns when a build script references the project.

A profile can also carry ports: 'ports:' are published by the generated stack,
'forward_ports:' are the tunnels 'access forward' opens when called with no
argument. Both take a bare container port (3000 — Docker picks a free host port,
so two projects from one profile can run at once) or an explicit mapping
(3000:3000 — predictable, but the second project collides). A forward port
prefixed with 'reverse:' (reverse:5432) is tunnelled the other way instead: the
container reaches that port on your machine.

A profile can also carry agent skills, installed project-scoped into the
workspace by the Skills CLI. Their mode is 'manual' (the default — you run
'install_skills' yourself) or 'auto' (installed on every container start);
either one pulls in the nodejs module.

Subcommands:
  list                List built-in and user profiles with their modules.
  info <id>           Print one profile's full resolved definition.
  create              Create a user profile via an interactive picker.
  copy <from> <to>    Copy any profile into a new user profile.
  remove <id...>      Delete user profiles (built-ins cannot be removed).`,
		Example: `  devcontainer-cli profile list
  devcontainer-cli profile info nodejs
  devcontainer-cli profile create
  devcontainer-cli profile copy nodejs my-node
  devcontainer-cli workspace init --profile my-node
  devcontainer-cli workspace init --profile nodejs,my-tools`,
	}
	cmd.AddCommand(newProfileListCommand())
	cmd.AddCommand(newProfileInfoCommand())
	cmd.AddCommand(newProfileCreateCommand())
	cmd.AddCommand(newProfileCopyCommand())
	cmd.AddCommand(newProfileRemoveCommand())
	return cmd
}

func newProfileListCommand() *cobra.Command {
	return &cobra.Command{
		Use:          "list",
		Short:        "List built-in and user profiles with their modules",
		Long:         "devcontainer-cli profile list — show every available profile, grouped\ninto built-in and your own, with the module ids each one bundles and the custom\nscripts it carries. Each is tagged [remote] (--profile also pulls it under\nmode=profiles) or [local] (--profile only builds it under mode=custom).",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			service.NewProfileStore(console).LegacyWarnings()
			profiles := (service.ConfigService{Report: console}).Profiles()

			var builtin, user []catalog.Profile
			width := 0
			for _, p := range profiles {
				if len(p.ID) > width {
					width = len(p.ID)
				}
				if p.Source == "user" {
					user = append(user, p)
				} else {
					builtin = append(builtin, p)
				}
			}

			printGroup := func(title string, group []catalog.Profile, emptyHint string) {
				console.Print(ui.HeaderS(title) + "\n")
				if len(group) == 0 {
					console.Print("  " + ui.Subtle(emptyHint) + "\n")
					return
				}
				for _, p := range group {
					// Pad the plain id first, then style it, so ANSI codes don't
					// throw off column alignment.
					id := ui.Bold(fmt.Sprintf("%-*s", width, p.ID))
					console.Print(fmt.Sprintf("  %s  %s  %s\n", id, remoteTag(p), ui.Subtle(strings.Join(p.Modules, ", "))))
					if len(p.Scripts) > 0 {
						console.Print(fmt.Sprintf("  %s  %s\n", strings.Repeat(" ", width), ui.Subtle("scripts: "+describeScripts(p.Scripts))))
					}
					if len(p.Skills) > 0 {
						console.Print(fmt.Sprintf("  %s  %s\n", strings.Repeat(" ", width), ui.Subtle(describeSkills(p))))
					}
					if len(p.Ports) > 0 {
						console.Print(fmt.Sprintf("  %s  %s\n", strings.Repeat(" ", width), ui.Subtle("ports: "+strings.Join(p.Ports, ", "))))
					}
					if len(p.ForwardPorts) > 0 {
						console.Print(fmt.Sprintf("  %s  %s\n", strings.Repeat(" ", width), ui.Subtle("forward: "+strings.Join(p.ForwardPorts, ", "))))
					}
				}
			}

			printGroup("Built-in profiles", builtin, "(none)")
			console.Print("\n")
			printGroup("Your profiles", user, "(none — create one with 'profile create')")
			return nil
		},
	}
}

// remoteTag marks whether a profile has a published prebuilt image: [remote]
// means --profile also works as a mode=profiles pull target, [local] means
// --profile only builds it under mode=custom (passing it under mode=profiles
// fails). Both are the same width so the module list after it stays aligned.
func remoteTag(p catalog.Profile) string {
	if p.Remote {
		return ui.Subtle("[remote]")
	}
	return ui.Subtle("[local] ")
}

func newProfileInfoCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "info <profile-id>",
		Short: "Show one profile's full resolved definition",
		Long: `devcontainer-cli profile info — print one profile's full definition:
where it comes from (built-in or user, and its directory for a user
profile), whether it is [remote]-pullable, and the resolved yaml (modules or
image, scripts, services, volumes, shared_volumes, env, skills, ports).`,
		Example:           "  devcontainer-cli profile info nodejs",
		Args:              cobra.ExactArgs(1),
		SilenceUsage:      true,
		RunE:              runProfileInfo,
		ValidArgsFunction: completeProfileCopyArgs,
	}
}

func runProfileInfo(cmd *cobra.Command, args []string) error {
	id := args[0]
	p, ok := catalog.Resolve(id, domain.ProfileDirs()...)
	if !ok {
		return fmt.Errorf("profile %q not found", id)
	}

	console.Header("%s  %s", p.ID, remoteTag(p))
	console.NewLine()
	console.Info("  Source: %s", p.Source)
	if p.Dir != "" {
		console.Info("  Dir:    %s", p.Dir)
	}
	console.NewLine()

	// p.Source and p.Dir are tagged yaml:"-", so this reproduces exactly
	// the manifest a project resolving this profile would read (or that
	// 'profile copy'/'create' would write).
	data, err := yaml.Marshal(p)
	if err != nil {
		return err
	}
	console.Print(string(data))
	return nil
}

// describeScripts renders a profile's scripts as "name (when), name (when)".
func describeScripts(scripts []types.CustomScript) string {
	out := make([]string, 0, len(scripts))
	for _, s := range scripts {
		out = append(out, fmt.Sprintf("%s (%s)", s.File, s.ResolvedWhen()))
	}
	return strings.Join(out, ", ")
}

// describeSkills renders a profile's agent skills as "skills: a, b (auto)".
func describeSkills(p catalog.Profile) string {
	ids := make([]string, 0, len(p.Skills))
	for _, id := range p.Skills {
		ids = append(ids, string(id))
	}
	mode := p.SkillsMode
	if mode == "" {
		mode = types.DefaultSkillMode
	}
	return fmt.Sprintf("skills: %s (%s)", strings.Join(ids, ", "), mode)
}

func newProfileCreateCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a user profile with an interactive wizard",
		Long: `devcontainer-cli profile create — interactively create a new user profile.

A wizard asks, in sections, for the profile id (checked as you type: format
and that no profile already uses it) and label, the Dockerfile modules the
profile bundles, your own scripts (comma-separated path[:when] specs, copied
into the profile so it stays self-contained) and the agent skills it carries
and how they install. A final review lists every answer: confirm to save, or
pick one to change it. Esc goes back one step (on the first step it cancels)
and ctrl+c quits; nothing is saved before the review is confirmed.
Saved as ~/.config/devcontainer-cli/profiles/<id>/profile.yml and
committed to the configuration repository. Add services, volumes, env or an image by
editing that profile.yml. This is an interactive command: it cannot run
with --no-interactive.`,
		Example:      "  devcontainer-cli profile create",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE:         runProfileCreate,
	}
	addInteractiveFlag(cmd)
	return cmd
}

func runProfileCreate(cmd *cobra.Command, _ []string) error {
	if !interactiveFlag(cmd) {
		return fmt.Errorf("profile create is an interactive wizard; cannot run with --no-interactive")
	}

	draft, err := (service.GenerateService{Report: console}).ProfileWizard(console)
	if err != nil {
		return err
	}
	path, err := service.NewProfileStore(console).Save(draft.Profile(), fmt.Sprintf("feat(profile): add %s", draft.ID))
	if err != nil {
		return err
	}

	console.Success("Profile %q successfully created at %s", draft.ID, path)
	return nil
}

func newProfileCopyCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "copy <existing-profile-id> <new-profile-id>",
		Short: "Copy any profile into a new user profile",
		Long: `devcontainer-cli profile copy — duplicate an existing profile (built-in or
user) into a new user profile you can then edit.

The new profile is saved as ~/.config/devcontainer-cli/profiles/<new-id>/profile.yml
(and committed to the profiles/ git repository) with every setting of the source
(modules, image, services, volumes, shared_volumes, env, skills, ports) and a
copy of its scripts. The copy is never [remote]: no published image exists for
the new id. In interactive mode you're asked for a label; with --no-interactive
the source label is kept.`,
		Example: `  # Fork the built-in 'nodejs' profile
  devcontainer-cli profile copy nodejs my-node`,
		Args:              cobra.ExactArgs(2),
		SilenceUsage:      true,
		RunE:              runProfileCopy,
		ValidArgsFunction: completeProfileCopyArgs,
	}
	addInteractiveFlag(cmd)
	return cmd
}

func runProfileCopy(cmd *cobra.Command, args []string) error {
	existingID := args[0]
	newID := args[1]

	if err := domain.ValidateProfileID(newID); err != nil {
		return err
	}

	p, ok := catalog.Resolve(existingID, domain.ProfileDirs()...)
	if !ok {
		return fmt.Errorf("profile %q not found", existingID)
	}

	if _, ok := catalog.Resolve(newID, domain.ProfileDirs()...); ok {
		return fmt.Errorf("profile %q already exists", newID)
	}

	label := p.Label
	if interactiveFlag(cmd) {
		asked, err := console.AskDefault("Label/description for the new profile:", p.Label, nil)
		if err != nil {
			return err
		}
		label = copiedProfileLabel(asked, p.Label)
	}

	// Resolve the source scripts so the profile store copies the files themselves, not
	// just the manifest entries — the copy has to stand on its own.
	scripts, err := domain.ProfileScripts(p)
	if err != nil {
		return err
	}

	path, err := service.NewProfileStore(console).Save(p.CopyAs(newID, label, scripts), fmt.Sprintf("feat(profile): copy %s to %s", existingID, newID))
	if err != nil {
		return err
	}

	console.Success("Profile %q successfully copied to %q at %s", existingID, newID, path)
	return nil
}

func newProfileRemoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <profile-id...>",
		Short: "Delete user profiles (built-ins cannot be removed)",
		Long: `devcontainer-cli profile remove — delete one or more of your own profiles
from ~/.config/devcontainer-cli/profiles/.

Only user profiles can be removed; attempting to remove a built-in profile
errors out. Every id is validated before anything is deleted, so a bad id aborts
the whole operation. A profile is a directory, so removing it removes its scripts
with it; the removal is recorded as one commit in the profiles/ git repository
(revert it to bring the profiles back). Profile ids tab-complete.`,
		Example: `  devcontainer-cli profile remove my-node
  devcontainer-cli profile remove old-profile another --yes`,
		Args:              cobra.MinimumNArgs(1),
		SilenceUsage:      true,
		RunE:              runProfileRemove,
		ValidArgsFunction: completeUserProfileArgs,
	}
	addYesFlag(cmd)
	addInteractiveFlag(cmd)
	return cmd
}

func runProfileRemove(cmd *cobra.Command, args []string) error {
	store := service.NewProfileStore(console)
	if err := store.Locate(args); err != nil {
		return err
	}

	if !yesFlag(cmd) {
		if !interactiveFlag(cmd) {
			return fmt.Errorf("refusing to remove profile(s) without confirmation; pass --yes to confirm in non-interactive mode")
		}
		proceed, err := confirmRemoval("user profile(s)", args)
		if err != nil {
			return err
		}
		if !proceed {
			console.Info("Cancelled.")
			return nil
		}
	}

	if err := store.Remove(args); err != nil {
		return err
	}
	for _, id := range args {
		console.Success("Removed profile %q", id)
	}
	return nil
}

func completeUserProfileArgs(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	var out []string
	for _, p := range catalog.LoadUserProfiles(domain.ProfileDirs()...) {
		if strings.HasPrefix(p.ID, toComplete) && !slices.Contains(args, p.ID) {
			out = append(out, p.ID)
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

// completeProfileCopyArgs completes the source id of `profile copy` with every
// profile; the destination is a new name, so it is left uncompleted.
func completeProfileCopyArgs(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var out []string
	for _, p := range catalog.All(domain.ProfileDirs()...) {
		if strings.HasPrefix(p.ID, toComplete) {
			out = append(out, p.ID)
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

// copiedProfileLabel is the label a copied profile gets: the one typed, or the
// source's when the answer is left blank.
func copiedProfileLabel(asked, source string) string {
	if label := strings.TrimSpace(asked); label != "" {
		return label
	}
	return source
}
