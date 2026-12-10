package commands

import "testing"

func TestSystemBuilderStatusIsRegistered(t *testing.T) {
	system := findCommand(t, NewRootCommand("test"), "system")
	status := findCommand(t, findCommand(t, system, "builder"), "status")
	if status.RunE == nil {
		t.Fatal("system builder status must be runnable")
	}
	if err := status.Args(status, []string{"extra"}); err == nil {
		t.Error("system builder status takes no arguments")
	}
}

func TestCleanBuildCacheFlags(t *testing.T) {
	system := findCommand(t, NewRootCommand("test"), "system")
	cmd := findCommand(t, findCommand(t, system, "clean"), "build-cache")
	for _, flag := range []string{"include-active", "yes", "dry-run"} {
		if cmd.Flags().Lookup(flag) == nil {
			t.Errorf("system clean build-cache is missing --%s", flag)
		}
	}
	if err := cmd.Args(cmd, []string{"extra"}); err == nil {
		t.Error("system clean build-cache takes no arguments")
	}
}
