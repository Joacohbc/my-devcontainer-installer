package internal

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const modulePrefix = "github.com/joacohbc/my-devcontainer-installer/cli/internal/"

// layerRule is one row of the 4-layer contract (D2, .docs/architecture.md §1):
// the packages under dir may not import any of the forbidden paths, except in
// the files listed in allowed.
type layerRule struct {
	dir       string
	forbidden []string
	allowed   map[string][]string
	reason    string
}

var layerRules = []layerRule{
	{
		dir:       "domain",
		forbidden: []string{modulePrefix + "infra", modulePrefix + "service", modulePrefix + "cli", "os/exec", "net/http"},
		reason:    "domain queries Docker only through an injected CaptureFunc and never runs processes or network calls",
	},
	{
		dir:       "infra",
		forbidden: []string{modulePrefix + "domain", modulePrefix + "service", modulePrefix + "cli"},
		reason:    "infra adapters are leaf packages",
	},
	{
		dir:       "service",
		forbidden: []string{modulePrefix + "cli", "os/exec"},
		allowed: map[string][]string{
			"os/exec": {"ssh.go", "portforward.go", "update_check.go"},
		},
		reason: "service reports through Reporter/Prompter and runs Docker through infra/docker; only interactive host-client sessions (ssh, tunnels) and the binary self-check exec directly",
	},
}

func TestLayersOnlyImportDownward(t *testing.T) {
	fset := token.NewFileSet()
	for _, rule := range layerRules {
		err := filepath.WalkDir(rule.dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			parsed, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range parsed.Imports {
				importPath, _ := strconv.Unquote(imp.Path.Value)
				checkImport(t, rule, path, importPath)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func checkImport(t *testing.T, rule layerRule, file, importPath string) {
	t.Helper()
	for _, bad := range rule.forbidden {
		if importPath != bad && !strings.HasPrefix(importPath, bad+"/") {
			continue
		}
		if slices.Contains(rule.allowed[bad], filepath.Base(file)) {
			continue
		}
		t.Errorf("%s imports %s: %s", file, importPath, rule.reason)
	}
}
