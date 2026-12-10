package commands

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// workflowRunRe finds a built binary being executed in a workflow step
// ("./cli/devcontainer-cli workspace init ...", "/tmp/devcontainer-cli agent
// cli-info"): a path ending in /devcontainer-cli followed by its arguments or
// the end of the line, never by another path segment.
var workflowRunRe = regexp.MustCompile(`(?m)(?:^|\s)(\S*)/devcontainer-cli((?:[ \t]+[^\s|;&)"'` + "`" + `]+)*)(?:$|[\s|;&)"'` + "`" + `])`)

var lineContinuationRe = regexp.MustCompile(`\\\n[ \t]*`)

// TestWorkflowInvocationsExist checks every devcontainer-cli command the CI
// workflows run against the real command tree. Workflows such as the image
// publisher only run on main, so a command moved by a refactor breaks them
// after merge with every pull request check still green.
func TestWorkflowInvocationsExist(t *testing.T) {
	root := NewRootCommand("test")
	paths, err := filepath.Glob(filepath.Join(docsRepoRoot, ".github", "workflows", "*.yml"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no workflows found: %v", err)
	}
	checked := 0
	for _, path := range paths {
		for _, args := range workflowInvocations(t, path) {
			checked++
			if problem := checkInvocation(root, args); problem != "" {
				t.Errorf("%s: `devcontainer-cli%s`: %s", filepath.Base(path), args, problem)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no devcontainer-cli invocation found in .github/workflows: the scan would silently check nothing")
	}
}

func workflowInvocations(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	joined := lineContinuationRe.ReplaceAllString(string(data), " ")
	var out []string
	for _, m := range workflowRunRe.FindAllStringSubmatch(joined, -1) {
		if strings.HasSuffix(m[1], "cmd") {
			continue
		}
		out = append(out, m[2])
	}
	return out
}

func TestWorkflowInvocations_CatchesRootGenerateFlags(t *testing.T) {
	root := NewRootCommand("test")
	dir := t.TempDir()
	path := filepath.Join(dir, "wf.yml")
	body := "run: |\n  ./cli/devcontainer-cli --no-interactive --force \\\n    --workspace devcontainer \\\n    --profile base\n" +
		"  go build -o devcontainer-cli ./cmd/devcontainer-cli\n" +
		"  # see ~/.config/devcontainer-cli/skills/\n" +
		"  refs=$(/tmp/devcontainer-cli agent cli-info --json \\\n    | jq -r .)\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	found := workflowInvocations(t, path)
	if len(found) != 2 || strings.TrimSpace(found[1]) != "agent cli-info --json" {
		t.Fatalf("want the two executed binaries, got %q", found)
	}
	if checkInvocation(root, found[0]) == "" {
		t.Errorf("root generate flags must be rejected: %q", found[0])
	}
}
