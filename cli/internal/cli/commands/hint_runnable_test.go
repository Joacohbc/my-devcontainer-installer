package commands

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// A recovery hint is followed literally, often by an agent with no terminal:
// it must name a command that runs as written. TestRuntimeHintsNameRealCommands
// checks the path and flags exist; this checks the invocation is complete
// (required positionals present) and never stops at a prompt.

// promptGuards lists the commands that prompt unless one of anyOf is passed.
// when, if set, limits the guard to invocations carrying that flag.
var promptGuards = []struct {
	path  string
	when  string
	anyOf []string
}{
	{path: "config clean", anyOf: []string{"--yes", "-y"}},
	{path: "container destroy", anyOf: []string{"--yes", "-y"}},
	{path: "workspace destroy", anyOf: []string{"--yes", "-y"}},
	{path: "container run", anyOf: []string{"--no-interactive"}},
	{path: "workspace init", anyOf: []string{"--no-interactive"}},
	{path: "access ssh", anyOf: []string{"--no-interactive", "--ports"}},
	{path: "config upgrade-cli", anyOf: []string{"--no-interactive", "--pre-release"}},
}

func TestRuntimeHintsAreRunnable(t *testing.T) {
	root := NewRootCommand("test")
	for _, hint := range runtimeHints(t) {
		for _, m := range quotedSpanRe.FindAllStringSubmatch(hint.text, -1) {
			span := m[1]
			if !strings.HasPrefix(span, "devcontainer-cli ") {
				continue
			}
			if problem := checkRunnable(root, strings.TrimPrefix(span, "devcontainer-cli")); problem != "" {
				t.Errorf("%s: '%s': %s", hint.where, span, problem)
			}
		}
	}
}

func TestCheckRunnable_CatchesIncompleteAndPromptingHints(t *testing.T) {
	root := NewRootCommand("test")
	cases := map[string]bool{
		" image build":                                   false,
		" image build <name>":                            true,
		" config clean ssh":                              false,
		" config clean ssh --yes":                        true,
		" container run --image <name>":                  false,
		" container run --image <name> --no-interactive": true,
		" access ssh --setup":                            false,
		" access ssh --setup --no-interactive -- true":   true,
		" access ssh":                                    false,
		" access ssh --setup --yes -- true":              false,
		" container start %s":                            true,
		" workspace update -c <container>":               true,
	}
	for args, ok := range cases {
		if problem := checkRunnable(root, args); (problem == "") != ok {
			t.Errorf("checkRunnable(%q) = %q, want ok=%v", args, problem, ok)
		}
	}
}

func checkRunnable(root *cobra.Command, args string) string {
	tokens := skipLeadingFlags(root, strings.Fields(strings.ReplaceAll(args, `"`, "")))
	cmd, rest, problem := walkSubcommands(root, tokens)
	if problem != "" || cmd.DisableFlagParsing {
		return problem
	}
	path := strings.TrimPrefix(cmd.CommandPath(), root.Name()+" ")
	flags, positionals := splitInvocation(cmd, rest)
	for _, g := range promptGuards {
		if path != g.path && !strings.HasPrefix(path, g.path+" ") {
			continue
		}
		if g.when != "" && !slices.Contains(flags, g.when) {
			continue
		}
		if !slices.ContainsFunc(g.anyOf, func(f string) bool { return slices.Contains(flags, f) }) {
			return fmt.Sprintf("'%s' prompts here; pass one of %v", cmd.CommandPath(), g.anyOf)
		}
	}
	if cmd.Args != nil {
		if err := cmd.Args(cmd, positionals); err != nil {
			return fmt.Sprintf("incomplete invocation: %v", err)
		}
	}
	return ""
}

// splitInvocation separates flag names from positional arguments, skipping the
// value of a flag that takes one; everything after '--' is positional.
func splitInvocation(cmd *cobra.Command, tokens []string) (flags, positionals []string) {
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok == "--" {
			return flags, append(positionals, tokens[i+1:]...)
		}
		if !strings.HasPrefix(tok, "-") || tok == "-" {
			positionals = append(positionals, tok)
			continue
		}
		name, _, hasValue := strings.Cut(tok, "=")
		flags = append(flags, name)
		long, _ := longFlagName(tok)
		short, _ := shortFlagName(tok)
		f := lookupFlag(cmd, long, short)
		if f != nil && f.NoOptDefVal == "" && !hasValue {
			i++
		}
	}
	return flags, positionals
}
