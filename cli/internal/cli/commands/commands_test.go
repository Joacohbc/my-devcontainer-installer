package commands

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/log"
	"github.com/goccy/go-yaml"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/cli/logger"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/cli/pick"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/assets"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/docker"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/sshdefaults"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
	"unicode"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func TestNewRootCommand_RegistersAllSubcommands(t *testing.T) {
	root := NewRootCommand("test")
	want := []string{
		"workspace", "container", "access", "inspect", "profile", "image", "config", "agent",
	}
	have := map[string]bool{}
	for _, c := range root.Commands() {
		have[c.Name()] = true
	}
	for _, name := range want {
		if !have[name] {
			t.Errorf("expected subcommand %q to be registered at root", name)
		}
	}

	legacyFlat := []string{
		"ssh", "clean", "port-forward", "forward", "down", "destroy",
		"start", "stop", "restart", "update", "upgrade-cli", "shell", "logs",
		"copy", "up", "status", "ls", "info", "network", "context", "compose",
		"route", "init", "run",
	}
	for _, name := range legacyFlat {
		if have[name] {
			t.Errorf("legacy flat command %q should NOT be registered at root", name)
		}
	}
}

func TestCLIParadigmInvariants(t *testing.T) {
	root := NewRootCommand("test")

	// 1. Top-level boundary:
	// Root command only registers the 7 canonical resource domains (workspace, container,
	// access, inspect, profile, image, config), the agent facade,
	// plus Cobra built-ins (help, completion).
	allowedTopLevel := map[string]bool{
		"workspace":  true,
		"container":  true,
		"access":     true,
		"inspect":    true,
		"profile":    true,
		"image":      true,
		"config":     true,
		"agent":      true,
		"help":       true,
		"completion": true,
	}
	for _, c := range root.Commands() {
		if !allowedTopLevel[c.Name()] {
			t.Errorf("top-level command %q violates canonical domain boundary (workspace, container, access, inspect, profile, image, config, agent)", c.Name())
		}
	}

	bannedFlags := []string{
		"preset",
		"non-interactive",
		"no-build",
		"service",
		"skill",
		"with",
		"setup-external",
		"temporal",
	}

	reservedShorthands := map[string]string{
		"c": "container",
		"y": "yes",
		"a": "all",
		"f": "follow",
		"w": "workdir",
		"v": "volumes",
	}

	var checkCommand func(cmd *cobra.Command)
	checkCommand = func(cmd *cobra.Command) {
		if cmd.Name() == "help" || cmd.Name() == "completion" {
			return
		}

		// 2. Zero command aliases
		if len(cmd.Aliases) > 0 {
			t.Errorf("command %q has aliases %v; expected zero aliases across entire tree", cmd.CommandPath(), cmd.Aliases)
		}

		// 3. Non-empty Short description: capitalized and without trailing period
		short := strings.TrimSpace(cmd.Short)
		if short == "" {
			t.Errorf("command %q has empty Short description", cmd.CommandPath())
		} else {
			firstRune := []rune(short)[0]
			if !unicode.IsUpper(firstRune) {
				t.Errorf("command %q Short %q must be capitalized", cmd.CommandPath(), short)
			}
			if strings.HasSuffix(short, ".") {
				t.Errorf("command %q Short %q must not end with a period", cmd.CommandPath(), short)
			}
		}

		// 4. Banned / eliminated flag names
		for _, banned := range bannedFlags {
			// Exempt legitimate single-entity selector / target parameters on specific non-generation commands:
			// --service on 'forward' specifies a target compose service host for port forwarding.
			// --skill on 'config skill add' selects a specific skill from a multi-skill repository.
			if banned == "service" && cmd.Name() == "forward" {
				continue
			}
			if banned == "skill" && cmd.Name() == "add" && cmd.Parent() != nil && cmd.Parent().Name() == "skill" {
				continue
			}

			if cmd.Flags().Lookup(banned) != nil {
				t.Errorf("command %q registers banned flag --%s", cmd.CommandPath(), banned)
			}
		}

		// 5. Reserved shorthands: must map to their canonical long flag name
		cmd.Flags().VisitAll(func(f *pflag.Flag) {
			if f.Shorthand != "" {
				if expectedLong, isReserved := reservedShorthands[f.Shorthand]; isReserved {
					if f.Name != expectedLong {
						t.Errorf("command %q shorthand -%s maps to --%s; must only map to --%s",
							cmd.CommandPath(), f.Shorthand, f.Name, expectedLong)
					}
				}
				if f.Shorthand == "v" && f.Name == "version" {
					t.Errorf("command %q flag --version must not use shorthand -v (reserved for --volumes)", cmd.CommandPath())
				}
			}
		})

		for _, sub := range cmd.Commands() {
			checkCommand(sub)
		}
	}

	checkCommand(root)
}

func TestComposeCommand_Passthrough(t *testing.T) {
	root := NewRootCommand("test")
	wsCmd := findSubcommand(root, "workspace")
	if wsCmd == nil {
		t.Fatal("workspace command not registered")
	}
	compose := findSubcommand(wsCmd, "compose")
	if compose == nil {
		t.Fatal("compose command not registered under workspace")
	}
	if len(compose.Aliases) > 0 {
		t.Errorf("expected compose to have zero aliases, got %v", compose.Aliases)
	}
	// Flag parsing must be disabled so tokens like "-it" reach docker compose
	// instead of being consumed (and rejected) by cobra.
	if !compose.DisableFlagParsing {
		t.Error("expected compose to disable flag parsing for passthrough")
	}
}

func TestProjectRoot(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"plain project dir", "/projects/app", "/projects/app"},
		{"inside build dir", "/projects/app/.dc_app/build", "/projects/app"},
		{"inside project dir root", "/projects/app/.dc_app", "/projects/app"},
		{"deeper under build", "/projects/app/.dc_app/build/scripts", "/projects/app"},
		{"workspace with dashes", "/projects/app/.dc_my-ws/build", "/projects/app"},
		{"bare .dc_ prefix is not a build segment", "/projects/app/.dc_", "/projects/app/.dc_"},
		{"unrelated dotdir untouched", "/projects/app/.docker/build", "/projects/app/.docker/build"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := projectRoot(c.in); got != c.want {
				t.Errorf("projectRoot(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestCompleteComposeArgs(t *testing.T) {
	// First positional token → compose verbs, prefix-filtered.
	verbs, dir := completeComposeArgs(nil, nil, "ex")
	if dir != cobra.ShellCompDirectiveNoFileComp {
		t.Errorf("directive = %v, want NoFileComp", dir)
	}
	if len(verbs) != 1 || !strings.HasPrefix(verbs[0], "exec\t") {
		t.Errorf("prefix 'ex' should complete to exec; got %v", verbs)
	}

	// Later tokens → the project's compose service keys (not container names).
	tempDir := t.TempDir()
	t.Chdir(tempDir)
	workspace := resolveWorkspace(tempDir)
	wsDir := filepath.Join(tempDir, ".dc_"+workspace, "build")
	if err := os.MkdirAll(wsDir, 0755); err != nil {
		t.Fatal(err)
	}
	doc := "services:\n  postgres:\n    image: postgres\n  redis:\n    image: redis\n"
	if err := os.WriteFile(filepath.Join(wsDir, "docker-compose.yml"), []byte(doc), 0644); err != nil {
		t.Fatal(err)
	}

	svcs, dir := completeComposeArgs(nil, []string{"exec"}, "")
	if dir != cobra.ShellCompDirectiveNoFileComp {
		t.Errorf("directive = %v, want NoFileComp", dir)
	}
	if !slices.Equal(svcs, []string{"postgres", "redis"}) {
		t.Errorf("service completion = %v, want [postgres redis]", svcs)
	}

	// Service names are prefix-filtered too.
	filtered, _ := completeComposeArgs(nil, []string{"logs"}, "re")
	if !slices.Equal(filtered, []string{"redis"}) {
		t.Errorf("prefix 're' = %v, want [redis]", filtered)
	}
}

func TestCleanSubcommands_ZeroAliases(t *testing.T) {
	root := NewRootCommand("test")
	cfgCmd := findSubcommand(root, "config")
	if cfgCmd == nil {
		t.Fatal("config command not registered")
	}
	clean := findSubcommand(cfgCmd, "clean")
	if clean == nil {
		t.Fatal("clean command not registered under config")
	}

	for _, sub := range clean.Commands() {
		if len(sub.Aliases) > 0 {
			t.Errorf("clean subcommand %q must have zero aliases, got %v", sub.Name(), sub.Aliases)
		}
	}
}

func TestCleanCommands_AcceptArgsAndComplete(t *testing.T) {
	root := NewRootCommand("test")
	cfgCmd := findSubcommand(root, "config")
	if cfgCmd == nil {
		t.Fatal("config command not registered")
	}
	clean := findSubcommand(cfgCmd, "clean")
	if clean == nil {
		t.Fatal("clean command not registered under config")
	}

	byName := map[string]*cobra.Command{}
	for _, c := range clean.Commands() {
		byName[c.Name()] = c
	}

	for _, name := range []string{"containers", "images"} {
		cmd := byName[name]
		if cmd == nil {
			t.Fatalf("clean subcommand %q not registered", name)
		}
		if cmd.Args != nil {
			if err := cmd.Args(cmd, []string{"some-name"}); err != nil {
				t.Errorf("clean %s should accept a positional arg: %v", name, err)
			}
		}
		if cmd.ValidArgsFunction == nil {
			t.Errorf("clean %s should register positional-arg completion", name)
		}
	}
}

func TestCleanCommand_HasResourceSubcommands(t *testing.T) {
	root := NewRootCommand("test")
	cfgCmd := findSubcommand(root, "config")
	if cfgCmd == nil {
		t.Fatal("config command not registered")
	}
	clean := findSubcommand(cfgCmd, "clean")
	if clean == nil {
		t.Fatal("clean command not registered under config")
	}
	have := map[string]bool{}
	for _, c := range clean.Commands() {
		have[c.Name()] = true
	}
	for _, name := range []string{"catalog", "containers", "images", "ssh", "networks", "volumes", "all"} {
		if !have[name] {
			t.Errorf("expected clean subcommand %q", name)
		}
	}
}

func TestNetworkCommand_HasConnectAndDisconnect(t *testing.T) {
	root := NewRootCommand("test")
	accessCmd := findSubcommand(root, "access")
	if accessCmd == nil {
		t.Fatal("access command not registered")
	}
	network := findSubcommand(accessCmd, "network")
	if network == nil {
		t.Fatal("network command not registered under access")
	}
	have := map[string]*cobra.Command{}
	for _, c := range network.Commands() {
		have[c.Name()] = c
	}
	for _, name := range []string{"connect", "disconnect"} {
		sub := have[name]
		if sub == nil {
			t.Errorf("expected network subcommand %q", name)
			continue
		}
		if err := sub.Args(sub, nil); err == nil {
			t.Errorf("network %s should require at least one container argument", name)
		}
	}
	if have["connect"].Flags().Lookup("alias") == nil {
		t.Error("network connect missing --alias flag")
	}
	if have["disconnect"].Flags().Lookup("alias") != nil {
		t.Error("network disconnect should not have an --alias flag")
	}
}

func TestCleanAndSubcommands_HaveAllFlag(t *testing.T) {
	root := NewRootCommand("test")
	cfgCmd := findSubcommand(root, "config")
	if cfgCmd == nil {
		t.Fatal("config command not registered")
	}
	clean := findSubcommand(cfgCmd, "clean")
	if clean == nil {
		t.Fatal("clean command not registered under config")
	}
	if clean.Flags().Lookup("include-active") == nil {
		t.Error("expected clean command to have --include-active flag")
	}
	if clean.Flags().Lookup("all") != nil {
		t.Error("expected clean command NOT to have --all flag (renamed to --include-active)")
	}

	byName := map[string]*cobra.Command{}
	for _, c := range clean.Commands() {
		byName[c.Name()] = c
	}

	for _, name := range []string{"containers", "images", "networks", "volumes", "all"} {
		sub := byName[name]
		if sub == nil {
			t.Errorf("clean subcommand %q not registered", name)
			continue
		}
		if sub.Flags().Lookup("include-active") == nil {
			t.Errorf("expected clean subcommand %q to have --include-active flag", name)
		}
		if sub.Flags().Lookup("all") != nil {
			t.Errorf("expected clean subcommand %q NOT to have --all flag", name)
		}
	}
}

func TestRootCommand_HasGenerateFlags(t *testing.T) {
	root := NewRootCommand("test")
	for _, name := range []string{"mode", "profile", "modules", "services", "skills", "image", "workspace", "force", "build", "version"} {
		if root.Flags().Lookup(name) == nil {
			t.Errorf("expected root flag --%s", name)
		}
	}
	for _, name := range []string{"with", "service", "skill", "no-build", "preset", "non-interactive"} {
		if root.Flags().Lookup(name) != nil {
			t.Errorf("expected root flag --%s to be permanently removed per D4", name)
		}
	}
}

func TestParseGenFlags_PluralCSVFlags(t *testing.T) {
	cmd := &cobra.Command{Use: "generate"}
	addGenerateFlags(cmd)
	if err := cmd.ParseFlags([]string{
		"--modules", "nodejs,golang",
		"--services", "postgres,redis",
		"--skills", "agent-browser",
	}); err != nil {
		t.Fatalf("ParseFlags: %v", err)
	}
	flags, err := parseGenFlags(cmd)
	if err != nil {
		t.Fatalf("parseGenFlags: %v", err)
	}
	if !slices.Equal(flags.withModules, []string{"nodejs", "golang"}) {
		t.Errorf("modules = %v, want [nodejs golang]", flags.withModules)
	}
	if !slices.Equal(flags.services, []string{"postgres", "redis"}) {
		t.Errorf("services = %v, want [postgres redis]", flags.services)
	}
	if len(flags.skills) != 1 || flags.skills[0] != types.SkillAgentBrowser {
		t.Errorf("skills = %v, want [agent-browser]", flags.skills)
	}
}

func TestCleanSshCommand_Flags(t *testing.T) {
	root := NewRootCommand("test")
	cfgCmd := findSubcommand(root, "config")
	if cfgCmd == nil {
		t.Fatal("config command not registered")
	}
	clean := findSubcommand(cfgCmd, "clean")
	if clean == nil {
		t.Fatal("clean command not registered under config")
	}
	var sshSub *cobra.Command
	for _, c := range clean.Commands() {
		if c.Name() == "ssh" {
			sshSub = c
			break
		}
	}
	if sshSub == nil {
		t.Fatal("clean ssh subcommand not registered")
	}
	for _, name := range []string{"dry-run", "yes", "no-interactive"} {
		if sshSub.Flags().Lookup(name) == nil {
			t.Errorf("expected clean ssh flag --%s", name)
		}
	}
}

func TestParseGenFlags_Ports(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		wantNil bool
		want    []string
	}{
		{name: "unset", args: nil, wantNil: true},
		{name: "none", args: []string{"--ports", "none"}, want: []string{}},
		{name: "empty", args: []string{"--ports", ""}, want: []string{}},
		{name: "list", args: []string{"--ports", "8080:80, 5432:5432"}, want: []string{"8080:80", "5432:5432"}},
		{name: "explicit-ip", args: []string{"--ports", "0.0.0.0:8080:80"}, want: []string{"0.0.0.0:8080:80"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := &cobra.Command{Use: "generate"}
			addGenerateFlags(cmd)
			if err := cmd.ParseFlags(tc.args); err != nil {
				t.Fatalf("ParseFlags: %v", err)
			}
			flags, err := parseGenFlags(cmd)
			if err != nil {
				t.Fatalf("parseGenFlags: %v", err)
			}
			if tc.wantNil {
				if flags.ports != nil {
					t.Errorf("expected nil ports, got %v", *flags.ports)
				}
				return
			}
			if flags.ports == nil {
				t.Fatalf("expected non-nil ports for args %v", tc.args)
			}
			if len(*flags.ports) != len(tc.want) {
				t.Fatalf("ports = %v, want %v", *flags.ports, tc.want)
			}
			for i := range tc.want {
				if (*flags.ports)[i] != tc.want[i] {
					t.Errorf("ports[%d] = %q, want %q", i, (*flags.ports)[i], tc.want[i])
				}
			}
		})
	}
}

func TestCleanupTips_CommandRemoved(t *testing.T) {
	root := NewRootCommand("test")
	for _, c := range root.Commands() {
		if c.Name() == "cleanup-tips" {
			t.Errorf("cleanup-tips should no longer be registered on root")
		}
	}
}

func TestParseGenFlags_Volumes(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		wantNil bool
		want    []string
	}{
		{name: "unset", args: nil, wantNil: true},
		{name: "none", args: []string{"--volumes", "none"}, want: []string{}},
		{name: "empty", args: []string{"--volumes", ""}, want: []string{}},
		{name: "list", args: []string{"--volumes", "myvol:/data, ./cache:/cache"}, want: []string{"myvol:/data", "./cache:/cache"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := &cobra.Command{Use: "generate"}
			addGenerateFlags(cmd)
			if err := cmd.ParseFlags(tc.args); err != nil {
				t.Fatalf("ParseFlags: %v", err)
			}
			flags, err := parseGenFlags(cmd)
			if err != nil {
				t.Fatalf("parseGenFlags: %v", err)
			}
			if tc.wantNil {
				if flags.volumes != nil {
					t.Errorf("expected nil volumes, got %v", *flags.volumes)
				}
				return
			}
			if flags.volumes == nil {
				t.Fatalf("expected non-nil volumes for args %v", tc.args)
			}
			if len(*flags.volumes) != len(tc.want) {
				t.Fatalf("volumes = %v, want %v", *flags.volumes, tc.want)
			}
			for i := range tc.want {
				if (*flags.volumes)[i] != tc.want[i] {
					t.Errorf("volumes[%d] = %q, want %q", i, (*flags.volumes)[i], tc.want[i])
				}
			}
		})
	}
}

func TestParseGenFlags_SharedVolumes(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		wantNil bool
		want    []string
	}{
		{name: "unset", args: nil, wantNil: true},
		{name: "explicit-list", args: []string{"--shared-volumes=java,claude-code"}, want: []string{"java", "claude-code"}},
		{name: "none-clears", args: []string{"--shared-volumes=none"}, want: []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := &cobra.Command{Use: "generate"}
			addGenerateFlags(cmd)
			if err := cmd.ParseFlags(tc.args); err != nil {
				t.Fatalf("ParseFlags: %v", err)
			}
			flags, err := parseGenFlags(cmd)
			if err != nil {
				t.Fatalf("parseGenFlags: %v", err)
			}
			if tc.wantNil {
				if flags.sharedVolumes != nil {
					t.Errorf("expected nil sharedVolumes, got %v", *flags.sharedVolumes)
				}
				return
			}
			if flags.sharedVolumes == nil {
				t.Fatalf("expected non-nil sharedVolumes for args %v", tc.args)
			}
			if !slices.Equal(*flags.sharedVolumes, tc.want) {
				t.Errorf("sharedVolumes = %v, want %v", *flags.sharedVolumes, tc.want)
			}
		})
	}
}

func TestRunCommand_HasSharedVolumesFlag(t *testing.T) {
	cmd := newRunCommand()
	if cmd.Flags().Lookup(flagSharedVolumes) == nil {
		t.Errorf("expected run --%s flag", flagSharedVolumes)
	}
}

func TestRunCommand_HasNoCopyAIScriptsFlag(t *testing.T) {
	cmd := newRunCommand()
	if cmd.Flags().Lookup("copy-ai-scripts") != nil {
		t.Error("run --copy-ai-scripts flag must not exist")
	}
}

func TestResolveRunAIScripts_NonInteractiveCopiesNothing(t *testing.T) {
	names, err := resolveRunAIScripts(false)
	if err != nil {
		t.Fatalf("resolveRunAIScripts: %v", err)
	}
	if names != nil {
		t.Errorf("expected no scripts non-interactively, got %v", names)
	}
}

func TestRunCommand_HasProfileFlag(t *testing.T) {
	cmd := newRunCommand()
	if cmd.Flags().Lookup("profile") == nil {
		t.Error("expected run --profile flag")
	}
	if cmd.Flags().Lookup("variant") != nil {
		t.Error("--variant was removed, not just deprecated; expected no such flag")
	}
}

// writeLocalOnlyUserProfile installs a user profile, which never has a
// published image, so tests have a real local-only profile to reject.
func writeLocalOnlyUserProfile(t *testing.T, id string) {
	t.Helper()
	configDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configDir)
	dir := filepath.Join(configDir, "devcontainer-cli", "profiles", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "id: " + id + "\nmodules:\n  - sqlite\n"
	if err := os.WriteFile(filepath.Join(dir, "profile.yml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
}

// resolveRunProfile must reject a [local]-only profile (nothing published to
// pull) and "ssh" (the retired full image CI no longer publishes), and accept
// "base", the bare published variant.
func TestResolveRunProfile_RejectsLocalOnlyAndSSH(t *testing.T) {
	writeLocalOnlyUserProfile(t, "local-only")

	for _, id := range []string{"local-only", "ssh"} {
		cmd := newRunCommand()
		if err := cmd.Flags().Set("profile", id); err != nil {
			t.Fatal(err)
		}
		if _, err := resolveRunProfile(cmd, console); err == nil {
			t.Errorf("expected an error for --profile %s", id)
		}
	}

	cmd := newRunCommand()
	if err := cmd.Flags().Set("profile", "base"); err != nil {
		t.Fatal(err)
	}
	got, err := resolveRunProfile(cmd, console)
	if err != nil {
		t.Fatalf("resolveRunProfile: %v", err)
	}
	if got != "base" {
		t.Errorf("got %q, want base", got)
	}
}

// Every --profile value 'run' offers for completion must be a published
// variant, so completion never suggests an image CI does not build.
func TestProfileIDsRemoteOnlyAreRemoteVariants(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ids := profileIDs(true)
	if len(ids) == 0 {
		t.Fatal("expected at least one published variant")
	}
	for _, id := range ids {
		if !slices.Contains(types.RemoteVariants, id) {
			t.Errorf("profileIDs(true) offers %q, which is not in types.RemoteVariants", id)
		}
	}
}

func TestResolveRunProfile_RejectsMultipleProfiles(t *testing.T) {
	cmd := newRunCommand()
	if err := cmd.Flags().Set("profile", "nodejs,python"); err != nil {
		t.Fatal(err)
	}
	_, err := resolveRunProfile(cmd, console)
	if err == nil {
		t.Fatal("expected error when passing multiple profiles to run")
	}
	if !strings.Contains(err.Error(), "accepts exactly one profile") {
		t.Errorf("expected error to mention accepting exactly one profile, got: %v", err)
	}
}

func TestShellInteractiveDefaults(t *testing.T) {
	cases := []struct {
		name             string
		user, shellType  string
		userSet, typeSet bool
		hasCommand       bool
		wantUser, wantSh string
	}{
		{"interactive applies devuser+zsh", "", "", false, false, false, "devuser", "zsh"},
		{"interactive respects explicit flags", "root", "bash", true, true, false, "root", "bash"},
		{"explicit command leaves flags bare", "", "", false, false, true, "", ""},
		{"explicit command keeps given user", "root", "", true, false, true, "root", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			gotUser, gotSh := shellInteractiveDefaults(c.user, c.shellType, c.userSet, c.typeSet, c.hasCommand)
			if gotUser != c.wantUser || gotSh != c.wantSh {
				t.Errorf("shellInteractiveDefaults = (%q, %q); want (%q, %q)", gotUser, gotSh, c.wantUser, c.wantSh)
			}
		})
	}
}

func TestCleanVolumesCommand_HasSharedFlag(t *testing.T) {
	root := NewRootCommand("test")
	cfgCmd := findSubcommand(root, "config")
	if cfgCmd == nil {
		t.Fatal("config command not found")
	}
	clean := findSubcommand(cfgCmd, "clean")
	if clean == nil {
		t.Fatal("clean command not found under config")
	}
	vol := findSubcommand(clean, "volumes")
	if vol == nil {
		t.Fatal("clean volumes subcommand not found")
	}
	if vol.Flags().Lookup("shared") == nil {
		t.Error("expected clean volumes --shared flag")
	}
}

// configVolumeSubcommand resolves `config volume <name>`, failing the test if any
// level of the group is missing.
func configVolumeSubcommand(t *testing.T, name string) *cobra.Command {
	t.Helper()
	root := NewRootCommand("test")
	configCmd := findSubcommand(root, "config")
	if configCmd == nil {
		t.Fatal("config command not found")
	}
	volCmd := findSubcommand(configCmd, "volume")
	if volCmd == nil {
		t.Fatal("'config volume' command not found")
	}
	sub := findSubcommand(volCmd, name)
	if sub == nil {
		t.Fatalf("'config volume %s' command not found", name)
	}
	return sub
}

func TestSyncConfigCommand_FlagsAndArgs(t *testing.T) {
	sync := configVolumeSubcommand(t, "sync")
	for _, name := range []string{"all", "force", "yes", "no-interactive"} {
		if sync.Flags().Lookup(name) == nil {
			t.Errorf("expected config volume sync flag --%s", name)
		}
	}

	defSpecs, err := resolveSharedVolumeSpecsArgs(nil, false)
	if err != nil || len(defSpecs) == 0 {
		t.Errorf("no args should resolve to config-category volumes: %v / %v", defSpecs, err)
	}
	allSpecs, err := resolveSharedVolumeSpecsArgs(nil, true)
	if err != nil || len(allSpecs) <= len(defSpecs) {
		t.Errorf("--all should include cache volumes too: %d <= %d (%v)", len(allSpecs), len(defSpecs), err)
	}
	specs, err := resolveSharedVolumeSpecsArgs([]string{"claude-code", "github-cli"}, false)
	if err != nil || len(specs) != 2 {
		t.Errorf("expected claude-code+github-cli to resolve, got %v / %v", specs, err)
	}
	if _, err := resolveSharedVolumeSpecsArgs([]string{"bogus"}, false); err == nil {
		t.Error("expected error for unknown volume id")
	}
}

func TestBackupConfigCommand_FlagsAndArgs(t *testing.T) {
	backup := configVolumeSubcommand(t, "backup")
	for _, name := range []string{"output", "all"} {
		if backup.Flags().Lookup(name) == nil {
			t.Errorf("expected config volume backup flag --%s", name)
		}
	}
}

func TestRestoreConfigCommand_FlagsAndArgs(t *testing.T) {
	restore := configVolumeSubcommand(t, "restore")
	for _, name := range []string{"force", "yes", "no-interactive"} {
		if restore.Flags().Lookup(name) == nil {
			t.Errorf("expected config volume restore flag --%s", name)
		}
	}
	if restore.Args == nil {
		t.Fatal("expected config volume restore to require at least the zip-file argument")
	}
	if err := restore.Args(restore, nil); err == nil {
		t.Error("expected config volume restore to reject invocation with no arguments")
	}
}

func TestConfigVolumeCommand_Exists(t *testing.T) {
	root := NewRootCommand("test")
	configCmd := findSubcommand(root, "config")
	if configCmd == nil {
		t.Fatal("expected 'config' command to be registered")
	}
	if findSubcommand(configCmd, "shared") != nil {
		t.Fatal("expected legacy 'config shared' command to be removed")
	}
	volCmd := findSubcommand(configCmd, "volume")
	if volCmd == nil {
		t.Fatal("expected 'config volume' command to be registered")
	}
	for _, name := range []string{"list", "create", "clean", "sync", "backup", "restore"} {
		if findSubcommand(volCmd, name) == nil {
			t.Errorf("expected 'config volume %s' subcommand", name)
		}
	}

	createCmd := configVolumeSubcommand(t, "create")
	for _, name := range []string{"all", "no-interactive"} {
		if createCmd.Flags().Lookup(name) == nil {
			t.Errorf("expected config volume create flag --%s", name)
		}
	}
	cleanCmd := configVolumeSubcommand(t, "clean")
	for _, name := range []string{"all", "dry-run", "yes", "no-interactive"} {
		if cleanCmd.Flags().Lookup(name) == nil {
			t.Errorf("expected config volume clean flag --%s", name)
		}
	}

	standaloneCreate := newVolumeCreateCommand()
	if err := standaloneCreate.Flags().Set(flagNoInteractive, "true"); err != nil {
		t.Fatal(err)
	}
	if err := runVolumeCreate(standaloneCreate, nil); err == nil {
		t.Error("expected config volume create without args/--all in non-interactive mode to fail")
	}

	standaloneClean := newVolumeCleanCommand()
	if err := standaloneClean.Flags().Set(flagNoInteractive, "true"); err != nil {
		t.Fatal(err)
	}
	if err := runVolumeClean(standaloneClean, nil); err == nil {
		t.Error("expected config volume clean without args/--all in non-interactive mode to fail")
	}
}

func TestSyncConfigCommand_ForceNonInteractiveFailsBeforeMutatingAliases(t *testing.T) {
	sync := newVolumeSyncCommand()
	if err := sync.Flags().Set("force", "true"); err != nil {
		t.Fatal(err)
	}
	if err := sync.Flags().Set(flagNoInteractive, "true"); err != nil {
		t.Fatal(err)
	}
	// If it reached SyncAliases first, EnsureDocker/DockerCapture would run;
	// failing at the --force --yes gate returns the exact confirmation error.
	err := runVolumeSync(sync, []string{"aliases"})
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Errorf("expected --yes confirmation error before mutating aliases, got %v", err)
	}
}

func TestConfigAliasCommand_Structure(t *testing.T) {
	root := NewRootCommand("test")
	configCmd := findSubcommand(root, "config")
	if configCmd == nil {
		t.Fatal("expected 'config' command to be registered")
	}
	aliasCmd := findSubcommand(configCmd, "alias")
	if aliasCmd == nil {
		t.Fatal("expected 'config alias' command to be registered")
	}
	// Bare `config alias` shows help (no RunE).
	if aliasCmd.RunE != nil {
		t.Error("expected bare 'config alias' to have no RunE so it shows help")
	}
	for _, name := range []string{"list", "set", "unset"} {
		if findSubcommand(aliasCmd, name) == nil {
			t.Errorf("expected 'config alias %s' subcommand", name)
		}
	}
	listCmd := findSubcommand(aliasCmd, "list")
	if listCmd != nil && listCmd.Args != nil {
		if err := listCmd.Args(listCmd, []string{"extra"}); err == nil {
			t.Error("expected 'config alias list' to reject positional arguments")
		}
	}
	if findSubcommand(aliasCmd, "sync") != nil {
		t.Error("expected 'config alias sync' to be folded into 'config volume sync' and removed")
	}
	// set takes a name plus a command; unset takes exactly the name.
	if err := findSubcommand(aliasCmd, "set").Args(nil, []string{"only-name"}); err == nil {
		t.Error("expected 'config alias set' to require a name and a command")
	}
	if err := findSubcommand(aliasCmd, "unset").Args(nil, []string{"a", "b"}); err == nil {
		t.Error("expected 'config alias unset' to accept exactly one argument")
	}
	// It is not a top-level command.
	if findSubcommand(root, "alias") != nil {
		t.Error("expected no top-level 'alias' command; it lives under 'config'")
	}
}

// Listing and completion share sortedAliasNames so they can never disagree
// about the order Go's randomized map iteration would otherwise give them.
func TestSortedAliasNames(t *testing.T) {
	got := sortedAliasNames(map[string]string{"gs": "git status", "ll": "ls -la", "k": "kubectl", "_x": "echo"})
	want := []string{"_x", "gs", "k", "ll"}
	if !slices.Equal(got, want) {
		t.Errorf("sortedAliasNames = %v, want %v", got, want)
	}
	if got := sortedAliasNames(nil); len(got) != 0 {
		t.Errorf("sortedAliasNames(nil) = %v, want empty", got)
	}
}

func TestConfigCommand_HasSSHConfigFileSubcommand(t *testing.T) {
	root := NewRootCommand("test")
	configCmd := findSubcommand(root, "config")
	if configCmd == nil {
		t.Fatal("expected 'config' command to be registered")
	}
	sub := findSubcommand(configCmd, "ssh-config-file")
	if sub == nil {
		t.Fatal("expected 'config ssh-config-file' command to be registered")
	}
	if sub.Flags().Lookup("unset") == nil {
		t.Error("expected config ssh-config-file flag --unset")
	}
}

func TestContextCommand_Flags(t *testing.T) {
	root := NewRootCommand("test")
	inspectCmd := findSubcommand(root, "inspect")
	if inspectCmd == nil {
		t.Fatal("expected 'inspect' command to be registered")
	}
	ctx := findSubcommand(inspectCmd, "context")
	if ctx == nil {
		t.Fatal("expected 'inspect context' command to be registered")
	}
	for _, name := range []string{"container", "json"} {
		if ctx.Flags().Lookup(name) == nil {
			t.Errorf("expected context flag --%s", name)
		}
	}
	if err := ctx.Args(ctx, []string{"extra"}); err == nil {
		t.Error("expected 'context' to reject positional arguments")
	}
}

func TestSharedVolumeCommands_NotTopLevel(t *testing.T) {
	root := NewRootCommand("test")
	for _, name := range []string{"sync-config", "backup-config", "restore-config", "volume"} {
		if findSubcommand(root, name) != nil {
			t.Errorf("expected no top-level %q command; it lives under 'config volume'", name)
		}
	}
}

func TestConfigCommand_HasRegistrySubcommand(t *testing.T) {
	root := NewRootCommand("test")
	var config *cobra.Command
	for _, c := range root.Commands() {
		if c.Name() == "config" {
			config = c
			break
		}
	}
	if config == nil {
		t.Fatal("config command not found")
	}
	found := false
	for _, sub := range config.Commands() {
		if sub.Name() == "registry" {
			found = true
		}
	}
	if !found {
		t.Error("expected 'config registry' subcommand")
	}
}

func TestConfigCommand_HasDefaultsSubcommands(t *testing.T) {
	root := NewRootCommand("test")
	var config *cobra.Command
	for _, c := range root.Commands() {
		if c.Name() == "config" {
			config = c
			break
		}
	}
	if config == nil {
		t.Fatal("config command not found")
	}
	wants := []string{"db-user", "db-password", "ssh-key"}
	have := map[string]bool{}
	for _, sub := range config.Commands() {
		have[sub.Name()] = true
	}
	for _, name := range wants {
		if !have[name] {
			t.Errorf("expected config subcommand %q to be registered", name)
		}
	}
}

// config ssh-key is a bespoke command exposing --unset, --generate, --public
// and --private beyond the plain get/set verbs.
func TestConfigSSHKeyCommand_Flags(t *testing.T) {
	root := NewRootCommand("test")
	var sshKey *cobra.Command
	for _, c := range root.Commands() {
		if c.Name() != "config" {
			continue
		}
		for _, sub := range c.Commands() {
			if sub.Name() == "ssh-key" {
				sshKey = sub
			}
		}
	}
	if sshKey == nil {
		t.Fatal("config ssh-key subcommand not found")
	}
	for _, flag := range []string{"unset", "generate", "public", "private", "export"} {
		if sshKey.Flags().Lookup(flag) == nil {
			t.Errorf("expected config ssh-key to define --%s", flag)
		}
	}
}

func TestParsePortMapping(t *testing.T) {
	cases := []struct {
		in             string
		service        string
		defaultReverse bool
		local          int
		host           string
		container      int
		reverse        bool
		bind           string
		wantErr        bool
	}{
		{in: "3000", local: 3000, host: "localhost", container: 3000},
		{in: "8080:80", local: 8080, host: "localhost", container: 80},
		{in: "5432:postgres:5432", local: 5432, host: "postgres", container: 5432},
		{in: "5432", service: "postgres", local: 5432, host: "postgres", container: 5432},
		// The ports keep their meaning when the direction flips: the first
		// field is this machine's port in both cases.
		{in: "reverse:5432", local: 5432, host: "localhost", container: 5432, reverse: true},
		{in: "R:8080:80", local: 8080, host: "localhost", container: 80, reverse: true},
		{in: "reverse:5432:192.168.1.20:5432", local: 5432, host: "192.168.1.20", container: 5432, reverse: true},
		{in: "3000", defaultReverse: true, local: 3000, host: "localhost", container: 3000, reverse: true},
		// An explicit prefix wins over the flag, never the other way round.
		{in: "reverse:3000", defaultReverse: true, local: 3000, host: "localhost", container: 3000, reverse: true},
		// --service names something inside the container network, which a
		// reverse tunnel never dials.
		{in: "reverse:5432", service: "postgres", wantErr: true},
		{in: "5432", service: "postgres", defaultReverse: true, wantErr: true},
		{in: "reverse:", wantErr: true},
		{in: "0", wantErr: true},
		{in: "70000", wantErr: true},
		{in: "a:b:c:d", wantErr: true},
		// A leading IP literal is the bind address, not a port or a host.
		{in: "100.102.62.110:8000:8000", bind: "100.102.62.110", local: 8000, host: "localhost", container: 8000},
		{in: "0.0.0.0:8000", bind: "0.0.0.0", local: 8000, host: "localhost", container: 8000},
		{in: "0.0.0.0:5432:postgres:5432", bind: "0.0.0.0", local: 5432, host: "postgres", container: 5432},
		{in: "[::1]:8080:80", bind: "[::1]", local: 8080, host: "localhost", container: 80},
		{in: "0.0.0.0:5432", service: "postgres", bind: "0.0.0.0", local: 5432, host: "postgres", container: 5432},
		// A reverse tunnel listens in the container, where sshd pins it to
		// the loopback: a bind address there would be silently ignored.
		{in: "reverse:0.0.0.0:5432", wantErr: true},
		{in: "0.0.0.0:5432", defaultReverse: true, wantErr: true},
		{in: "0.0.0.0:", wantErr: true},
		{in: "0.0.0.0:1:2:3:4", wantErr: true},
		// A leading host name is not a bind address; it stays a bad port.
		{in: "myhost:8000:8000", wantErr: true},
	}
	for _, c := range cases {
		got, err := parsePortMapping(c.in, c.service, c.defaultReverse)
		if c.wantErr {
			if err == nil {
				t.Errorf("parsePortMapping(%q,%q,%v): expected error", c.in, c.service, c.defaultReverse)
			}
			continue
		}
		if err != nil {
			t.Errorf("parsePortMapping(%q,%q,%v): unexpected error %v", c.in, c.service, c.defaultReverse, err)
			continue
		}
		if got.bindAddress != c.bind || got.localPort != c.local || got.targetHost != c.host || got.containerPort != c.container || got.reverse != c.reverse {
			t.Errorf("parsePortMapping(%q,%q,%v) = %+v, want bind=%q local=%d host=%s container=%d reverse=%v", c.in, c.service, c.defaultReverse, got, c.bind, c.local, c.host, c.container, c.reverse)
		}
	}
}

func TestParsePortMapping_ConflictingService(t *testing.T) {
	if _, err := parsePortMapping("5432:postgres:5432", "redis", false); err == nil {
		t.Error("expected conflicting target host error")
	}
}

func TestBuildSshTunnels(t *testing.T) {
	tunnels, err := buildSshTunnels("3000, 8080:80", "myws", "myws-devcontainer-ssh")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(tunnels) != 2 {
		t.Fatalf("expected 2 tunnels, got %d", len(tunnels))
	}
	want := tunnels[0]
	if want.LocalPort != 3000 || want.ContainerPort != 3000 || want.TargetHost != "localhost" ||
		want.Alias != "myws" || want.ContainerName != "myws-devcontainer-ssh" || !want.IsDevcontainer {
		t.Errorf("tunnel 0 = %+v", want)
	}
	if tunnels[1].LocalPort != 8080 || tunnels[1].ContainerPort != 80 {
		t.Errorf("tunnel 1 = %+v", tunnels[1])
	}
	if _, err := buildSshTunnels("not-a-port", "myws", "c"); err == nil {
		t.Error("expected error for an invalid ports spec")
	}
}

// 'ssh --ports' has no --reverse flag of its own: a single spec carries the
// direction, so one list can mix both.
func TestBuildSshTunnels_ReversePrefix(t *testing.T) {
	tunnels, err := buildSshTunnels("3000, reverse:5432", "myws", "myws-devcontainer-ssh")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(tunnels) != 2 {
		t.Fatalf("expected 2 tunnels, got %d", len(tunnels))
	}
	if tunnels[0].Reverse {
		t.Errorf("tunnel 0 must stay a forward tunnel: %+v", tunnels[0])
	}
	if !tunnels[1].Reverse || tunnels[1].LocalPort != 5432 || tunnels[1].ContainerPort != 5432 {
		t.Errorf("tunnel 1 = %+v, want a reverse 5432 tunnel", tunnels[1])
	}
}

func TestBuildSshTunnels_BindAddressAndTargetHost(t *testing.T) {
	tunnels, err := buildSshTunnels("100.75.207.87:9222:9222, 0.0.0.0:8080:80, [::1]:8080:80, 5432:postgres:5432", "myws", "myws-devcontainer-ssh")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(tunnels) != 4 {
		t.Fatalf("expected 4 tunnels, got %d", len(tunnels))
	}
	cases := []struct {
		bind      string
		local     int
		host      string
		container int
	}{
		{"100.75.207.87", 9222, "localhost", 9222},
		{"0.0.0.0", 8080, "localhost", 80},
		{"[::1]", 8080, "localhost", 80},
		{"", 5432, "postgres", 5432},
	}
	for i, c := range cases {
		got := tunnels[i]
		if got.BindAddress != c.bind || got.LocalPort != c.local || got.TargetHost != c.host || got.ContainerPort != c.container {
			t.Errorf("tunnel %d = %+v, want bind=%q local=%d host=%q container=%d", i, got, c.bind, c.local, c.host, c.container)
		}
	}
}

func TestSshCommandRegistered(t *testing.T) {
	root := NewRootCommand("test")
	accessCmd := findSubcommand(root, "access")
	if accessCmd == nil {
		t.Fatal("expected 'access' command to be registered")
	}
	sshCmd := findSubcommand(accessCmd, "ssh")
	if sshCmd == nil {
		t.Fatal("expected 'access ssh' command to be registered")
	}
	for _, name := range []string{"yes", "no-interactive", "forward", "ports", "container", "setup", "key", "user", "ephemeral"} {
		if sshCmd.Flags().Lookup(name) == nil {
			t.Errorf("expected 'ssh' to register --%s", name)
		}
	}
	if sshCmd.Flags().Lookup("via") != nil {
		t.Errorf("expected 'ssh' NOT to register --via (replaced by 'via' subcommand)")
	}
	if sshCmd.Flags().Lookup("setup-external") != nil {
		t.Errorf("expected 'ssh' NOT to register --setup-external (moved to 'config ssh-key --export')")
	}
}

func TestViaSubcommands_ArgsCompletionAndFlags(t *testing.T) {
	root := NewRootCommand("test")
	accessCmd := findSubcommand(root, "access")
	agentCmd := findSubcommand(root, "agent")

	cases := []struct {
		name    string
		cmd     *cobra.Command
		minArgs int
	}{
		{"access ssh via", findSubcommand(findSubcommand(accessCmd, "ssh"), "via"), 2},
		{"access shell via", findSubcommand(findSubcommand(accessCmd, "shell"), "via"), 2},
		{"agent ssh via", findSubcommand(findSubcommand(agentCmd, "ssh"), "via"), 2},
		{"agent exec via", findSubcommand(findSubcommand(agentCmd, "exec"), "via"), 3},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.cmd == nil {
				t.Fatalf("%s subcommand not registered", c.name)
			}
			if c.cmd.Flags().Lookup("container") != nil {
				t.Errorf("%s must not register --container", c.name)
			}
			if c.cmd.Flags().Lookup("via") != nil {
				t.Errorf("%s must not register --via", c.name)
			}
			if c.cmd.ValidArgsFunction == nil {
				t.Errorf("%s must register ValidArgsFunction", c.name)
			}
			if err := c.cmd.Args(c.cmd, []string{"me@host"}); err == nil {
				t.Errorf("%s must reject fewer than %d args", c.name, c.minArgs)
			}
			if c.minArgs == 3 {
				if err := c.cmd.Args(c.cmd, []string{"me@host", "ctr"}); err == nil {
					t.Errorf("%s must require a command after <host> <container>", c.name)
				}
				if err := c.cmd.Args(c.cmd, []string{"me@host", "ctr", "uname"}); err != nil {
					t.Errorf("%s rejected valid args: %v", c.name, err)
				}
			} else if err := c.cmd.Args(c.cmd, []string{"me@host", "ctr"}); err != nil {
				t.Errorf("%s rejected valid args: %v", c.name, err)
			}
		})
	}
}

func TestDestroyCommandRegistered(t *testing.T) {
	root := NewRootCommand("test")
	wsCmd := findSubcommand(root, "workspace")
	if wsCmd == nil {
		t.Fatal("expected 'workspace' command to be registered")
	}
	destroyCmd := findSubcommand(wsCmd, "destroy")
	if destroyCmd == nil {
		t.Fatal("expected 'destroy' command to be registered under workspace")
	}
	for _, name := range []string{"yes", "no-interactive"} {
		if destroyCmd.Flags().Lookup(name) == nil {
			t.Errorf("expected 'workspace destroy' to register --%s", name)
		}
	}
	if destroyCmd.Flags().Lookup("container") != nil {
		t.Error("expected 'workspace destroy' NOT to register --container")
	}

	containerCmd := findSubcommand(root, "container")
	if containerCmd == nil {
		t.Fatal("expected 'container' command to be registered")
	}
	ctrDestroyCmd := findSubcommand(containerCmd, "destroy")
	if ctrDestroyCmd == nil {
		t.Fatal("expected 'destroy' command to be registered under container")
	}
	for _, name := range []string{"yes", "no-interactive", "container"} {
		if ctrDestroyCmd.Flags().Lookup(name) == nil {
			t.Errorf("expected 'container destroy' to register --%s", name)
		}
	}
	if ctrDestroyCmd.ValidArgsFunction == nil {
		t.Error("expected 'container destroy' to register ValidArgsFunction")
	}
	if err := ctrDestroyCmd.Args(ctrDestroyCmd, []string{"c1", "c2"}); err == nil {
		t.Error("expected 'container destroy' to reject more than one positional arg")
	}
}

func TestParsePortsList(t *testing.T) {
	pairs, err := parsePortsList("3000, 8080:80", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(pairs) != 2 {
		t.Fatalf("expected 2 pairs, got %d", len(pairs))
	}
	if pairs[0].localPort != 3000 || pairs[0].containerPort != 3000 {
		t.Errorf("pair 0 = %+v", pairs[0])
	}
	if pairs[1].localPort != 8080 || pairs[1].containerPort != 80 {
		t.Errorf("pair 1 = %+v", pairs[1])
	}
	if _, err := parsePortsList("", false); err == nil {
		t.Error("expected error for empty ports list")
	}
}

func TestParsePortsList_BindAddressAndTargetHost(t *testing.T) {
	cases := []struct {
		name           string
		in             string
		defaultReverse bool
		bind           string
		local          int
		host           string
		container      int
		reverse        bool
		wantErr        bool
	}{
		{name: "tailscale IP bind", in: "100.75.207.87:9222:9222", bind: "100.75.207.87", local: 9222, host: "localhost", container: 9222},
		{name: "wildcard IPv4 bind", in: "0.0.0.0:8080:80", bind: "0.0.0.0", local: 8080, host: "localhost", container: 80},
		{name: "IPv6 bracketed bind", in: "[::1]:8080:80", bind: "[::1]", local: 8080, host: "localhost", container: 80},
		{name: "target host", in: "5432:postgres:5432", local: 5432, host: "postgres", container: 5432},
		{name: "bind and target host", in: "0.0.0.0:5432:postgres:5432", bind: "0.0.0.0", local: 5432, host: "postgres", container: 5432},
		{name: "reverse with bind address errors", in: "reverse:100.75.207.87:9222:9222", wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := parsePortsList(c.in, c.defaultReverse)
			if c.wantErr {
				if err == nil {
					t.Errorf("parsePortsList(%q, %v): expected error", c.in, c.defaultReverse)
				}
				return
			}
			if err != nil {
				t.Fatalf("parsePortsList(%q, %v): unexpected error: %v", c.in, c.defaultReverse, err)
			}
			if len(got) != 1 {
				t.Fatalf("parsePortsList(%q, %v): expected 1 mapping, got %d", c.in, c.defaultReverse, len(got))
			}
			m := got[0]
			if m.bindAddress != c.bind || m.localPort != c.local || m.targetHost != c.host || m.containerPort != c.container || m.reverse != c.reverse {
				t.Errorf("got %+v, want bind=%q local=%d host=%q container=%d reverse=%v", m, c.bind, c.local, c.host, c.container, c.reverse)
			}
		})
	}
}

// Only the container side of a reverse tunnel is bound by the SSH session, so
// that is the only port a privileged-bind warning applies to.
func TestNeedsPrivilegedBind(t *testing.T) {
	cases := []struct {
		name string
		in   service.Tunnel
		want bool
	}{
		{"reverse into a privileged container port", service.Tunnel{Reverse: true, LocalPort: 80, ContainerPort: 80}, true},
		{"reverse into a high container port", service.Tunnel{Reverse: true, LocalPort: 80, ContainerPort: 8080}, false},
		{"forward listens here, not in the container", service.Tunnel{LocalPort: 8080, ContainerPort: 80}, false},
	}
	for _, c := range cases {
		if got := needsPrivilegedBind(c.in); got != c.want {
			t.Errorf("%s: needsPrivilegedBind(%+v) = %v, want %v", c.name, c.in, got, c.want)
		}
	}
}

func TestParsePortsList_MixedDirections(t *testing.T) {
	mappings, err := parsePortsList("3000, reverse:5432, r:8080:80", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []parsedMapping{
		{localPort: 3000, targetHost: "localhost", containerPort: 3000},
		{localPort: 5432, targetHost: "localhost", containerPort: 5432, reverse: true},
		{localPort: 8080, targetHost: "localhost", containerPort: 80, reverse: true},
	}
	if len(mappings) != len(want) {
		t.Fatalf("expected %d mappings, got %d", len(want), len(mappings))
	}
	for i, w := range want {
		if mappings[i] != w {
			t.Errorf("mapping %d = %+v, want %+v", i, mappings[i], w)
		}
	}

	// The flag flips only the specs that did not say it themselves.
	all, err := parsePortsList("3000, 8080:80", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for i, m := range all {
		if !m.reverse {
			t.Errorf("mapping %d = %+v, want reverse under a reverse default", i, m)
		}
	}
}

func TestParseSSHConfigContent(t *testing.T) {
	content := `Host alpha beta
    HostName 1.2.3.4
# comment
Host gamma
    User x
Host *.wildcard
`
	hosts := parseSSHConfigContent(content)
	want := []string{"alpha", "beta", "gamma"}
	if len(hosts) != len(want) {
		t.Fatalf("got %v, want %v", hosts, want)
	}
	for i, h := range want {
		if hosts[i] != h {
			t.Errorf("host[%d] = %q, want %q", i, hosts[i], h)
		}
	}
}

func TestSplitCSV(t *testing.T) {
	got := splitCSV("nodejs, golang ,, zellij")
	want := []string{"nodejs", "golang", "zellij"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got[%d]=%q want %q", i, got[i], want[i])
		}
	}
}

func TestCompleteCSV(t *testing.T) {
	allModules := []string{"nodejs", "python", "golang", "zellij", "bun"}
	cases := []struct {
		toComplete string
		want       []string
	}{
		{toComplete: "no", want: []string{"nodejs"}},
		{toComplete: "nodejs,go", want: []string{"nodejs,golang"}},
		{toComplete: "nodejs, python, g", want: []string{"nodejs, python,golang"}},
		{toComplete: "nodejs,python,zellij,bun,c", want: []string{}},
	}
	for _, c := range cases {
		got := completeCSV(c.toComplete, allModules)
		if len(got) != len(c.want) {
			t.Errorf("completeCSV(%q) = %v, want %v", c.toComplete, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("completeCSV(%q)[%d] = %q, want %q", c.toComplete, i, got[i], c.want[i])
			}
		}
	}
}

func TestListSshHosts_ReadsConfig(t *testing.T) {
	tempDir := t.TempDir()
	origHome := os.Getenv("HOME")
	os.Setenv("HOME", tempDir)
	defer func() {
		os.Setenv("HOME", origHome)
	}()

	sshDir := filepath.Join(tempDir, ".ssh")
	if err := os.MkdirAll(sshDir, 0700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(sshDir, "config")
	configContent := `
Host web-server db-server
    HostName 10.0.0.1
Host cache-server
    HostName 10.0.0.2
Host *.wildcard
    HostName 10.0.0.3
`
	if err := os.WriteFile(configPath, []byte(configContent), 0600); err != nil {
		t.Fatal(err)
	}

	hosts := listSshHosts()
	want := []string{"web-server", "db-server", "cache-server"}
	if len(hosts) != len(want) {
		t.Fatalf("listSshHosts() returned %v, want %v", hosts, want)
	}
	for i, h := range want {
		if hosts[i] != h {
			t.Errorf("hosts[%d] = %q, want %q", i, hosts[i], h)
		}
	}
}

// The remote config block builds purely from the alias, remote host and
// container — with an empty installResult — proving no key generation or
// installation needs to have happened first.
func TestBuildConfigBlock_RemoteNeedsNoKeyInstall(t *testing.T) {
	f := &setupSshFlags{
		alias:     "myws",
		user:      "devuser",
		key:       "~/.ssh/id_myws",
		remote:    "user@host",
		container: "myws-devcontainer-ssh",
	}
	block, err := buildConfigBlock(sshdefaults.ModeRemote, f, installResult{}, sshdefaults.KindWorkspace, "myws")
	if err != nil {
		t.Fatalf("buildConfigBlock(remote): %v", err)
	}
	for _, want := range []string{"# devcontainer-cli:managed v=1 kind=workspace ref=myws alias=myws", "Host myws", "ProxyCommand ssh user@host", "myws-devcontainer-ssh"} {
		if !strings.Contains(block, want) {
			t.Errorf("remote block missing %q:\n%s", want, block)
		}
	}
}

// emitRemoteConfig hands over the shared managed key: it renders the export
// snippet (embedding the private+public key bytes) plus a config block whose
// IdentityFile uses the ~/.ssh form, never this host's absolute home path.
func TestEmitRemoteConfig_ExportsSharedKey(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "id_devcontainer")
	if err := os.WriteFile(keyPath, []byte("PRIV-KEY"), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	if err := os.WriteFile(keyPath+".pub", []byte("ssh-ed25519 PUB"), 0o644); err != nil {
		t.Fatalf("write pub: %v", err)
	}

	f := &setupSshFlags{
		alias:     "myws",
		user:      "devuser",
		key:       keyPath,
		remote:    "user@host",
		container: "myws-devcontainer-ssh",
	}
	ssh := service.SshService{Report: console}

	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout = w
	emitErr := emitRemoteConfig(ssh, f, sshdefaults.KindWorkspace, "myws")
	_ = w.Close()
	os.Stdout = orig
	if emitErr != nil {
		t.Fatalf("emitRemoteConfig: %v", emitErr)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read captured stdout: %v", err)
	}
	got := string(out)

	if !strings.Contains(got, "IdentityFile ~/.ssh/"+sshdefaults.KeyName) {
		t.Errorf("remote block should render IdentityFile with ~/.ssh, got:\n%s", got)
	}
	for _, frag := range []string{"PRIV-KEY", "ssh-ed25519 PUB", "ProxyCommand ssh user@host"} {
		if !strings.Contains(got, frag) {
			t.Errorf("export output missing %q:\n%s", frag, got)
		}
	}
	// The container already has the shared key in authorized_keys from the host
	// run, so remote output must not include a container-install one-liner.
	if strings.Contains(got, "docker exec") || strings.Contains(got, "authorized_keys") {
		t.Errorf("remote output must not install into the container, got:\n%s", got)
	}
	if strings.Contains(got, dir) {
		t.Errorf("remote output must not leak this host's absolute key path, got:\n%s", got)
	}
	// f itself must stay untouched — the tilde rewrite is local to the render.
	if f.key != keyPath {
		t.Errorf("emitRemoteConfig mutated f.key to %q", f.key)
	}
}

// -c is the shorthand for --container on 'ssh', matching every other command
// that targets a container.
func TestSshCommand_ContainerShorthand(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cmd := newSshCommand()
	if err := cmd.Flags().Parse([]string{"-c", "my-container"}); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	f, err := collectSetupSshFlags(cmd)
	if err != nil {
		t.Fatalf("collectSetupSshFlags: %v", err)
	}
	if f.container != "my-container" {
		t.Errorf("container = %q, want %q", f.container, "my-container")
	}
	if !f.containerExplicit {
		t.Error("containerExplicit = false, want true when -c is passed")
	}
}

// config ssh-key --export prints the remote setup snippet.
func TestConfigSSHKey_Export(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := NewRootCommand("test")
	root.SetArgs([]string{"config", "ssh-key", "--generate"})
	if err := root.Execute(); err != nil {
		t.Fatalf("config ssh-key --generate: %v", err)
	}

	root = NewRootCommand("test")
	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout = w
	root.SetArgs([]string{"config", "ssh-key", "--export", "me@docker-host"})
	execErr := root.Execute()
	_ = w.Close()
	os.Stdout = orig
	if execErr != nil {
		t.Fatalf("config ssh-key --export: %v", execErr)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	got := string(out)
	if !strings.Contains(got, "ProxyCommand ssh me@docker-host") {
		t.Errorf("export snippet missing ProxyCommand, got:\n%s", got)
	}
	if !strings.Contains(got, "Remote setup — run these steps on the machine you'll connect FROM:") {
		t.Errorf("export output missing header, got:\n%s", got)
	}
}

// 'via' must be paired with a non-empty target container name.
func TestRunSshSetupWithTarget_ViaRequiresContainer(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cmd := newSshViaCommand()
	if err := cmd.Flags().Parse(nil); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	_, err := runSshSetupWithTarget(cmd, "me@docker-host", "")
	if err == nil || !strings.Contains(err.Error(), "container") {
		t.Errorf("runSshSetupWithTarget error = %v, want an error requiring a container", err)
	}
}

// With no --key, setup defaults to the shared managed key under the CLI
// config dir, not a per-host ~/.ssh path.
func TestCollectSetupSshFlags_DefaultsToManagedKey(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cmd := newSshCommand()
	if err := cmd.Flags().Parse(nil); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	f, err := collectSetupSshFlags(cmd)
	if err != nil {
		t.Fatalf("collectSetupSshFlags: %v", err)
	}
	if f.key != domain.DefaultManagedSSHKeyPath() {
		t.Errorf("default key = %q, want managed default %q", f.key, domain.DefaultManagedSSHKeyPath())
	}
}

// The shared key is reused by every workspace: applyWorkspaceDefaults rewrites
// the alias/container but must NOT rewrite the key per workspace.
func TestApplyWorkspaceDefaults_KeepsSharedKey(t *testing.T) {
	managed := domain.DefaultManagedSSHKeyPath()
	f := &setupSshFlags{
		alias:     sshdefaults.Alias,
		key:       managed,
		container: sshdefaults.ServiceName,
	}
	applyWorkspaceDefaults(f, "myws")
	if f.key != managed {
		t.Errorf("applyWorkspaceDefaults rewrote f.key to %q; the shared key must be left untouched", f.key)
	}
	if f.alias != "myws" {
		t.Errorf("expected alias defaulted to workspace, got %q", f.alias)
	}
}

func TestListComposeServices_ReadsCompose(t *testing.T) {
	tempDir := t.TempDir()
	composePath := filepath.Join(tempDir, "docker-compose.yml")
	composeContent := `
services:
  web:
    image: nginx
  db:
    image: postgres
  redis:
    image: redis
`
	if err := os.WriteFile(composePath, []byte(composeContent), 0600); err != nil {
		t.Fatal(err)
	}

	services := listComposeServices(composePath)
	want := map[string]bool{"web": true, "db": true, "redis": true}
	if len(services) != len(want) {
		t.Fatalf("listComposeServices() returned %v, expected %d services", services, len(want))
	}
	for _, s := range services {
		if !want[s] {
			t.Errorf("unexpected service in completion suggestions: %s", s)
		}
	}
}

func TestShellCommand_HasFlags(t *testing.T) {
	root := NewRootCommand("test")
	accessCmd := findSubcommand(root, "access")
	if accessCmd == nil {
		t.Fatal("access command not found")
	}
	shell := findSubcommand(accessCmd, "shell")
	if shell == nil {
		t.Fatal("shell command not found under access")
	}
	for _, name := range []string{"user", "no-tty"} {
		if shell.Flags().Lookup(name) == nil {
			t.Errorf("expected shell flag --%s", name)
		}
	}
	if shell.Flags().ShorthandLookup("T") == nil {
		t.Error("expected shell flag shorthand -T for --no-tty")
	}
}

func TestShellCommand_NoViaFlag(t *testing.T) {
	cmd := newShellCommand()
	if cmd.Flags().Lookup("via") != nil {
		t.Errorf("access shell must not register --via (replaced by 'via' subcommand)")
	}
}

func TestLogsCommand_HasFlags(t *testing.T) {
	root := NewRootCommand("test")
	inspectCmd := findSubcommand(root, "inspect")
	if inspectCmd == nil {
		t.Fatal("inspect command not found")
	}
	logs := findSubcommand(inspectCmd, "logs")
	if logs == nil {
		t.Fatal("logs command not found under inspect")
	}
	for _, name := range []string{"follow", "tail"} {
		if logs.Flags().Lookup(name) == nil {
			t.Errorf("expected logs flag --%s", name)
		}
	}
}

func TestCopyCommand_AssetFlag(t *testing.T) {
	root := NewRootCommand("test")
	accessCmd := findSubcommand(root, "access")
	if accessCmd == nil {
		t.Fatal("access command not found")
	}
	copyCmd := findSubcommand(accessCmd, "copy")
	if copyCmd == nil {
		t.Fatal("copy command not found under access")
	}
	if copyCmd.Flags().Lookup("asset") == nil {
		t.Fatal("expected copy flag --asset")
	}
	if copyCmd.Flags().ShorthandLookup("a") != nil {
		t.Error("expected copy command NOT to have shorthand -a on --asset (-a is reserved for --all)")
	}

	// Completion lists the copyable asset names.
	if len(assets.CopyableNames()) == 0 {
		t.Fatal("expected copyable asset names for completion")
	}

	// Args: without --asset, exactly two positional args are required.
	if err := copyCmd.Args(copyCmd, []string{"a", "b"}); err != nil {
		t.Errorf("two args should be valid in local mode: %v", err)
	}
	if err := copyCmd.Args(copyCmd, []string{"a"}); err == nil {
		t.Error("single arg should be invalid in local mode")
	}

	// With --asset set, zero or one positional arg is allowed.
	if err := copyCmd.Flags().Set("asset", "install-claude-code"); err != nil {
		t.Fatal(err)
	}
	if err := copyCmd.Args(copyCmd, nil); err != nil {
		t.Errorf("zero args should be valid with --asset: %v", err)
	}
	if err := copyCmd.Args(copyCmd, []string{"/tmp/x"}); err != nil {
		t.Errorf("one dest arg should be valid with --asset: %v", err)
	}
	if err := copyCmd.Args(copyCmd, []string{"a", "b"}); err == nil {
		t.Error("two args should be invalid with --asset")
	}
}

func TestCopyDirection(t *testing.T) {
	cases := []struct {
		name          string
		src, dst      string
		wantFrom      bool
		wantSrc, want string
		wantErr       bool
	}{
		{"host to container default", "./a", "/dest", false, "./a", "/dest", false},
		{"host to container explicit", "./a", ":/dest", false, "./a", "/dest", false},
		{"container to host", ":/src", "./out", true, "/src", "./out", false},
		{"container to container", ":/src", ":/dest", false, "", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			from, src, dst, err := copyDirection(c.src, c.dst)
			if c.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if from != c.wantFrom || src != c.wantSrc || dst != c.want {
				t.Errorf("got (from=%v, src=%q, dst=%q), want (from=%v, src=%q, dst=%q)",
					from, src, dst, c.wantFrom, c.wantSrc, c.want)
			}
		})
	}
}

func TestResolveProjectComposeFile(t *testing.T) {
	tempDir := t.TempDir()
	// With no config, the workspace is derived from the sanitized directory name,
	// so the compose file lives under .dc_<dir>/build/.
	workspace := resolveWorkspace(tempDir)
	wsDir := filepath.Join(tempDir, ".dc_"+workspace, "build")
	if err := os.MkdirAll(wsDir, 0755); err != nil {
		t.Fatal(err)
	}
	compFile := filepath.Join(wsDir, "docker-compose.yml")
	if err := os.WriteFile(compFile, []byte("services: {}"), 0644); err != nil {
		t.Fatal(err)
	}

	res, err := resolveProjectComposeFile(tempDir)
	if err != nil {
		t.Fatalf("unexpected error resolving compose file: %v", err)
	}
	if res != compFile {
		t.Errorf("got %q, want %q", res, compFile)
	}
}

func TestCopyCommand_HasFlags(t *testing.T) {
	root := NewRootCommand("test")
	accessCmd := findSubcommand(root, "access")
	if accessCmd == nil {
		t.Fatal("access command not found")
	}
	copyCmd := findSubcommand(accessCmd, "copy")
	if copyCmd == nil {
		t.Fatal("copy command not found under access")
	}
	for _, name := range []string{"container", "asset"} {
		if copyCmd.Flags().Lookup(name) == nil {
			t.Errorf("expected copy flag --%s", name)
		}
	}
}

func TestUpCommand_HasFlags(t *testing.T) {
	root := NewRootCommand("test")
	wsCmd := findSubcommand(root, "workspace")
	if wsCmd == nil {
		t.Fatal("workspace command not found")
	}
	upCmd := findSubcommand(wsCmd, "up")
	if upCmd == nil {
		t.Fatal("up command not found under workspace")
	}
	for _, name := range []string{"build"} {
		if upCmd.Flags().Lookup(name) == nil {
			t.Errorf("expected up flag --%s", name)
		}
	}
}

func TestStatusCommand_Exists(t *testing.T) {
	root := NewRootCommand("test")
	inspectCmd := findSubcommand(root, "inspect")
	if inspectCmd == nil {
		t.Fatal("inspect command not found")
	}
	statusCmd := findSubcommand(inspectCmd, "status")
	if statusCmd == nil {
		t.Fatal("status command not found under inspect")
	}
}

func TestLsCommand_HasFlags(t *testing.T) {
	root := NewRootCommand("test")
	inspectCmd := findSubcommand(root, "inspect")
	if inspectCmd == nil {
		t.Fatal("inspect command not found")
	}
	lsCmd := findSubcommand(inspectCmd, "ls")
	if lsCmd == nil {
		t.Fatal("ls command not found under inspect")
	}
	for _, name := range []string{"all", "long"} {
		if lsCmd.Flags().Lookup(name) == nil {
			t.Errorf("expected ls flag --%s", name)
		}
	}
}

func TestAllCommands_HaveContainerFlag(t *testing.T) {
	root := NewRootCommand("test")
	accessCmd := findSubcommand(root, "access")
	containerCmd := findSubcommand(root, "container")
	imageCmd := findSubcommand(root, "image")
	inspectCmd := findSubcommand(root, "inspect")

	type lookup struct {
		parent *cobra.Command
		name   string
	}
	cmds := []lookup{
		{accessCmd, "copy"},
		{imageCmd, "update"},
		{inspectCmd, "ls"},
		{inspectCmd, "logs"},
		{inspectCmd, "status"},
		{accessCmd, "shell"},
		{containerCmd, "start"},
		{containerCmd, "stop"},
		{containerCmd, "restart"},
		{containerCmd, "destroy"},
		{inspectCmd, "info"},
	}
	for _, l := range cmds {
		if l.parent == nil {
			t.Fatalf("parent for %q not found", l.name)
		}
		target := findSubcommand(l.parent, l.name)
		if target == nil {
			t.Fatalf("command %q not found under %q", l.name, l.parent.Name())
		}
		if target.Flags().Lookup("container") == nil {
			t.Errorf("expected command %q to have --container flag", l.name)
		}
	}
}

func TestOperationalCommands_HaveNoWorkspaceFlag(t *testing.T) {
	root := NewRootCommand("test")
	accessCmd := findSubcommand(root, "access")
	containerCmd := findSubcommand(root, "container")
	inspectCmd := findSubcommand(root, "inspect")
	wsCmd := findSubcommand(root, "workspace")

	type lookup struct {
		parent *cobra.Command
		name   string
	}
	cmds := []lookup{
		{wsCmd, "up"},
		{wsCmd, "down"},
		{containerCmd, "start"},
		{containerCmd, "stop"},
		{containerCmd, "restart"},
		{containerCmd, "destroy"},
		{accessCmd, "shell"},
		{accessCmd, "ssh"},
		{accessCmd, "copy"},
		{inspectCmd, "info"},
		{inspectCmd, "status"},
		{inspectCmd, "logs"},
		{inspectCmd, "ls"},
	}
	for _, l := range cmds {
		if l.parent == nil {
			t.Fatalf("parent for %q not found", l.name)
		}
		cmd := findSubcommand(l.parent, l.name)
		if cmd == nil {
			t.Fatalf("command %q not found under %q", l.name, l.parent.Name())
		}
		if cmd.Flags().Lookup("workspace") != nil {
			t.Errorf("command %q must not have a --workspace flag", l.name)
		}
		if sh := cmd.Flags().ShorthandLookup("w"); sh != nil && sh.Name != "workdir" {
			t.Errorf("command %q binds -w to %q; -w must only ever be --workdir", l.name, sh.Name)
		}
	}

	shell := findSubcommand(accessCmd, "shell")
	sh := shell.Flags().ShorthandLookup("w")
	if sh == nil || sh.Name != "workdir" {
		t.Errorf("shell -w should be --workdir, got %v", sh)
	}
}

func TestFilterContainerNames_ByState(t *testing.T) {
	containers := []pick.Container{
		{Name: "ws-devcontainer-ssh", State: "running"},
		{Name: "ws-postgres", State: "exited"},
		{Name: "other", State: "created"},
	}

	all := filterContainerNames(containers, "", nil)
	if len(all) != 3 {
		t.Fatalf("nil keep: got %d names, want 3: %v", len(all), all)
	}

	running := filterContainerNames(containers, "", containerRunning)
	if len(running) != 1 || running[0] != "ws-devcontainer-ssh" {
		t.Errorf("running filter: got %v, want [ws-devcontainer-ssh]", running)
	}

	stopped := filterContainerNames(containers, "", func(c pick.Container) bool { return !containerRunning(c) })
	if len(stopped) != 2 {
		t.Errorf("stopped filter: got %v, want 2", stopped)
	}

	prefixed := filterContainerNames(containers, "ws-", nil)
	if len(prefixed) != 2 {
		t.Errorf("prefix filter: got %v, want 2 ws- names", prefixed)
	}
}

func TestStartStopCompletion_FilterByState(t *testing.T) {
	root := NewRootCommand("test")
	containerCmd := findSubcommand(root, "container")
	if containerCmd == nil {
		t.Fatal("container command not found")
	}
	for _, name := range []string{"start", "stop", "restart", "destroy"} {
		cmd := findSubcommand(containerCmd, name)
		if cmd == nil {
			t.Fatalf("command %q not found under container", name)
		}
		if _, ok := cmd.GetFlagCompletionFunc("container"); !ok {
			t.Errorf("expected %q to register --container completion", name)
		}
		if cmd.ValidArgsFunction == nil {
			t.Errorf("expected %q to register positional ValidArgsFunction", name)
		}
		if got, _ := cmd.ValidArgsFunction(cmd, []string{"c1"}, ""); len(got) != 0 {
			t.Errorf("expected %q positional completion to stop after 1 arg, got %v", name, got)
		}
	}
}

func TestContainerChoiceLabel_ContainsFields(t *testing.T) {
	c := pick.Container{Name: "ws-devcontainer-ssh", Image: "img:latest", State: "running", Status: "Up", Workspace: "ws"}
	label := containerChoiceLabel(c)
	for _, want := range []string{"ws-devcontainer-ssh", "ws", "img:latest"} {
		if !strings.Contains(label, want) {
			t.Errorf("label %q missing %q", label, want)
		}
	}

	// Unmanaged container (no workspace) still renders a non-empty tag.
	if tag := workspaceTag(pick.Container{}); tag == "" {
		t.Error("workspaceTag for empty workspace should not be empty")
	}
}

func TestConfigExportImport(t *testing.T) {
	tmpDir := t.TempDir()
	origCfg := &types.DevcontainerConfig{
		Mode:      types.BuildModeCustom,
		Image:     "devcontainer-cli/test:latest",
		Workspace: "my-test-workspace",
		Dockerfile: types.DockerfileConfig{
			Modules: []types.SelectedModule{
				{ID: "golang", Options: map[string]any{}},
			},
		},
		Compose: types.ComposeConfig{
			Services: []types.SelectedService{{ID: "postgres"}},
			Subnet:   "172.28.0.0/24",
		},
		Env: map[string]string{"FOO": "BAR"},
	}

	if err := domain.SaveConfig(origCfg, tmpDir); err != nil {
		t.Fatalf("failed to save config: %v", err)
	}

	// Make sure we can load and serialize
	loaded, err := domain.LoadConfig(tmpDir)
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}

	data, err := yaml.Marshal(loaded)
	if err != nil {
		t.Fatalf("failed to marshal to yaml: %v", err)
	}

	var imported types.DevcontainerConfig
	if err := yaml.Unmarshal(data, &imported); err != nil {
		t.Fatalf("failed to unmarshal from yaml: %v", err)
	}

	if imported.Workspace != origCfg.Workspace {
		t.Errorf("imported.Workspace = %q, want %q", imported.Workspace, origCfg.Workspace)
	}
	if imported.Image != origCfg.Image {
		t.Errorf("imported.Image = %q, want %q", imported.Image, origCfg.Image)
	}
	if imported.Compose.Subnet != origCfg.Compose.Subnet {
		t.Errorf("imported.Compose.Subnet = %q, want %q", imported.Compose.Subnet, origCfg.Compose.Subnet)
	}
}

// findSubcommand returns the immediate child of parent with the given name.
func findSubcommand(parent *cobra.Command, name string) *cobra.Command {
	for _, c := range parent.Commands() {
		if c.Name() == name {
			return c
		}
	}
	return nil
}

func TestProfileCommand_Exists(t *testing.T) {
	root := NewRootCommand("test")
	profileCmd := findSubcommand(root, "profile")
	if profileCmd == nil {
		t.Fatal("expected 'profile' command to be registered")
	}
	if findSubcommand(profileCmd, "list") == nil {
		t.Error("expected 'profile list' subcommand")
	}
}

func TestConfigSkillCommand_Exists(t *testing.T) {
	root := NewRootCommand("test")
	configCmd := findSubcommand(root, "config")
	if configCmd == nil {
		t.Fatal("expected 'config' command to be registered")
	}
	skillCmd := findSubcommand(configCmd, "skill")
	if skillCmd == nil {
		t.Fatal("expected 'config skill' command to be registered")
	}
	if findSubcommand(skillCmd, "list") == nil {
		t.Error("expected 'config skill list' subcommand")
	}
	if findSubcommand(skillCmd, "info") == nil {
		t.Error("expected 'config skill info' subcommand")
	}
	if findSubcommand(skillCmd, "add") == nil {
		t.Error("expected 'config skill add' subcommand")
	}
	if findSubcommand(skillCmd, "remove") == nil {
		t.Error("expected 'config skill remove' subcommand")
	}
}

func TestProfileInfoCommand_Exists(t *testing.T) {
	root := NewRootCommand("test")
	profileCmd := findSubcommand(root, "profile")
	if profileCmd == nil {
		t.Fatal("expected 'profile' command to be registered")
	}
	if findSubcommand(profileCmd, "info") == nil {
		t.Error("expected 'profile info' subcommand")
	}
}

func TestRunProfileInfo_UnknownProfileFails(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cmd := &cobra.Command{}
	if err := runProfileInfo(cmd, []string{"no-such-profile"}); err == nil {
		t.Fatal("expected an error for an unknown profile")
	}
}

func TestRunProfileInfo_KnownProfileSucceeds(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cmd := &cobra.Command{}
	if err := runProfileInfo(cmd, []string{"nodejs"}); err != nil {
		t.Fatalf("runProfileInfo: %v", err)
	}
}

func TestRunConfigSkillInfo_UnknownSkillFails(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cmd := &cobra.Command{}
	if err := runConfigSkillInfo(cmd, []string{"no-such-skill"}); err == nil {
		t.Fatal("expected an error for an unknown skill")
	}
}

func TestRunConfigSkillInfo_KnownSkillSucceeds(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cmd := &cobra.Command{}
	if err := runConfigSkillInfo(cmd, []string{"agent-browser"}); err != nil {
		t.Fatalf("runConfigSkillInfo: %v", err)
	}
}

// A user-defined skill must resolve through 'config skill info' the same way
// a built-in does.
func TestRunConfigSkillInfo_UserDefinedSkill(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := domain.SkillDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "id: my-skill\nlabel: My Skill\nref: me/my-skill\ncontext:\n  title: My Skill\n  body: Teaches X.\n"
	if err := os.WriteFile(filepath.Join(dir, "my-skill.yml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := &cobra.Command{}
	if err := runConfigSkillInfo(cmd, []string{"my-skill"}); err != nil {
		t.Fatalf("runConfigSkillInfo: %v", err)
	}
}

func TestProfileCommand_ZeroAliases(t *testing.T) {
	root := NewRootCommand("test")
	profileCmd := findSubcommand(root, "profile")
	if profileCmd == nil {
		t.Fatal("expected 'profile' command to be registered at root")
	}
	if len(profileCmd.Aliases) != 0 {
		t.Errorf("expected zero aliases on 'profile', got %v", profileCmd.Aliases)
	}
	for _, sub := range profileCmd.Commands() {
		if len(sub.Aliases) != 0 {
			t.Errorf("expected zero aliases on 'profile %s', got %v", sub.Name(), sub.Aliases)
		}
	}
}

func TestProfileCommand_IsTopLevel(t *testing.T) {
	root := NewRootCommand("test")
	if findSubcommand(root, "profile") == nil {
		t.Error("expected top-level 'profile' command")
	}
	configCmd := findSubcommand(root, "config")
	if configCmd != nil && findSubcommand(configCmd, "profile") != nil {
		t.Error("expected 'profile' to NOT be registered under 'config'")
	}
}

func TestVerboseFlagSetsDebug(t *testing.T) {
	orig := logger.Std().GetLevel()
	defer logger.SetLevel(orig)

	root := NewRootCommand("test")
	root.SetArgs([]string{"--verbose", "help"})
	if err := root.Execute(); err != nil {
		t.Fatalf("unexpected error executing root: %v", err)
	}

	if logger.Std().GetLevel() != log.DebugLevel {
		t.Errorf("expected log level to be debug, got %v", logger.Std().GetLevel())
	}
}

func TestLogLevelFlagInvalid(t *testing.T) {
	root := NewRootCommand("test")
	root.SetArgs([]string{"--log-level", "invalid-level-name", "help"})
	if err := root.Execute(); err == nil {
		t.Fatal("expected error with invalid log level, got nil")
	}
}

func TestMaybeUpdateGitignore_NoGitRepo(t *testing.T) {
	dir := t.TempDir() // no .git dir
	if err := maybeUpdateGitignore(dir, "test"); err != nil {
		t.Fatalf("expected no error for non-git dir, got: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitignore")); !os.IsNotExist(err) {
		t.Error("expected .gitignore not to be created for non-git dir")
	}
}

func TestMaybeUpdateGitignore_AlreadyPresent(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := ".dc_*/\ndevcontainer.config.json\n"
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := maybeUpdateGitignore(dir, "test"); err != nil {
		t.Fatalf("expected no error when entries already present, got: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if string(data) != existing {
		t.Errorf(".gitignore should be unchanged; got: %q", string(data))
	}
}

func TestApplyGenFlags_ProfileWithoutServices(t *testing.T) {
	config := &types.DevcontainerConfig{
		Dockerfile: types.DockerfileConfig{
			Modules: []types.SelectedModule{
				{ID: "golang"},
			},
		},
		Compose: types.ComposeConfig{
			Services: []types.SelectedService{{ID: "postgres"}},
		},
	}
	flags := &genFlags{
		profile: "nodejs",
	}

	if err := applyGenFlags(config, flags); err != nil {
		t.Fatalf("unexpected error applying gen flags: %v", err)
	}

	// The nodejs profile is github-cli + nodejs + pnpm (zellij is always-on and
	// no longer listed in profiles).
	if len(config.Dockerfile.Modules) != 3 {
		t.Errorf("expected 3 modules, got %d", len(config.Dockerfile.Modules))
	}
	if len(config.Compose.Services) != 0 {
		t.Errorf("expected 0 services after applying service-less profile, got %d: %v", len(config.Compose.Services), config.Compose.Services)
	}
}

// Under mode=profiles, --profile is the pull target (config.Remote), not a
// module bundle — applying it must not clear the project's existing DB
// services the way it does under mode=custom.
func TestApplyGenFlags_ProfileUnderModeProfilesKeepsServicesAndSetsRemote(t *testing.T) {
	config := &types.DevcontainerConfig{
		Mode: types.BuildModeProfiles,
		Compose: types.ComposeConfig{
			Services: []types.SelectedService{{ID: "postgres"}},
		},
	}
	flags := &genFlags{profile: "nodejs"}

	if err := applyGenFlags(config, flags); err != nil {
		t.Fatalf("unexpected error applying gen flags: %v", err)
	}

	if len(config.Compose.Services) != 1 || config.Compose.Services[0].ID != "postgres" {
		t.Errorf("expected postgres service to survive, got %v", config.Compose.Services)
	}
	if config.Remote == nil || config.Remote.Variant != "nodejs" {
		t.Errorf("expected Remote.Variant = nodejs, got %+v", config.Remote)
	}
}

// The same, but switching an existing custom-mode project to mode=profiles in
// one invocation (flags.mode set explicitly rather than inherited from
// config.Mode).
func TestApplyGenFlags_ProfileWithExplicitModeProfilesKeepsServices(t *testing.T) {
	config := &types.DevcontainerConfig{
		Mode: types.BuildModeCustom,
		Compose: types.ComposeConfig{
			Services: []types.SelectedService{{ID: "postgres"}},
		},
	}
	flags := &genFlags{profile: "nodejs", mode: string(types.BuildModeProfiles)}

	if err := applyGenFlags(config, flags); err != nil {
		t.Fatalf("unexpected error applying gen flags: %v", err)
	}

	if len(config.Compose.Services) != 1 || config.Compose.Services[0].ID != "postgres" {
		t.Errorf("expected postgres service to survive, got %v", config.Compose.Services)
	}
	if config.Remote == nil || config.Remote.Variant != "nodejs" {
		t.Errorf("expected Remote.Variant = nodejs, got %+v", config.Remote)
	}
}

// --profile is also what keeps this test safe to run headless: initAndConfigure
// asks about skills outside the full wizard too (see the block guarded by
// `flags.profile == ""` there), and that prompt goes through the real,
// non-injectable package-level `console` — there is no fake Prompter to hand
// it in a test. --profile short-circuits that question the same way it
// already short-circuits the build-mode/variant one, so this must keep
// setting profile whenever it exercises the !needsPrompts path with
// interactive: true.
func TestInitAndConfigure_ProfileSkipsPrompts(t *testing.T) {
	dir := t.TempDir()

	flags := &genFlags{
		profile:     "nodejs",
		interactive: true,
	}

	svc := service.GenerateService{}

	config, err := initAndConfigure(dir, flags, svc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(config.Dockerfile.Modules) != 3 {
		t.Errorf("expected 3 modules from early-resolved profile, got %d", len(config.Dockerfile.Modules))
	}
}

// Supplying --skill must skip the interactive skills question even outside
// the full wizard — like --profile, it is one more way to avoid the real,
// non-injectable `console` prompt that block would otherwise trigger in a
// test binary.
func TestInitAndConfigure_ExplicitSkillsSkipsPrompt(t *testing.T) {
	dir := t.TempDir()
	flags := &genFlags{
		interactive: true,
		withModules: []string{"nodejs"},
		skills:      []types.SkillID{types.SkillAgentBrowser},
	}
	svc := service.GenerateService{}

	config, err := initAndConfigure(dir, flags, svc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(config.Skills.Skills) != 1 || config.Skills.Skills[0] != types.SkillAgentBrowser {
		t.Errorf("expected the explicit skill to be applied, got %+v", config.Skills.Skills)
	}
}

func TestValidateConfig_DisambiguatesCollidingWorkspace(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	// A different project already claims the workspace name "api".
	if err := domain.SaveRegistry([]domain.ImageEntry{{ProjectDir: "/some/other/api", Workspace: "api"}}); err != nil {
		t.Fatal(err)
	}
	cwd := filepath.Join(t.TempDir(), "api")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	config := &types.DevcontainerConfig{Workspace: "api", Mode: types.BuildModeCustom, Image: "api:local"}
	flags := &genFlags{interactive: true} // keepWorkspace false → auto-uniquify
	if err := validateConfig(cwd, config, flags, service.GenerateService{}); err != nil {
		t.Fatalf("validateConfig: %v", err)
	}
	if !strings.HasPrefix(config.Workspace, "api-") || config.Workspace == "api" {
		t.Errorf("expected a disambiguated 'api-<hash>' workspace, got %q", config.Workspace)
	}
}

func TestValidateConfig_KeepsPinnedWorkspaceOnCollision(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := domain.SaveRegistry([]domain.ImageEntry{{ProjectDir: "/some/other/api", Workspace: "api"}}); err != nil {
		t.Fatal(err)
	}
	cwd := filepath.Join(t.TempDir(), "api")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	config := &types.DevcontainerConfig{Workspace: "api", Mode: types.BuildModeCustom, Image: "api:local"}
	flags := &genFlags{interactive: true, keepWorkspace: true} // pinned → warn, don't rewrite
	if err := validateConfig(cwd, config, flags, service.GenerateService{}); err != nil {
		t.Fatalf("validateConfig: %v", err)
	}
	if config.Workspace != "api" {
		t.Errorf("pinned workspace must not be rewritten, got %q", config.Workspace)
	}
}

// mode=profiles rejects a [local]-only --profile (e.g. a user profile): it has no
// published image, so the pull would just fail — caught here instead, once
// the effective mode is known, not eagerly at flag-parse time (where the same
// --profile is valid for mode=custom).
func TestValidateConfig_ModeProfilesRejectsLocalOnlyProfile(t *testing.T) {
	writeLocalOnlyUserProfile(t, "local-only")
	cwd := t.TempDir()
	config := &types.DevcontainerConfig{
		Workspace: "ws",
		Mode:      types.BuildModeProfiles,
		Remote:    &types.RemoteConfig{Variant: "local-only"},
	}
	flags := &genFlags{interactive: true, keepWorkspace: true}
	err := validateConfig(cwd, config, flags, service.GenerateService{})
	if err == nil {
		t.Fatal("expected an error for a [local]-only profile under mode=profiles")
	}
}

// mode=profiles rejects "ssh": the full image it named is no longer published,
// so accepting it would only start a pull that fails.
func TestValidateConfig_ModeProfilesRejectsSSH(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cwd := t.TempDir()
	config := &types.DevcontainerConfig{
		Workspace: "ws",
		Mode:      types.BuildModeProfiles,
		Remote:    &types.RemoteConfig{Variant: "ssh"},
	}
	flags := &genFlags{interactive: true, keepWorkspace: true}
	if err := validateConfig(cwd, config, flags, service.GenerateService{}); err == nil {
		t.Fatal("expected an error for --profile ssh under mode=profiles")
	}
}

func TestValidateConfig_ModeProfilesRejectsMultipleProfiles(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cwd := t.TempDir()
	config := &types.DevcontainerConfig{
		Workspace: "ws",
		Mode:      types.BuildModeProfiles,
		Remote:    &types.RemoteConfig{Variant: "nodejs"},
	}
	flags := &genFlags{interactive: true, keepWorkspace: true, profile: "nodejs,python"}
	err := validateConfig(cwd, config, flags, service.GenerateService{})
	if err == nil {
		t.Fatal("expected error when passing multiple profiles to mode=profiles")
	}
	if !strings.Contains(err.Error(), "accepts exactly one profile") {
		t.Errorf("expected error to mention accepting exactly one profile, got: %v", err)
	}
}

func TestApplyGenFlags_ComposeTwoProfiles(t *testing.T) {
	config := &types.DevcontainerConfig{
		Mode: types.BuildModeCustom,
		Compose: types.ComposeConfig{
			Services: []types.SelectedService{{ID: "postgres"}},
		},
	}
	flags := &genFlags{
		profile: "nodejs,go",
	}

	if err := applyGenFlags(config, flags); err != nil {
		t.Fatalf("unexpected error applying gen flags: %v", err)
	}

	// nodejs: github-cli, nodejs, pnpm
	// go: github-cli, go
	// union: github-cli, nodejs, pnpm, go
	if len(config.Dockerfile.Modules) != 4 {
		t.Errorf("expected 4 modules from composed profiles, got %d: %v", len(config.Dockerfile.Modules), config.Dockerfile.Modules)
	}
	wantIDs := []types.ModuleID{types.ModuleGithubCli, types.ModuleNodejs, types.ModulePnpm, types.ModuleGolang}
	for i, want := range wantIDs {
		if config.Dockerfile.Modules[i].ID != want {
			t.Errorf("module[%d] = %q, want %q", i, config.Dockerfile.Modules[i].ID, want)
		}
	}
	if len(config.Compose.Services) != 0 {
		t.Errorf("expected 0 services after applying profile bundle, got %d", len(config.Compose.Services))
	}
}

func TestApplyGenFlags_InvalidProfileReturnsError(t *testing.T) {
	config := &types.DevcontainerConfig{
		Mode: types.BuildModeCustom,
	}
	flags := &genFlags{
		profile: "unknown-profile-xyz",
	}
	if err := applyGenFlags(config, flags); err == nil {
		t.Error("expected applyGenFlags to return error for unknown profile, got nil")
	}
}

func TestParseGenFlags_ComposedProfilesWithUserProfile(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configDir)

	userProfDir := filepath.Join(configDir, "devcontainer-cli", "profiles", "my-tools")
	if err := os.MkdirAll(userProfDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userProfDir, "setup.sh"), []byte("#!/bin/bash\necho hi"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `id: my-tools
modules:
  - sqlite
scripts:
  - file: setup.sh
    when: build
skills:
  - agent-browser
ports:
  - "8080:80"
`
	if err := os.WriteFile(filepath.Join(userProfDir, "profile.yml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := NewRootCommand("dev")
	if err := cmd.Flags().Set("profile", "python,my-tools"); err != nil {
		t.Fatal(err)
	}
	flags, err := parseGenFlags(cmd)
	if err != nil {
		t.Fatalf("parseGenFlags: %v", err)
	}

	if !slices.Contains(flags.profileModules, "python") || !slices.Contains(flags.profileModules, "sqlite") {
		t.Errorf("expected profile modules to contain python and sqlite, got: %v", flags.profileModules)
	}
	if len(flags.scripts) != 1 || flags.scripts[0].File != "setup.sh" {
		t.Errorf("expected script from user profile, got: %+v", flags.scripts)
	}
	if !slices.Contains(flags.profileSkills, types.SkillID("agent-browser")) {
		t.Errorf("expected agent-browser skill, got: %v", flags.profileSkills)
	}
	if !slices.Contains(flags.profilePorts, "8080:80") {
		t.Errorf("expected 8080:80 port, got: %v", flags.profilePorts)
	}
}

func TestParseGenFlags_ModeProfilesRejectsMultipleProfiles(t *testing.T) {
	cmd := NewRootCommand("dev")
	if err := cmd.Flags().Set("mode", "profiles"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Flags().Set("profile", "nodejs,python"); err != nil {
		t.Fatal(err)
	}
	_, err := parseGenFlags(cmd)
	if err == nil {
		t.Fatal("expected parseGenFlags to fail for mode=profiles with multiple profiles")
	}
	if !strings.Contains(err.Error(), "accepts exactly one profile") {
		t.Errorf("expected error to mention accepting exactly one profile, got: %v", err)
	}
}

func TestCompleteCSV_Profiles(t *testing.T) {
	all := []string{"go", "nodejs", "python"}
	got := completeCSV("nodejs,", all)
	want := []string{"nodejs,go", "nodejs,python"}
	if !slices.Equal(got, want) {
		t.Errorf("completeCSV = %v, want %v", got, want)
	}
}

func TestProfileCommand_CreateAndCopy(t *testing.T) {
	root := NewRootCommand("test")
	profileCmd := findSubcommand(root, "profile")
	if profileCmd == nil {
		t.Fatal("expected 'profile' command to be registered")
	}

	// Verify all subcommands exist
	subcommands := map[string]bool{}
	for _, sub := range profileCmd.Commands() {
		subcommands[sub.Name()] = true
	}

	for _, name := range []string{"list", "create", "copy", "remove"} {
		if !subcommands[name] {
			t.Errorf("expected profile subcommand %q to exist", name)
		}
	}
}

func TestProfileCreate_NoInteractiveFails(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpHome)

	root := NewRootCommand("test")
	root.SetArgs([]string{"profile", "create", "--no-interactive"})
	if err := root.Execute(); err == nil {
		t.Fatal("expected error: 'profile create' must fail in --no-interactive mode")
	}
}

func TestProfileCreate_RejectsPositionalArg(t *testing.T) {
	// create no longer takes a positional id; the id is prompted interactively.
	root := NewRootCommand("test")
	root.SetArgs([]string{"profile", "create", "some-id"})
	if err := root.Execute(); err == nil {
		t.Fatal("expected error: 'profile create' no longer accepts a positional profile id")
	}
}

// isolateGit keeps the profile store's automatic commits away from the
// developer's own git configuration.
func isolateGit(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

func TestProfileCopy(t *testing.T) {
	isolateGit(t)
	tmpHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpHome)

	root := NewRootCommand("test")
	// Copy 'nodejs' (builtin) to 'my-copied-nodejs' with --no-interactive
	root.SetArgs([]string{"profile", "copy", "nodejs", "my-copied-nodejs", "--no-interactive"})

	// Run command
	if err := root.Execute(); err != nil {
		t.Fatalf("unexpected error executing profile copy: %v", err)
	}

	copiedPath := filepath.Join(tmpHome, "devcontainer-cli", "profiles", "my-copied-nodejs", "profile.yml")
	if _, err := os.Stat(copiedPath); os.IsNotExist(err) {
		t.Fatalf("expected copied profile file to exist at %s, but it does not", copiedPath)
	}

	data, err := os.ReadFile(copiedPath)
	if err != nil {
		t.Fatalf("failed to read copied profile file: %v", err)
	}

	var p catalog.Profile
	if err := yaml.Unmarshal(data, &p); err != nil {
		t.Fatalf("failed to unmarshal copied profile: %v", err)
	}

	if p.ID != "my-copied-nodejs" {
		t.Errorf("expected copied profile ID to be %q, got %q", "my-copied-nodejs", p.ID)
	}

	// It should copy modules from built-in nodejs profile
	if len(p.Modules) == 0 {
		t.Error("expected copied profile to have modules from 'nodejs' profile")
	}
}

// The config dir is one git repository versioning profiles/, and the copy is
// its last commit.
func TestProfileCopy_RecordsGitCommit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	isolateGit(t)
	tmpHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpHome)

	root := NewRootCommand("test")
	root.SetArgs([]string{"profile", "copy", "nodejs", "my-node", "--no-interactive"})
	if err := root.Execute(); err != nil {
		t.Fatalf("unexpected error executing profile copy: %v", err)
	}

	configDir := filepath.Join(tmpHome, "devcontainer-cli")
	if _, err := os.Stat(filepath.Join(configDir, ".git")); err != nil {
		t.Fatalf("expected the config directory to be a git repository: %v", err)
	}
	out, err := exec.Command("git", "-C", configDir, "log", "-1", "--format=%s", "--name-only").Output()
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	if got, want := strings.TrimSpace(string(out)), "feat(profile): copy nodejs to my-node\n\nprofiles/my-node/profile.yml"; got != want {
		t.Errorf("expected last commit %q, got %q", want, got)
	}
}

// Copying a profile that carries scripts has to copy the scripts too, or the
// copy would reference files that only exist in the source profile.
func TestProfileCopy_CarriesScripts(t *testing.T) {
	isolateGit(t)
	tmpHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpHome)

	srcDir := filepath.Join(tmpHome, "devcontainer-cli", "profiles", "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "id: src\nmodules: [github-cli]\nscripts:\n  - file: setup.sh\n    when: start\n"
	if err := os.WriteFile(filepath.Join(srcDir, "profile.yml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "setup.sh"), []byte("#!/bin/sh\necho hi\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	root := NewRootCommand("test")
	root.SetArgs([]string{"profile", "copy", "src", "dst", "--no-interactive"})
	if err := root.Execute(); err != nil {
		t.Fatalf("unexpected error executing profile copy: %v", err)
	}

	dstDir := filepath.Join(tmpHome, "devcontainer-cli", "profiles", "dst")
	if _, err := os.Stat(filepath.Join(dstDir, "profile.yml")); err != nil {
		t.Fatalf("expected copied profile manifest: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "setup.sh")); err != nil {
		t.Fatalf("expected the script to be copied alongside the manifest: %v", err)
	}
}

func TestProfileRemove_UserProfile(t *testing.T) {
	isolateGit(t)
	tmpHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpHome)
	profilesDir := filepath.Join(tmpHome, "devcontainer-cli", "profiles")
	if err := os.MkdirAll(profilesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(profilesDir, "scratch")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "profile.yml"), []byte("id: scratch\nmodules: [github-cli]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	root := NewRootCommand("test")
	root.SetArgs([]string{"profile", "remove", "scratch", "--yes"})
	if err := root.Execute(); err != nil {
		t.Fatalf("unexpected error removing profile: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Errorf("expected profile directory %s to be deleted", target)
	}
}

// A directory-shaped profile owns its scripts, so removing it takes the whole
// directory rather than leaving the scripts orphaned.
func TestProfileRemove_DirectoryShaped(t *testing.T) {
	isolateGit(t)
	tmpHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpHome)
	dir := filepath.Join(tmpHome, "devcontainer-cli", "profiles", "withscripts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "profile.yml"), []byte("id: withscripts\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "x.sh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	root := NewRootCommand("test")
	root.SetArgs([]string{"profile", "remove", "withscripts", "--yes"})
	if err := root.Execute(); err != nil {
		t.Fatalf("unexpected error removing profile: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("expected profile directory %s to be deleted", dir)
	}
}

func TestProfileRemove_BuiltinIsRejected(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpHome)

	root := NewRootCommand("test")
	root.SetArgs([]string{"profile", "remove", "nodejs", "--yes"})
	if err := root.Execute(); err == nil {
		t.Fatal("expected error: built-in profile 'nodejs' must not be removable")
	}
}

func TestProfileRemove_UnknownFails(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpHome)

	root := NewRootCommand("test")
	root.SetArgs([]string{"profile", "remove", "does-not-exist", "--yes"})
	if err := root.Execute(); err == nil {
		t.Fatal("expected error removing a non-existent user profile")
	}
}

// scriptedAliasPrompter is a fake aliasPrompter: it returns a canned Select
// choice and, for the rename branch, a canned alias from AskDefault.
type scriptedAliasPrompter struct {
	selectValue string
	renameTo    string
	selectErr   error
}

func (p scriptedAliasPrompter) Select(_ string, _ []service.Option, initial service.Option) (service.Option, error) {
	if p.selectErr != nil {
		return service.Option{}, p.selectErr
	}
	return service.Option{Value: p.selectValue}, nil
}

func (p scriptedAliasPrompter) AskDefault(_ string, initial string, validate func(string) error) (string, error) {
	val := p.renameTo
	if val == "" {
		val = initial
	}
	if validate != nil {
		if err := validate(val); err != nil {
			return "", err
		}
	}
	return val, nil
}

// In assume-yes mode an existing alias is overwritten without prompting,
// preserving the previous non-interactive default.
func TestResolveAliasConflict_AssumeYesOverwrites(t *testing.T) {
	f := &setupSshFlags{alias: "myws", assumeYes: true}
	// A prompter that would explode if consulted proves assume-yes short-circuits.
	got, err := resolveAliasConflict(scriptedAliasPrompter{selectErr: errProbe}, f)
	if err != nil {
		t.Fatalf("resolveAliasConflict: %v", err)
	}
	if got != aliasOverwrite {
		t.Errorf("assume-yes action = %v, want aliasOverwrite", got)
	}
	if f.alias != "myws" {
		t.Errorf("assume-yes must not rename alias, got %q", f.alias)
	}
}

var errProbe = fmtError("prompter should not be consulted")

type fmtError string

func (e fmtError) Error() string { return string(e) }

func TestResolveAliasConflict_Overwrite(t *testing.T) {
	f := &setupSshFlags{alias: "myws"}
	got, err := resolveAliasConflict(scriptedAliasPrompter{selectValue: "overwrite"}, f)
	if err != nil {
		t.Fatalf("resolveAliasConflict: %v", err)
	}
	if got != aliasOverwrite {
		t.Errorf("action = %v, want aliasOverwrite", got)
	}
	if f.alias != "myws" {
		t.Errorf("overwrite must keep alias, got %q", f.alias)
	}
}

func TestResolveAliasConflict_Skip(t *testing.T) {
	f := &setupSshFlags{alias: "myws"}
	got, err := resolveAliasConflict(scriptedAliasPrompter{selectValue: "skip"}, f)
	if err != nil {
		t.Fatalf("resolveAliasConflict: %v", err)
	}
	if got != aliasSkip {
		t.Errorf("action = %v, want aliasSkip", got)
	}
}

// Choosing "rename" prompts for a new alias and updates f.alias so the caller
// rebuilds (and re-checks) the block under the new name.
func TestResolveAliasConflict_RenameUpdatesAlias(t *testing.T) {
	f := &setupSshFlags{alias: "myws"}
	got, err := resolveAliasConflict(scriptedAliasPrompter{selectValue: "rename", renameTo: "myws-2"}, f)
	if err != nil {
		t.Fatalf("resolveAliasConflict: %v", err)
	}
	if got != aliasRename {
		t.Errorf("action = %v, want aliasRename", got)
	}
	if f.alias != "myws-2" {
		t.Errorf("rename should set alias to %q, got %q", "myws-2", f.alias)
	}
}

func TestValidateAliasName(t *testing.T) {
	cases := []struct {
		in      string
		wantErr bool
	}{
		{"myws", false},
		{"", true},
		{"   ", true},
	}
	for _, c := range cases {
		err := validateAliasName(c.in)
		if (err != nil) != c.wantErr {
			t.Errorf("validateAliasName(%q) err=%v, wantErr=%v", c.in, err, c.wantErr)
		}
	}
}

// The generated local block must scope host-key verification to the CLI-managed
// known_hosts: a devcontainer regenerates its host keys on every image rebuild
// while keeping the same IP, which otherwise makes ssh abort with "REMOTE HOST
// IDENTIFICATION HAS CHANGED" against the user's global known_hosts.
func TestBuildConfigBlock_LocalPinsManagedKnownHosts(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cmd := newSshCommand()
	f, err := collectSetupSshFlags(cmd)
	if err != nil {
		t.Fatalf("collectSetupSshFlags: %v", err)
	}
	if f.knownHosts != domain.ManagedKnownHostsPath() {
		t.Errorf("knownHosts = %q, want the managed path %q", f.knownHosts, domain.ManagedKnownHostsPath())
	}
	f.alias, f.user = "myws", "devuser"

	block, err := buildConfigBlock(sshdefaults.ModeLocal, f, installResult{hostname: "172.25.1.30"}, sshdefaults.KindWorkspace, "myws")
	if err != nil {
		t.Fatalf("buildConfigBlock(local): %v", err)
	}
	for _, want := range []string{
		"UserKnownHostsFile " + domain.ManagedKnownHostsPath(),
		"StrictHostKeyChecking accept-new",
		"HashKnownHosts no",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("local block missing %q:\n%s", want, block)
		}
	}
}

// The exported remote block lands in another machine's ~/.ssh/config, so — like
// IdentityFile — its known_hosts path must be ~-relative, never this host's.
func TestEmitRemoteConfig_KnownHostsIsTildeRelative(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "id_devcontainer")
	if err := os.WriteFile(keyPath, []byte("PRIV-KEY"), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	if err := os.WriteFile(keyPath+".pub", []byte("ssh-ed25519 PUB"), 0o644); err != nil {
		t.Fatalf("write pub: %v", err)
	}

	f := &setupSshFlags{
		alias:      "myws",
		user:       "devuser",
		key:        keyPath,
		knownHosts: filepath.Join(dir, "known_hosts"),
		remote:     "user@host",
		container:  "myws-devcontainer-ssh",
	}

	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout = w
	emitErr := emitRemoteConfig(service.SshService{Report: console}, f, sshdefaults.KindWorkspace, "myws")
	_ = w.Close()
	os.Stdout = orig
	if emitErr != nil {
		t.Fatalf("emitRemoteConfig: %v", emitErr)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read captured stdout: %v", err)
	}
	got := string(out)

	if !strings.Contains(got, "UserKnownHostsFile "+sshdefaults.RemoteKnownHostsPath) {
		t.Errorf("remote block should point at %s:\n%s", sshdefaults.RemoteKnownHostsPath, got)
	}
	if strings.Contains(got, dir) {
		t.Errorf("remote output must not leak this host's absolute paths:\n%s", got)
	}
	// The rewrite is local to the render; f keeps this host's managed path.
	if f.knownHosts == sshdefaults.RemoteKnownHostsPath {
		t.Error("emitRemoteConfig mutated f.knownHosts")
	}
}

func TestStaticCompletion(t *testing.T) {
	fn := staticCompletion("bash", "zsh", "sh")
	got, directive := fn(nil, nil, "")
	if directive != cobra.ShellCompDirectiveNoFileComp {
		t.Errorf("directive=%v, want NoFileComp", directive)
	}
	want := []string{"bash", "zsh", "sh"}
	if !slices.Equal(got, want) {
		t.Errorf("staticCompletion items=%v, want %v", got, want)
	}

	empty := staticCompletion()
	if items, _ := empty(nil, nil, "x"); len(items) != 0 {
		t.Errorf("empty staticCompletion returned %v", items)
	}
}

// A subnet clash is resolved the same way in both modes when the subnet is the
// built-in default: nothing is being decided for the user, so --no-interactive
// must not turn an automatic reassignment into an error.
func TestResolveSubnet(t *testing.T) {
	taken, ok := domain.ParseCidr(domain.DefaultSubnet)
	if !ok {
		t.Fatal("parsing the default subnet")
	}
	used := []domain.CidrRange{*taken}
	pinned := "10.42.0.0/28"
	pinnedTaken, _ := domain.ParseCidr(pinned)

	cases := []struct {
		name        string
		subnet      string
		used        []domain.CidrRange
		interactive bool
		wantMoved   bool
		wantErr     bool
	}{
		{name: "free subnet is kept", subnet: domain.DefaultSubnet, used: nil},
		{name: "default moves when interactive", subnet: domain.DefaultSubnet, used: used, interactive: true, wantMoved: true},
		{name: "default moves when non-interactive", subnet: domain.DefaultSubnet, used: used, wantMoved: true},
		{name: "pinned moves when interactive", subnet: pinned, used: []domain.CidrRange{*pinnedTaken}, interactive: true, wantMoved: true},
		{name: "pinned errors when non-interactive", subnet: pinned, used: []domain.CidrRange{*pinnedTaken}, wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := resolveSubnet(c.subnet, c.used, c.interactive)
			if c.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got subnet %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveSubnet: %v", err)
			}
			if moved := got != c.subnet; moved != c.wantMoved {
				t.Errorf("subnet = %q (moved=%v), want moved=%v", got, moved, c.wantMoved)
			}
			if got == "" {
				t.Error("a resolved subnet must never be empty")
			}
		})
	}
}

func TestImageCommand_StructureAndFlags(t *testing.T) {
	root := NewRootCommand("test")
	var imageCmd *cobra.Command
	for _, c := range root.Commands() {
		if c.Name() == "image" {
			imageCmd = c
			break
		}
	}
	if imageCmd == nil {
		t.Fatal("image command not registered")
	}

	subWant := []string{"list", "info", "create", "build", "pull", "export", "remove", "update"}
	subHave := map[string]bool{}
	for _, c := range imageCmd.Commands() {
		subHave[c.Name()] = true
	}
	for _, name := range subWant {
		if !subHave[name] {
			t.Errorf("expected image subcommand %q to be registered", name)
		}
	}

	createCmd, _, err := imageCmd.Find([]string{"create"})
	if err != nil {
		t.Fatalf("finding image create: %v", err)
	}
	for _, flag := range []string{"from-profile", "remote", "tag", "label"} {
		if createCmd.Flags().Lookup(flag) == nil {
			t.Errorf("image create must have flag --%s", flag)
		}
	}

	removeCmd, _, err := imageCmd.Find([]string{"remove"})
	if err != nil {
		t.Fatalf("finding image remove: %v", err)
	}
	if removeCmd.Flags().Lookup("keep-docker-image") == nil {
		t.Error("image remove must have flag --keep-docker-image")
	}
}

func TestSSHAndForwardCommandsRegisterFlagCompletions(t *testing.T) {
	root := NewRootCommand("test")

	cases := []struct {
		path  []string
		flags []string
	}{
		{path: []string{"access", "ssh"}, flags: []string{"user", "container"}},
		{path: []string{"access", "ssh", "via"}, flags: []string{"user"}},
		{path: []string{"access", "forward"}, flags: []string{"user", "alias", "container"}},
		{path: []string{"access", "forward", "via"}, flags: []string{"user", "alias"}},
		{path: []string{"agent", "ssh"}, flags: []string{"user", "container"}},
		{path: []string{"agent", "ssh", "via"}, flags: []string{"user"}},
		{path: []string{"agent", "forward"}, flags: []string{"user", "alias", "container"}},
		{path: []string{"agent", "forward", "via"}, flags: []string{"user", "alias"}},
	}

	for _, tc := range cases {
		t.Run(strings.Join(tc.path, "_"), func(t *testing.T) {
			cmd, _, err := root.Find(tc.path)
			if err != nil || cmd == nil {
				t.Fatalf("command %v not found: %v", tc.path, err)
			}
			for _, flag := range tc.flags {
				if _, ok := cmd.GetFlagCompletionFunc(flag); !ok {
					t.Errorf("%v must register completion for --%s", tc.path, flag)
				}
			}
		})
	}
}

func TestContainerCommand_Subcommands(t *testing.T) {
	root := NewRootCommand("test")
	containerCmd := findSubcommand(root, "container")
	if containerCmd == nil {
		t.Fatal("container command not registered")
	}

	have := map[string]bool{}
	for _, c := range containerCmd.Commands() {
		have[c.Name()] = true
	}
	for _, want := range []string{"run", "start", "stop", "restart", "destroy"} {
		if !have[want] {
			t.Errorf("expected container subcommand %q to be registered", want)
		}
	}

	wsCmd := findSubcommand(root, "workspace")
	if wsCmd == nil {
		t.Fatal("workspace command not registered")
	}
	for _, moved := range []string{"start", "stop", "restart"} {
		if findSubcommand(wsCmd, moved) != nil {
			t.Errorf("workspace must NOT register %q (moved to container)", moved)
		}
	}
	wsDestroy := findSubcommand(wsCmd, "destroy")
	if wsDestroy == nil || wsDestroy.Flags().Lookup("container") != nil {
		t.Errorf("workspace destroy must exist and must NOT register --container")
	}
	agentCmd := findSubcommand(root, "agent")
	agentDestroy := findSubcommand(agentCmd, "destroy")
	if agentDestroy == nil || agentDestroy.Flags().Lookup("container") == nil {
		t.Errorf("agent destroy must keep --container")
	}
}

func TestResolveLifecycleContainer(t *testing.T) {
	cases := []struct {
		name    string
		flag    string
		setFlag bool
		args    []string
		want    string
		wantErr string
	}{
		{name: "neither provided", want: ""},
		{name: "positional arg", args: []string{"dc-python"}, want: "dc-python"},
		{name: "trimmed positional arg", args: []string{"  dc-python  "}, want: "dc-python"},
		{name: "flag only", flag: "dc-node", setFlag: true, want: "dc-node"},
		{name: "matching positional and flag", flag: "dc-node", setFlag: true, args: []string{"dc-node"}, want: "dc-node"},
		{name: "conflicting positional and flag", flag: "dc-node", setFlag: true, args: []string{"dc-python"}, wantErr: "cannot specify both"},
		{name: "empty flag", flag: "   ", setFlag: true, wantErr: "container name cannot be empty"},
		{name: "empty positional", args: []string{"   "}, wantErr: "container name cannot be empty"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := &cobra.Command{Use: "test"}
			addContainerFlag(cmd)
			if tc.setFlag {
				if err := cmd.Flags().Set("container", tc.flag); err != nil {
					t.Fatal(err)
				}
			}
			got, err := resolveLifecycleContainer(cmd, tc.args)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("resolveLifecycleContainer() err = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveLifecycleContainer() unexpected err = %v", err)
			}
			if got != tc.want {
				t.Errorf("resolveLifecycleContainer() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestContainerDestroyRequiresContainerName(t *testing.T) {
	for _, args := range [][]string{
		{"destroy"},
		{"destroy", "--yes"},
		{"destroy", "--no-interactive"},
	} {
		cmd := newContainerCommand()
		cmd.SetArgs(args)
		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), "container name is required") {
			t.Errorf("args %v: got err=%v, want 'container name is required'", args, err)
		}
	}
}

func TestContainerLifecycle_PositionalFlagAndFallback(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)
	workspace := resolveWorkspace(tempDir)
	composeDir := filepath.Join(tempDir, ".dc_"+workspace, "build")
	if err := os.MkdirAll(composeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	composeFile := filepath.Join(composeDir, "docker-compose.yml")
	if err := os.WriteFile(composeFile, []byte("services:\n  devcontainer:\n    image: alpine\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, verb := range []string{"start", "stop", "restart"} {
		t.Run(verb+"/positional", func(t *testing.T) {
			runner := &buildStatusRunner{buildStatus: 0}
			docker.SetRunner(runner)
			docker.ResetDockerCache()
			t.Cleanup(func() {
				docker.ResetRunner()
				docker.ResetDockerCache()
			})

			cmd := newContainerCommand()
			cmd.SetArgs([]string{verb, "dc-python"})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			want := []string{"docker", verb, "dc-python"}
			if len(runner.calls) != 1 || !slices.Equal(runner.calls[0], want) {
				t.Errorf("calls = %v, want [%v]", runner.calls, want)
			}
		})

		t.Run(verb+"/flag", func(t *testing.T) {
			runner := &buildStatusRunner{buildStatus: 0}
			docker.SetRunner(runner)
			docker.ResetDockerCache()
			t.Cleanup(func() {
				docker.ResetRunner()
				docker.ResetDockerCache()
			})

			cmd := newContainerCommand()
			cmd.SetArgs([]string{verb, "-c", "dc-node"})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			want := []string{"docker", verb, "dc-node"}
			if len(runner.calls) != 1 || !slices.Equal(runner.calls[0], want) {
				t.Errorf("calls = %v, want [%v]", runner.calls, want)
			}
		})

		t.Run(verb+"/workspace_fallback", func(t *testing.T) {
			runner := &buildStatusRunner{buildStatus: 0}
			docker.SetRunner(runner)
			docker.ResetDockerCache()
			t.Cleanup(func() {
				docker.ResetRunner()
				docker.ResetDockerCache()
			})

			cmd := newContainerCommand()
			cmd.SetArgs([]string{verb})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			want := []string{"docker", "compose", "-f", composeFile, verb}
			if len(runner.calls) != 1 || !slices.Equal(runner.calls[0], want) {
				t.Errorf("calls = %v, want [%v]", runner.calls, want)
			}
		})
	}
}

func TestLocalCompletionHelpers_SkipEnsureDockerAndSetTimeout(t *testing.T) {
	docker.SetCompletionCacheDir(t.TempDir())
	t.Cleanup(func() {
		docker.SetCompletionCacheDir("")
		docker.ResetRunner()
		docker.ResetDockerCache()
	})

	runner := &completionCmdMockRunner{
		stdoutByCmd: map[string]string{
			"ps":     `{"Names":"myws-devcontainer-ssh","Image":"img","Status":"Up","State":"running","Labels":"dev.devcontainer-installer.managed=true","Ports":""}`,
			"exec":   "src/\nREADME.md\n",
			"images": "devcontainer-cli/myws:latest\tsha256:abc\n",
		},
	}

	t.Run("completeContainerPath", func(t *testing.T) {
		runner.sawVersion = false
		runner.hasDeadline = false
		docker.SetRunner(runner)
		docker.ResetDockerCache()

		got, directive := completeContainerPath("myws-devcontainer-ssh", "s")
		if directive != cobra.ShellCompDirectiveNoSpace || !slices.Equal(got, []string{"src/"}) {
			t.Errorf("completeContainerPath = (%v, %v), want ([src/], NoSpace)", got, directive)
		}
		if runner.sawVersion {
			t.Error("expected completeContainerPath to skip EnsureDocker")
		}
		if !runner.hasDeadline {
			t.Error("expected completeContainerPath to run with timeout deadline")
		}
	})

	t.Run("managedContainerNames", func(t *testing.T) {
		runner.sawVersion = false
		runner.hasDeadline = false
		docker.SetRunner(runner)
		docker.ResetDockerCache()

		got, _ := managedContainerNames("myws", containerRunning)
		if !slices.Equal(got, []string{"myws-devcontainer-ssh"}) {
			t.Errorf("managedContainerNames = %v, want [myws-devcontainer-ssh]", got)
		}
		if runner.sawVersion {
			t.Error("expected managedContainerNames to skip EnsureDocker")
		}
		if !runner.hasDeadline {
			t.Error("expected managedContainerNames to run with timeout deadline")
		}
	})

	t.Run("completeManagedContainerArgs", func(t *testing.T) {
		runner.sawVersion = false
		runner.hasDeadline = false
		docker.SetRunner(runner)
		docker.ResetDockerCache()

		got, _ := completeManagedContainerArgs(nil, []string{"other"}, "")
		if !slices.Equal(got, []string{"myws-devcontainer-ssh"}) {
			t.Errorf("completeManagedContainerArgs = %v, want [myws-devcontainer-ssh]", got)
		}
		if runner.sawVersion {
			t.Error("expected completeManagedContainerArgs to skip EnsureDocker")
		}
		if !runner.hasDeadline {
			t.Error("expected completeManagedContainerArgs to run with timeout deadline")
		}
	})

	t.Run("completeManagedImageArgs", func(t *testing.T) {
		imgRunner := &completionCmdMockRunner{
			handleFn: func(args []string) (int, string, string) {
				if slices.Contains(args, "images") && !slices.Contains(args, "label="+types.LabelKind+"="+types.ImageKindNamed) {
					return 0, "devcontainer-cli/myws:latest\tsha256:abc\n", ""
				}
				return 0, "", ""
			},
		}
		docker.SetRunner(imgRunner)
		docker.ResetDockerCache()

		got, _ := completeManagedImageArgs(nil, nil, "devcontainer-cli/")
		if !slices.Equal(got, []string{"devcontainer-cli/myws:latest"}) {
			t.Errorf("completeManagedImageArgs = %v, want [devcontainer-cli/myws:latest]", got)
		}
		if imgRunner.sawVersion {
			t.Error("expected completeManagedImageArgs to skip EnsureDocker")
		}
		if !imgRunner.hasDeadline {
			t.Error("expected completeManagedImageArgs to run with timeout deadline")
		}
	})

	t.Run("completeAnyContainerArgs", func(t *testing.T) {
		netRunner := &completionCmdMockRunner{
			stdoutByCmd: map[string]string{
				"ps": "c1\nc2\n",
			},
		}
		docker.SetRunner(netRunner)
		docker.ResetDockerCache()

		got, _ := completeAnyContainerArgs(nil, []string{"c1"}, "")
		if !slices.Equal(got, []string{"c2"}) {
			t.Errorf("completeAnyContainerArgs = %v, want [c2]", got)
		}
		if netRunner.sawVersion {
			t.Error("expected completeAnyContainerArgs to skip EnsureDocker")
		}
		if !netRunner.hasDeadline {
			t.Error("expected completeAnyContainerArgs to run with timeout deadline")
		}
	})
}

func TestCompleteViaArgs_PrewarmsUsersOnContainerStep(t *testing.T) {
	docker.SetCompletionCacheDir(t.TempDir())
	t.Cleanup(func() {
		docker.SetCompletionCacheDir("")
		docker.SetCompletionRefreshHook(nil)
		docker.ResetRunner()
		docker.ResetDockerCache()
	})

	runner := &completionCmdMockRunner{
		stdoutByCmd: map[string]string{
			"ps": strings.Join([]string{
				`{"Names":"c1","Image":"img","Status":"Up","State":"running","Labels":"","Ports":""}`,
				`{"Names":"c-stopped","Image":"img","Status":"Exited (0)","State":"exited","Labels":"","Ports":""}`,
				`{"Names":"c2","Image":"img","Status":"Up","State":"running","Labels":"","Ports":""}`,
			}, "\n"),
		},
	}
	docker.SetRunner(runner)
	docker.ResetDockerCache()

	type refreshCall struct {
		host string
		args []string
	}
	var refreshed []refreshCall
	docker.SetCompletionRefreshHook(func(host string, args []string) {
		refreshed = append(refreshed, refreshCall{host: host, args: args})
	})

	got, directive := completeViaArgs(nil, []string{"me@remote"}, "")
	if directive != cobra.ShellCompDirectiveNoFileComp {
		t.Errorf("directive = %v, want NoFileComp", directive)
	}
	wantNames := []string{"c1", "c2"}
	if !slices.Equal(got, wantNames) {
		t.Fatalf("completeViaArgs = %v, want %v", got, wantNames)
	}
	if len(refreshed) != 2 {
		t.Fatalf("expected 2 user prewarm refreshes, got %d: %v", len(refreshed), refreshed)
	}
	for i, wantContainer := range wantNames {
		if refreshed[i].host != "me@remote" {
			t.Errorf("refreshed[%d].host = %q, want me@remote", i, refreshed[i].host)
		}
		wantArgs := []string{"exec", wantContainer, "cut", "-d:", "-f1", "/etc/passwd"}
		if !slices.Equal(refreshed[i].args, wantArgs) {
			t.Errorf("refreshed[%d].args = %v, want %v", i, refreshed[i].args, wantArgs)
		}
	}
}

func TestVolumeRestoreCommand_ForceNonInteractiveRequiresYes(t *testing.T) {
	zipPath := filepath.Join(t.TempDir(), "backup.zip")
	if err := os.WriteFile(zipPath, []byte("PK"), 0o600); err != nil {
		t.Fatal(err)
	}
	restore := newVolumeRestoreCommand()
	if err := restore.Flags().Set("force", "true"); err != nil {
		t.Fatal(err)
	}
	if err := restore.Flags().Set(flagNoInteractive, "true"); err != nil {
		t.Fatal(err)
	}
	err := runVolumeRestore(restore, []string{zipPath})
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Errorf("expected --yes confirmation error before touching volumes, got %v", err)
	}
}
