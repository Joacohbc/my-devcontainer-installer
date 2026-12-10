package commands

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/docker"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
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

func runStatusJSON(t *testing.T, runner *statusTestRunner, args ...string) []statusRow {
	t.Helper()
	docker.SetRunner(runner)
	docker.ResetDockerCache()
	t.Cleanup(func() {
		docker.ResetRunner()
		docker.ResetDockerCache()
	})
	root := NewRootCommand("test")
	resetFlags(t, findCommand(t, findCommand(t, root, "inspect"), "status"))
	root.SetArgs(append([]string{"inspect", "status", "--json"}, args...))
	out := captureStdout(t, func() {
		if err := root.Execute(); err != nil {
			t.Fatalf("inspect status --json: %v", err)
		}
	})
	var rows []statusRow
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("stdout is not a JSON array: %v\n%s", err, out)
	}
	return rows
}

func TestStatusJSON_ProjectRowsAreSortedAndMarkMissingServices(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "demo")
	composeDir := filepath.Join(tmp, ".dc_demo", "build")
	if err := os.MkdirAll(composeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	compose := "services:\n  postgres:\n    container_name: demo-postgres\n  devcontainer-ssh:\n    container_name: demo-devcontainer-ssh\n"
	if err := os.WriteFile(filepath.Join(composeDir, "docker-compose.yml"), []byte(compose), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(tmp)
	ps := `{"Names":"demo-devcontainer-ssh","Image":"img","Status":"Up 1 minute","State":"running","Labels":"","Ports":""}`

	rows := runStatusJSON(t, &statusTestRunner{psStdout: ps})
	if len(rows) != 2 || rows[0].Service != "devcontainer-ssh" || rows[1].Service != "postgres" {
		t.Fatalf("rows = %+v, want devcontainer-ssh then postgres", rows)
	}
	if rows[0].State != "running" || rows[1].State != "not created" {
		t.Errorf("states = %q, %q", rows[0].State, rows[1].State)
	}
}

func TestStatusJSON_AllWithNoContainersIsAnEmptyArray(t *testing.T) {
	if rows := runStatusJSON(t, &statusTestRunner{}, "--all"); len(rows) != 0 {
		t.Errorf("rows = %+v, want []", rows)
	}
}

func TestStatusJSON_UnknownContainerIsNotFound(t *testing.T) {
	rows := runStatusJSON(t, &statusTestRunner{}, "-c", "ghost")
	if len(rows) != 1 || rows[0].Name != "ghost" || rows[0].State == "running" {
		t.Errorf("rows = %+v, want one non-running row for ghost", rows)
	}
}

func TestLsRejectsJSONWithLong(t *testing.T) {
	root := NewRootCommand("test")
	root.SetArgs([]string{"access", "files", "--json", "-l"})
	if err := root.Execute(); err == nil {
		t.Fatal("expected --json and --long to be rejected together")
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		data, _ := io.ReadAll(r)
		done <- string(data)
	}()
	defer func() { os.Stdout = orig }()
	fn()
	w.Close()
	os.Stdout = orig
	return <-done
}

// resetFlags restores a registered (package-level) command's flags to their
// defaults, so a previous test's values do not leak into this one.
func resetFlags(t *testing.T, cmd *cobra.Command) {
	t.Helper()
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if err := f.Value.Set(f.DefValue); err != nil {
			t.Fatalf("reset --%s: %v", f.Name, err)
		}
		f.Changed = false
	})
}
