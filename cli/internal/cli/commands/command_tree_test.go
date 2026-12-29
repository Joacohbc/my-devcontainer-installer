package commands

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

var wantTopLevelDomains = []string{
	"access", "agent", "config", "container", "image", "inspect",
	"profile", "skill", "system", "volume", "workspace",
}

func topLevelNames(root *cobra.Command) []string {
	var names []string
	for _, c := range root.Commands() {
		if c.Name() == "help" || c.Name() == "completion" {
			continue
		}
		names = append(names, c.Name())
	}
	slices.Sort(names)
	return names
}

func TestTopLevelDomains(t *testing.T) {
	got := topLevelNames(NewRootCommand("test"))
	if !slices.Equal(got, wantTopLevelDomains) {
		t.Errorf("top-level commands = %v, want %v", got, wantTopLevelDomains)
	}
}

func TestCommandVerbs_CanonicalOnly(t *testing.T) {
	forbidden := map[string]string{"ls": "list", "rm": "remove", "unset": "remove", "delete": "remove"}
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if want, bad := forbidden[sub.Name()]; bad {
				t.Errorf("%q uses verb %q; the canonical verb is %q", sub.CommandPath(), sub.Name(), want)
			}
			if sub.Name() == "clean" && c.Name() != "system" {
				t.Errorf("%q: 'clean' is reserved for 'system clean'; use 'remove'", sub.CommandPath())
			}
			walk(sub)
		}
	}
	walk(NewRootCommand("test"))
}

func TestConfigHoldsOnlySettings(t *testing.T) {
	cfg := findSubcommand(NewRootCommand("test"), "config")
	if cfg == nil {
		t.Fatal("config command not registered")
	}
	want := []string{"alias", "db-password", "db-user", "git-init", "registry", "ssh-config-file", "ssh-key"}
	var got []string
	for _, c := range cfg.Commands() {
		got = append(got, c.Name())
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("config subcommands = %v, want only settings %v", got, want)
	}
}

func TestSystemGroupsMaintenance(t *testing.T) {
	sys := findSubcommand(NewRootCommand("test"), "system")
	if sys == nil {
		t.Fatal("system command not registered")
	}
	for _, name := range []string{"clean", "builder", "upgrade"} {
		if findSubcommand(sys, name) == nil {
			t.Errorf("system %s not registered", name)
		}
	}
}

// A mistyped "changelog" must never fall through to installing a release.
func TestSystemUpgradeRejectsUnknownSubcommand(t *testing.T) {
	upgrade := findSubcommand(findSubcommand(NewRootCommand("test"), "system"), "upgrade")
	if findSubcommand(upgrade, "changelog") == nil {
		t.Error("system upgrade changelog not registered")
	}
	if err := upgrade.Args(upgrade, []string{"changelgo"}); err == nil {
		t.Error("system upgrade must reject unknown arguments")
	}
}

func TestContainerLifecycleRequiresTarget(t *testing.T) {
	for _, verb := range []string{"start", "stop", "restart"} {
		t.Run(verb, func(t *testing.T) {
			root := NewRootCommand("test")
			root.SetArgs([]string{"container", verb})
			root.SetOut(&bytes.Buffer{})
			root.SetErr(&bytes.Buffer{})
			err := root.Execute()
			if err == nil {
				t.Fatalf("container %s without a target succeeded; want an error", verb)
			}
			if !strings.Contains(err.Error(), "workspace "+verb) {
				t.Errorf("error %q should point at 'workspace %s'", err, verb)
			}
		})
	}
}

func TestWorkspaceLifecycleCommandsExist(t *testing.T) {
	ws := findSubcommand(NewRootCommand("test"), "workspace")
	if ws == nil {
		t.Fatal("workspace command not registered")
	}
	for _, verb := range []string{"start", "stop", "restart"} {
		c := findSubcommand(ws, verb)
		if c == nil {
			t.Errorf("workspace %s not registered", verb)
			continue
		}
		if c.Flags().Lookup("container") != nil {
			t.Errorf("workspace %s must act on the project stack, not take --container", verb)
		}
	}
}

func TestRootWithoutSubcommandPrintsHelp(t *testing.T) {
	root := NewRootCommand("test")
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{})
	if err := root.Execute(); err != nil {
		t.Fatalf("bare root returned %v; want help and success", err)
	}
	if !strings.Contains(out.String(), "workspace") {
		t.Errorf("bare root output does not look like help:\n%s", out.String())
	}
}

func TestRootRejectsGenerateFlags(t *testing.T) {
	root := NewRootCommand("test")
	for _, name := range []string{"modules", "services", "profile", "mode", "force", "build"} {
		if root.Flags().Lookup(name) != nil {
			t.Errorf("root still declares --%s; generation lives in 'workspace init'", name)
		}
	}
	if root.Flags().Lookup("version") == nil {
		t.Error("root must keep --version")
	}
}

var rootDomainLineRe = regexp.MustCompile(`(?m)^  ([a-z]+) {2,}`)
var rootAgentLineRe = regexp.MustCompile(`\(agent ([^)]*)\)`)

func TestRootLongNamesRealSubcommands(t *testing.T) {
	root := NewRootCommand("test")
	var listed []string
	for _, m := range rootDomainLineRe.FindAllStringSubmatch(root.Long, -1) {
		listed = append(listed, m[1])
	}
	slices.Sort(listed)
	if !slices.Equal(listed, wantTopLevelDomains) {
		t.Errorf("root Long lists domains %v, want %v", listed, wantTopLevelDomains)
	}

	agent := findSubcommand(root, "agent")
	m := rootAgentLineRe.FindStringSubmatch(root.Long)
	if agent == nil || m == nil {
		t.Fatal("root Long must list the agent subcommands as '(agent a, b, ...)'")
	}
	var named []string
	for _, n := range strings.Split(m[1], ",") {
		named = append(named, strings.TrimSpace(n))
	}
	var real []string
	for _, c := range agent.Commands() {
		real = append(real, c.Name())
	}
	slices.Sort(named)
	slices.Sort(real)
	if !slices.Equal(named, real) {
		t.Errorf("root Long names agent subcommands %v, real ones are %v", named, real)
	}
}
