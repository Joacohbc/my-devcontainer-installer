package commands

import (
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/cli/pick"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
)

func TestRemovalFieldCountsInTheTitleAndListsInTheHelp(t *testing.T) {
	f := removalField("user profile(s)", []string{"alpha", "beta"})
	if f.Kind != service.FieldConfirm || f.Initial != false {
		t.Fatalf("field kind %v initial %v, want a confirm starting at no", f.Kind, f.Initial)
	}
	if f.Title != "Remove 2 user profile(s)?" {
		t.Errorf("title = %q", f.Title)
	}
	if strings.Contains(f.Title, "alpha") || !strings.Contains(f.Description, "alpha, beta") {
		t.Errorf("ids belong in the help, not the title: title %q help %q", f.Title, f.Description)
	}
}

func TestContainerChoiceDescriptionNamesOwnerAndPorts(t *testing.T) {
	cases := []struct {
		c    pick.Container
		want []string
	}{
		{pick.Container{Managed: true, Workspace: "web", State: "running", Ports: "127.0.0.1:3000->3000/tcp"}, []string{"workspace web", "Ports: 127.0.0.1:3000"}},
		{pick.Container{Managed: true, State: "running"}, []string{"Managed by devcontainer-cli, outside any workspace", "No published ports"}},
		{pick.Container{Managed: true, Workspace: "standalone", State: "exited"}, []string{"Standalone", "show while it runs"}},
		{pick.Container{State: "running"}, []string{"Not managed"}},
	}
	for _, tc := range cases {
		got := containerChoiceDescription(tc.c)
		for _, w := range tc.want {
			if !strings.Contains(got, w) {
				t.Errorf("description of %+v = %q, lacks %q", tc.c, got, w)
			}
		}
	}
}

func TestCopiedProfileLabelTrimsAndFallsBack(t *testing.T) {
	if got := copiedProfileLabel("  Web app  ", "Node"); got != "Web app" {
		t.Errorf("typed label = %q, want it trimmed", got)
	}
	if got := copiedProfileLabel("   ", "Node"); got != "Node" {
		t.Errorf("blank answer = %q, want the source label", got)
	}
}
