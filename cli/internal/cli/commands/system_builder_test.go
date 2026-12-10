package commands

import "testing"

func TestConfigBuilderStatusIsRegistered(t *testing.T) {
	config := findCommand(t, NewRootCommand("test"), "config")
	status := findCommand(t, findCommand(t, config, "builder"), "status")
	if status.RunE == nil {
		t.Fatal("config builder status must be runnable")
	}
	if err := status.Args(status, []string{"extra"}); err == nil {
		t.Error("config builder status takes no arguments")
	}
}

func TestCleanBuildCacheFlags(t *testing.T) {
	config := findCommand(t, NewRootCommand("test"), "config")
	cmd := findCommand(t, findCommand(t, config, "clean"), "build-cache")
	for _, flag := range []string{"include-active", "yes", "dry-run"} {
		if cmd.Flags().Lookup(flag) == nil {
			t.Errorf("config clean build-cache is missing --%s", flag)
		}
	}
	if err := cmd.Args(cmd, []string{"extra"}); err == nil {
		t.Error("config clean build-cache takes no arguments")
	}
}
