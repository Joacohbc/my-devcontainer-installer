package commands

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/docker"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/sshdefaults"
	"github.com/spf13/cobra"
)

// agentSubcommands are the high-level commands the agent facade promises.
// Renaming one breaks every skill and script that drives this CLI, so the set
// is pinned here.
var agentSubcommands = []string{
	"cli-info", "create", "run", "exec", "forward", "destroy",
}

func findCommand(t *testing.T, parent *cobra.Command, name string) *cobra.Command {
	t.Helper()
	for _, c := range parent.Commands() {
		if c.Name() == name {
			return c
		}
	}
	t.Fatalf("command %q not found under %q", name, parent.Name())
	return nil
}

func agentCommand(t *testing.T) *cobra.Command {
	t.Helper()
	return findCommand(t, NewRootCommand("test"), "agent")
}

func TestAgentCommand_HasEverySubcommand(t *testing.T) {
	agent := agentCommand(t)

	have := map[string]bool{}
	for _, c := range agent.Commands() {
		have[c.Name()] = true
	}
	for _, name := range agentSubcommands {
		if !have[name] {
			t.Errorf("expected agent subcommand %q to be registered", name)
		}
	}
	for _, eliminated := range []string{"clean", "copy", "context", "skill"} {
		if have[eliminated] {
			t.Errorf("agent %s should be eliminated per D1/D4", eliminated)
		}
	}
}

// Every subcommand must document itself: an agent reads --help before guessing.
func TestAgentSubcommands_AreDocumented(t *testing.T) {
	agent := agentCommand(t)

	for _, name := range agentSubcommands {
		cmd := findCommand(t, agent, name)
		if cmd.Short == "" {
			t.Errorf("agent %s has no Short", name)
		}
		if strings.HasSuffix(cmd.Short, ".") {
			t.Errorf("agent %s Short should not end with a period: %q", name, cmd.Short)
		}
		if cmd.Long == "" {
			t.Errorf("agent %s has no Long", name)
		}
		if cmd.Example == "" {
			t.Errorf("agent %s has no Example", name)
		}
	}
}

// The whole point of the facade: nothing here may stop to ask a question.
func TestAgentSubcommands_DefaultToNonInteractive(t *testing.T) {
	for _, name := range agentSubcommands {
		t.Run(name, func(t *testing.T) {
			cmd := findCommand(t, agentCommand(t), name)
			var args []string
			if name == "exec" {
				args = []string{"echo", "hi"}
			}
			if cmd.PreRunE != nil {
				if err := cmd.PreRunE(cmd, args); err != nil {
					t.Fatalf("PreRunE: %v", err)
				}
			}
			if interactiveFlag(cmd) {
				t.Errorf("agent %s must default to non-interactive", name)
			}
		})
	}
}

// ssh and forward must default to ephemeral mode so they never touch ~/.ssh/config.
func TestAgentSubcommands_DefaultToEphemeral(t *testing.T) {
	for _, name := range []string{"forward"} {
		t.Run(name, func(t *testing.T) {
			cmd := findCommand(t, agentCommand(t), name)
			if err := cmd.PreRunE(cmd, nil); err != nil {
				t.Fatalf("PreRunE: %v", err)
			}
			eph, err := cmd.Flags().GetBool("ephemeral")
			if err != nil {
				t.Fatalf("flag --ephemeral: %v", err)
			}
			if !eph {
				t.Errorf("agent %s must default --ephemeral to true", name)
			}
		})
	}
}

func TestAgentEphemeral_ExplicitFalseWins(t *testing.T) {
	for _, name := range []string{"forward"} {
		t.Run(name, func(t *testing.T) {
			cmd := findCommand(t, agentCommand(t), name)
			if err := cmd.Flags().Set("ephemeral", "false"); err != nil {
				t.Fatal(err)
			}
			if err := cmd.PreRunE(cmd, nil); err != nil {
				t.Fatalf("PreRunE: %v", err)
			}
			eph, _ := cmd.Flags().GetBool("ephemeral")
			if eph {
				t.Errorf("agent %s explicit --ephemeral=false must survive default", name)
			}
		})
	}
}

// An explicit value still wins, so a human can opt back into the prompts.
func TestAgentDefaults_DoNotOverrideExplicitFlags(t *testing.T) {
	cmd := findCommand(t, agentCommand(t), "destroy")
	if err := cmd.Flags().Set(flagNoInteractive, "false"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.PreRunE(cmd, nil); err != nil {
		t.Fatalf("PreRunE: %v", err)
	}
	if !interactiveFlag(cmd) {
		t.Error("an explicit --no-interactive=false must survive the agent default")
	}
}

// 'create' is generate + build + up, so it defaults to non-interactive and supports --no-up.
func TestAgentCreate_ForcesTheFullFlow(t *testing.T) {
	cmd := findCommand(t, agentCommand(t), "create")
	if err := cmd.PreRunE(cmd, nil); err != nil {
		t.Fatalf("PreRunE: %v", err)
	}
	if interactiveFlag(cmd) {
		t.Error("agent create must default to non-interactive")
	}
	if cmd.Flags().Lookup(flagNoUp) == nil {
		t.Errorf("agent create is missing --%s", flagNoUp)
	}
}

func TestAgentCreate_KeepsGenerateFlagsAndOmitsNoise(t *testing.T) {
	cmd := findCommand(t, agentCommand(t), "create")

	// The flags an agent actually composes a project from must be present.
	for _, name := range []string{flagModules, flagServices, flagPorts, flagVolumes, flagProfile, flagMode, flagSkills, flagScript, flagWorkspace} {
		if cmd.Flags().Lookup(name) == nil {
			t.Errorf("agent create is missing --%s", name)
		}
	}
	// Irrelevant or pruned flags must be omitted entirely rather than registered/hidden.
	for _, name := range []string{"with", "service", "skill", "temporal", "name", "expose-all", flagVersion, "preset", "non-interactive", flagForcePrompt, "no-build", "force", "build"} {
		if f := cmd.Flags().Lookup(name); f != nil {
			t.Errorf("--%s should not be registered on agent create", name)
		}
	}
}

func TestAgentRun_Flags(t *testing.T) {
	cmd := findCommand(t, agentCommand(t), "run")

	for _, name := range []string{"profile", "name", "volumes", "ports", "expose-all", "shared-volumes", "registry"} {
		if cmd.Flags().Lookup(name) == nil {
			t.Errorf("agent run is missing flag --%s", name)
		}
	}
}

func TestAgentRun_Execution(t *testing.T) {
	cmd := findCommand(t, agentCommand(t), "run")
	if err := cmd.Flags().Set("profile", "nodejs"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Flags().Set("name", "dc-test-temporal"); err != nil {
		t.Fatal(err)
	}

	runner := &buildStatusRunner{buildStatus: 0}
	docker.SetRunner(runner)
	docker.ResetDockerCache()
	t.Cleanup(func() {
		docker.ResetRunner()
		docker.ResetDockerCache()
	})

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("agent run: %v", err)
	}
}

// 'shell' with no command opens a login shell; for an unattended agent that is
// a hang, so the facade refuses it up front.
func TestAgentExec_RequiresACommand(t *testing.T) {
	cmd := findCommand(t, agentCommand(t), "exec")

	err := cmd.Args(cmd, nil)
	if err == nil {
		t.Fatal("expected agent exec to reject an empty command")
	}
	if !strings.Contains(err.Error(), "requires a command") {
		t.Errorf("error = %q, want it to say a command is required", err)
	}
	if err := cmd.Args(cmd, []string{"go", "version"}); err != nil {
		t.Errorf("a command must be accepted: %v", err)
	}
}

// A command run through the facade must land as devuser: root would leave
// root-owned files in the bind-mounted project directory on the host.
func TestAgentExec_RunsAsDevuser(t *testing.T) {
	cmd := findCommand(t, agentCommand(t), "exec")
	if err := cmd.PreRunE(cmd, []string{"go", "version"}); err != nil {
		t.Fatalf("PreRunE: %v", err)
	}
	user, _ := cmd.Flags().GetString("user")
	if user != sshdefaults.User {
		t.Errorf("agent exec user = %q, want %q", user, sshdefaults.User)
	}
}

// Containers without a devuser (a database) and anything genuinely needing root
// stay reachable by naming the user explicitly.
func TestAgentExec_ExplicitUserWins(t *testing.T) {
	for _, want := range []string{"root", "postgres"} {
		t.Run(want, func(t *testing.T) {
			cmd := findCommand(t, agentCommand(t), "exec")
			if err := cmd.Flags().Set("user", want); err != nil {
				t.Fatal(err)
			}
			if err := cmd.PreRunE(cmd, []string{"psql"}); err != nil {
				t.Fatalf("PreRunE: %v", err)
			}
			if got, _ := cmd.Flags().GetString("user"); got != want {
				t.Errorf("agent exec user = %q, want the explicit %q", got, want)
			}
		})
	}
}

// The facade takes the devuser trade; the human command keeps its own, where an
// explicit command leaves --user alone so it still works against a container
// that has no devuser.
func TestShell_KeepsItsOwnUserSemantics(t *testing.T) {
	root := NewRootCommand("test")
	accessCmd := findCommand(t, root, "access")
	cmd := findCommand(t, accessCmd, "shell")
	if cmd.PreRunE != nil {
		t.Error("shell must not inherit the agent facade's defaults")
	}
	if user, _ := cmd.Flags().GetString("user"); user != "" {
		t.Errorf("shell --user default = %q, want empty", user)
	}
	if got, _ := shellInteractiveDefaults("", "", false, false, true); got != "" {
		t.Errorf("shell with a command must not default the user, got %q", got)
	}
}

// -w is registered in addShellFlags, so the facade inherits it, and 'agent exec'
// turns it on by default for the project's devcontainer.
func TestAgentExec_InheritsWorkdir(t *testing.T) {
	cmd := findCommand(t, agentCommand(t), "exec")

	f := cmd.Flags().Lookup("workdir")
	if f == nil {
		t.Fatal("agent exec is missing --workdir")
	}
	if f.Shorthand != "w" {
		t.Errorf("--workdir shorthand = %q, want %q", f.Shorthand, "w")
	}
	if f.Value.Type() != "bool" {
		t.Errorf("--workdir is %s, want bool", f.Value.Type())
	}
}

// The flag is a boolean, so the path it resolves to is the piece that has to be
// right: the current project's in-container mount, never a bare /workspace.
func TestShellWorkdir_ResolvesTheProjectMount(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my-proj")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	root := NewRootCommand("test")
	accessCmd := findCommand(t, root, "access")
	cmd := findCommand(t, accessCmd, "shell")

	got, err := shellWorkdir(cmd)
	if err != nil {
		t.Fatalf("shellWorkdir: %v", err)
	}
	if got != "" {
		t.Errorf("workdir with the flag off = %q, want empty (Docker's own default)", got)
	}

	if err := cmd.Flags().Set("workdir", "true"); err != nil {
		t.Fatal(err)
	}
	got, err = shellWorkdir(cmd)
	if err != nil {
		t.Fatalf("shellWorkdir: %v", err)
	}
	if want := types.WorkspaceDir("my-proj"); got != want {
		t.Errorf("workdir = %q, want %q", got, want)
	}
}

func TestJSONFlags(t *testing.T) {
	if findCommand(t, agentCommand(t), "cli-info").Flags().Lookup("json") == nil {
		t.Error("agent cli-info is missing --json")
	}
	root := NewRootCommand("test")
	if findCommand(t, findCommand(t, root, "access"), "files").Flags().Lookup("json") == nil {
		t.Error("access files is missing --json")
	}
	inspect := findCommand(t, root, "inspect")
	for _, name := range []string{"status", "context"} {
		if findCommand(t, inspect, name).Flags().Lookup("json") == nil {
			t.Errorf("inspect %s is missing --json", name)
		}
	}
}

// 'agent list' was a clone of 'access files' with --json; the facade keeps only
// commands whose defaults differ from the human ones.
// The facade keeps only commands whose agent defaults change behaviour; a
// clone that differs by --no-interactive alone is noise (D36).
func TestAgentHasNoClones(t *testing.T) {
	replacements := map[string]string{
		"list": "access files --json",
		"ssh":  "access ssh --no-interactive",
	}
	for _, c := range agentCommand(t).Commands() {
		if use, ok := replacements[c.Name()]; ok {
			t.Errorf("agent %s must not come back; use '%s'", c.Name(), use)
		}
	}
}

// The facade's exec runs in the project's workspace mount unless told
// otherwise, but not against another container, which has no such directory.
func TestAgentExec_DefaultsToTheWorkspaceOnlyForTheDevcontainer(t *testing.T) {
	cases := []struct {
		name string
		set  map[string]string
		want bool
	}{
		{"project devcontainer", nil, true},
		{"explicit opt-out", map[string]string{"workdir": "false"}, false},
		{"other container", map[string]string{"container": "app-postgres"}, false},
		{"empty container falls back to the devcontainer", map[string]string{"container": ""}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmd := findCommand(t, agentCommand(t), "exec")
			resetFlags(t, cmd)
			for k, v := range c.set {
				if err := cmd.Flags().Set(k, v); err != nil {
					t.Fatal(err)
				}
			}
			if err := cmd.PreRunE(cmd, []string{"go", "version"}); err != nil {
				t.Fatalf("PreRunE: %v", err)
			}
			if got, _ := cmd.Flags().GetBool("workdir"); got != c.want {
				t.Errorf("workdir = %v, want %v", got, c.want)
			}
		})
	}
}

func TestAgentDestroy_Flags(t *testing.T) {
	cmd := findCommand(t, agentCommand(t), "destroy")
	for _, name := range []string{"yes", "dry-run", "container", flagNoInteractive} {
		if cmd.Flags().Lookup(name) == nil {
			t.Errorf("agent destroy is missing --%s", name)
		}
	}
	if cmd.Flags().Lookup("all") != nil {
		t.Error("agent destroy must not sweep the whole machine; that is 'system clean all'")
	}
}

// The human commands keep every flag. These assert the originals kept every flag
// and gained the appropriate flags.
func TestExtractedFlagHelpers_KeepTheOriginalFlags(t *testing.T) {
	root := NewRootCommand("test")
	cases := []struct {
		parent  string
		command string
		flags   []string
	}{
		{"access", "ssh", []string{"yes", flagNoInteractive, "container", "setup", "key", "user", "forward", "ports", "ephemeral"}},
		{"access", "shell", []string{"user", "type", "no-tty", "workdir", "container"}},
		{"access", "forward", []string{"alias", "service", "reverse", flagNoInteractive, "ephemeral", "container", "key", "user"}},
		{"access", "copy", []string{"container", "asset"}},
		{"access", "files", []string{"all", "long", "container"}},
		{"inspect", "context", []string{"container", "json"}},
	}
	for _, c := range cases {
		t.Run(c.parent+"/"+c.command, func(t *testing.T) {
			parent := findCommand(t, root, c.parent)
			cmd := findCommand(t, parent, c.command)
			for _, name := range c.flags {
				if cmd.Flags().Lookup(name) == nil {
					t.Errorf("%s %s lost its --%s flag", c.parent, c.command, name)
				}
			}
		})
	}
}

// Both directions must be reachable from the agent facade too: runPortForward
// reads --reverse, so 'agent forward' has to register it or the flag silently
// does nothing there.
func TestAgentForward_RegistersReverse(t *testing.T) {
	cmd := findCommand(t, agentCommand(t), "forward")
	if cmd.Flags().Lookup("reverse") == nil {
		t.Error("agent forward must register --reverse")
	}
}

// Flags that make no sense for an unattended agent are omitted entirely from the
// agent facade subcommands.
func TestAgentPrunedFlags_AreNotRegistered(t *testing.T) {
	agent := agentCommand(t)
	cases := []struct {
		command string
		pruned  []string
	}{
		{"exec", []string{"type"}},
		{"forward", []string{"non-interactive"}},
	}
	for _, c := range cases {
		t.Run(c.command, func(t *testing.T) {
			cmd := findCommand(t, agent, c.command)
			for _, name := range c.pruned {
				if cmd.Flags().Lookup(name) != nil {
					t.Errorf("agent %s should not have --%s registered", c.command, name)
				}
			}
		})
	}
}

// Completion is registered through the same helpers, so the agent wrappers get
// it for free — but only if the helpers really carry it.
func TestAgentWrappers_KeepFlagCompletion(t *testing.T) {
	agent := agentCommand(t)
	cases := []struct {
		command string
		flag    string
	}{
		{"exec", "user"},
		{"forward", "alias"},
	}
	for _, c := range cases {
		t.Run(c.command+"/"+c.flag, func(t *testing.T) {
			cmd := findCommand(t, agent, c.command)
			if _, ok := cmd.GetFlagCompletionFunc(c.flag); !ok {
				t.Errorf("agent %s --%s lost its completion", c.command, c.flag)
			}
		})
	}
}

func TestAgentDirEntries_MarkDirectories(t *testing.T) {
	cases := []struct {
		in   string
		want types.DirEntry
	}{
		{"src/", types.DirEntry{Name: "src", Dir: true}},
		{"main.go", types.DirEntry{Name: "main.go", Dir: false}},
		{".config/", types.DirEntry{Name: ".config", Dir: true}},
	}
	for _, c := range cases {
		got := types.DirEntry{
			Name: strings.TrimSuffix(c.in, "/"),
			Dir:  strings.HasSuffix(c.in, "/"),
		}
		if got != c.want {
			t.Errorf("entry(%q) = %+v, want %+v", c.in, got, c.want)
		}
	}
}

// The facade is additive: the human commands it wraps stay available under their canonical domains.
func TestAgentGroup_DoesNotReplaceTheHumanCommands(t *testing.T) {
	root := NewRootCommand("test")
	checks := []struct {
		parent  string
		command string
	}{
		{"access", "ssh"},
		{"access", "shell"},
		{"access", "forward"},
		{"access", "copy"},
		{"access", "files"},
		{"workspace", "destroy"},
		{"system", "clean"},
	}
	for _, check := range checks {
		parent := findCommand(t, root, check.parent)
		_ = findCommand(t, parent, check.command)
	}
	if !slices.Contains(agentSubcommands, "destroy") {
		t.Error("agentSubcommands drifted from the documented set")
	}
}

// An agent calling 'agent exec' from a pipeline has no terminal on stdin, and
// docker rejects `exec -t` there; the TTY must be dropped without needing -T.
func TestNeedsNoTTY(t *testing.T) {
	cases := []struct {
		name          string
		flag          bool
		stdinTerminal bool
		want          bool
	}{
		{"terminal, no flag keeps the TTY", false, true, false},
		{"terminal, -T drops it", true, true, true},
		{"no terminal drops it without -T", false, false, true},
		{"no terminal with -T drops it", true, false, true},
	}
	for _, c := range cases {
		if got := needsNoTTY(c.flag, c.stdinTerminal); got != c.want {
			t.Errorf("%s: needsNoTTY(%v, %v) = %v, want %v", c.name, c.flag, c.stdinTerminal, got, c.want)
		}
	}
}

func TestAgentDestroy_ContainerDryRunRemovesNothing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cmd := findCommand(t, agentCommand(t), "destroy")
	for flag, value := range map[string]string{"container": "dc-scratch", "dry-run": "true", "yes": "true"} {
		if err := cmd.Flags().Set(flag, value); err != nil {
			t.Fatal(err)
		}
	}

	runner := &buildStatusRunner{}
	docker.SetRunner(runner)
	docker.ResetDockerCache()
	t.Cleanup(func() {
		docker.ResetRunner()
		docker.ResetDockerCache()
	})

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("agent destroy --container --dry-run: %v", err)
	}
	for _, call := range runner.calls {
		if slices.Contains(call, "stop") || slices.Contains(call, "rm") {
			t.Errorf("dry run ran a destructive docker call: %v", call)
		}
	}
}

func TestAgentDestroy_ContainerDryRunAllowedWithoutYes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cmd := findCommand(t, agentCommand(t), "destroy")
	for flag, value := range map[string]string{"container": "dc-scratch", "dry-run": "true", flagNoInteractive: "true"} {
		if err := cmd.Flags().Set(flag, value); err != nil {
			t.Fatal(err)
		}
	}

	runner := &buildStatusRunner{}
	docker.SetRunner(runner)
	docker.ResetDockerCache()
	t.Cleanup(func() {
		docker.ResetRunner()
		docker.ResetDockerCache()
	})

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("expected a dry run without --yes to succeed, got: %v", err)
	}
}

// agent forward used to set --ephemeral=true, which marks the flag as passed,
// so '--alias foo' was rejected as conflicting with a flag the caller never gave.
func TestAgentForward_AliasAloneIsAccepted(t *testing.T) {
	cmd := findCommand(t, agentCommand(t), "forward")
	resetFlags(t, cmd)
	if err := cmd.Flags().Set("alias", "myws"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.PreRunE(cmd, []string{"3000"}); err != nil {
		t.Fatalf("PreRunE: %v", err)
	}
	ephemeral, alias, err := resolveForwardEphemeral(cmd)
	if err != nil || ephemeral || alias != "myws" {
		t.Errorf("got ephemeral=%v alias=%q err=%v, want the alias honoured", ephemeral, alias, err)
	}
}
