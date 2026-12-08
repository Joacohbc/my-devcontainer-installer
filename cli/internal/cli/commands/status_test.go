package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/docker"
)

type statusTestRunner struct {
	psStatus int
	psStdout string
	psCalls  int
	onPS     func()
}

func (r *statusTestRunner) Run(_ context.Context, args []string, _ string, _ string, _ map[string]string) (int, string, string) {
	if len(args) >= 2 && args[1] == "version" {
		return 0, "27.0.0", ""
	}
	if len(args) >= 2 && args[1] == "ps" {
		r.psCalls++
		if r.onPS != nil {
			r.onPS()
		}
		return r.psStatus, r.psStdout, ""
	}
	return 0, "", ""
}

func TestRunStatus_PropagatesContextCancellationAndErrors(t *testing.T) {
	t.Run("project status returns context.Canceled instead of not created table", func(t *testing.T) {
		tmp := filepath.Join(t.TempDir(), "demo")
		composeDir := filepath.Join(tmp, ".dc_demo", "build")
		if err := os.MkdirAll(composeDir, 0o755); err != nil {
			t.Fatal(err)
		}
		compose := "services:\n  devcontainer-ssh:\n    container_name: demo-devcontainer-ssh\n"
		if err := os.WriteFile(filepath.Join(composeDir, "docker-compose.yml"), []byte(compose), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Chdir(tmp)

		ctx, cancel := context.WithCancel(context.Background())
		docker.SetContext(ctx)
		docker.SetRunner(&statusTestRunner{psStatus: -1, onPS: cancel})
		docker.ResetDockerCache()
		t.Cleanup(func() {
			docker.SetContext(context.Background())
			docker.ResetRunner()
			docker.ResetDockerCache()
		})

		root := NewRootCommand("test")
		root.SetArgs([]string{"inspect", "status"})
		err := root.Execute()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("inspect status err = %v, want context.Canceled", err)
		}
	})

	t.Run("all status returns error when docker ps fails", func(t *testing.T) {
		docker.SetRunner(&statusTestRunner{psStatus: 1})
		docker.ResetDockerCache()
		t.Cleanup(func() {
			docker.ResetRunner()
			docker.ResetDockerCache()
		})

		root := NewRootCommand("test")
		root.SetArgs([]string{"inspect", "status", "--all"})
		if err := root.Execute(); err == nil {
			t.Fatal("expected error when docker ps fails for inspect status --all")
		}
	})
}

func TestRunStatus_AllQueriesDockerOnce(t *testing.T) {
	runner := &statusTestRunner{psStatus: 0, psStdout: ""}
	docker.SetRunner(runner)
	docker.ResetDockerCache()
	t.Cleanup(func() {
		docker.ResetRunner()
		docker.ResetDockerCache()
	})

	root := NewRootCommand("test")
	root.SetArgs([]string{"inspect", "status", "--all"})
	if err := root.Execute(); err != nil {
		t.Fatalf("inspect status --all error: %v", err)
	}
	if runner.psCalls != 1 {
		t.Errorf("expected exactly 1 docker ps call for --all, got %d", runner.psCalls)
	}
}
