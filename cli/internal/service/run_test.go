package service

import (
	"slices"
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

func TestRunCreatesWhenAbsent(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: ""}
	defer useFakeDocker(runner)()

	svc := RunService{Report: nopReporter{}}
	err := svc.Run(QuickRunSpec{Source: QuickRunSource(QuickRunProfile, "nodejs"), ContainerName: "dc-nodejs", Image: "ghcr.io/x/devcontainer-nodejs:latest"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	call := runner.callContaining("run")
	if call == nil || !slices.Contains(call, "--name") || !slices.Contains(call, "dc-nodejs") {
		t.Fatalf("unexpected run call: %v", call)
	}
	if !slices.Contains(call, "ghcr.io/x/devcontainer-nodejs:latest") {
		t.Errorf("run call missing image: %v", call)
	}
	if slices.Contains(call, "--restart") {
		t.Errorf("quick-run container must not carry a restart policy (should not auto-start on daemon/system boot): %v", call)
	}
}

func TestRunStartsExisting(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: "exited|ssh"}
	defer useFakeDocker(runner)()

	svc := RunService{Report: nopReporter{}}
	if err := svc.Run(QuickRunSpec{Source: QuickRunSource(QuickRunProfile, "ssh"), ContainerName: "dc-ssh"}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if call := runner.callContaining("start"); call == nil || !slices.Contains(call, "dc-ssh") {
		t.Errorf("expected start dc-ssh; calls=%v", runner.calls)
	}
	if runner.callContaining("run") != nil {
		t.Errorf("must not docker run an existing container")
	}
}

func TestRunAlreadyRunningIsNoop(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: "running|profile:ssh"}
	defer useFakeDocker(runner)()

	svc := RunService{Report: nopReporter{}}
	if err := svc.Run(QuickRunSpec{Source: QuickRunSource(QuickRunProfile, "ssh"), ContainerName: "dc-ssh"}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if runner.callContaining("run") != nil || runner.callContaining("start") != nil {
		t.Errorf("running container should not be started or recreated; calls=%v", runner.calls)
	}
}

func TestRunRejectsNameOfUnmanagedContainer(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: "running|"}
	defer useFakeDocker(runner)()

	svc := RunService{Report: nopReporter{}}
	err := svc.Run(QuickRunSpec{ContainerName: "postgres", Image: "img"})
	if err == nil {
		t.Fatal("expected an error when the name collides with a non quick-run container")
	}
	if !strings.Contains(err.Error(), "not created by 'container run'") {
		t.Errorf("unexpected error message: %v", err)
	}
	if runner.callContaining("run") != nil || runner.callContaining("start") != nil {
		t.Errorf("must not start or recreate a container it doesn't own; calls=%v", runner.calls)
	}
}

func TestValidateContainerName(t *testing.T) {
	cases := []struct {
		name    string
		stdout  string
		wantErr bool
	}{
		{"absent", "", false},
		{"existing quick-run container", "running|profile:ssh", false},
		{"existing quick-run container stopped", "exited|profile:ssh", false},
		{"legacy label from before sources were recorded", "exited|ssh", false},
		{"quick-run container from another source", "running|image:ssh", true},
		{"existing unmanaged container", "running|", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			runner := &fakeRunner{status: 0, stdout: c.stdout}
			defer useFakeDocker(runner)()

			svc := RunService{Report: nopReporter{}}
			err := svc.ValidateContainerName("dc-ssh", QuickRunSource(QuickRunProfile, "ssh"))
			if c.wantErr && err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !c.wantErr && err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
		})
	}
}

// dc-<name> is shared by a profile and an image definition of the same name,
// so the label records which one started the container and only that source
// reuses it.
func TestRunLabelsAndMatchesTheSource(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: ""}
	defer useFakeDocker(runner)()
	svc := RunService{Report: nopReporter{}}
	if err := svc.Run(QuickRunSpec{Source: QuickRunSource(QuickRunImage, "nodejs"), ContainerName: "dc-nodejs", Image: "img"}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if call := runner.callContaining("run"); !slices.Contains(call, types.LabelQuickRun+"=image:nodejs") {
		t.Errorf("run call lacks the source label: %v", call)
	}

	other := &fakeRunner{status: 0, stdout: "exited|nodejs"}
	defer useFakeDocker(other)()
	err := svc.Run(QuickRunSpec{Source: QuickRunSource(QuickRunImage, "nodejs"), ContainerName: "dc-nodejs", Image: "img"})
	if err == nil || !strings.Contains(err.Error(), "profile:nodejs") {
		t.Fatalf("error = %v, want a conflict naming the profile container", err)
	}
	// ValidateContainerName shares this error inside the interactive prompt,
	// where no --name flag was typed.
	if strings.Contains(err.Error(), "--name") {
		t.Errorf("error %q must not name a flag, like the other name conflict", err)
	}
	if other.callContaining("start") != nil || other.callContaining("run") != nil {
		t.Errorf("must not reuse a container started from another source; calls=%v", other.calls)
	}
}

func TestRunMountsVolumes(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: ""}
	defer useFakeDocker(runner)()

	svc := RunService{Report: nopReporter{}}
	err := svc.Run(QuickRunSpec{
		ContainerName: "dc-ssh",
		Image:         "img",
		Volumes:       []string{"myvol:/workspace", "data:/data"},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	call := runner.callContaining("run")
	if call == nil {
		t.Fatal("expected docker run call")
	}
	for _, v := range []string{"myvol:/workspace", "data:/data"} {
		if !slices.Contains(call, v) {
			t.Errorf("run call missing volume mount %q: %v", v, call)
		}
	}
}

func TestRunMountsSharedVolumes(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: ""}
	defer useFakeDocker(runner)()

	svc := RunService{Report: nopReporter{}}
	err := svc.Run(QuickRunSpec{
		ContainerName: "dc-ssh",
		Image:         "img",
		SharedVolumes: []string{"java", "claude-code"},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	call := runner.callContaining("run")
	if call == nil {
		t.Fatal("expected docker run call")
	}
	for _, want := range []string{
		"devcontainer-vol-java:/mnt/shared/java",
		"devcontainer-vol-claude-code:/mnt/shared/claude-code",
	} {
		if !slices.Contains(call, want) {
			t.Errorf("run call missing shared volume mount %q: %v", want, call)
		}
	}
}

func TestRunNoSharedVolumesByDefault(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: ""}
	defer useFakeDocker(runner)()

	svc := RunService{Report: nopReporter{}}
	err := svc.Run(QuickRunSpec{ContainerName: "dc-ssh", Image: "img"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	call := runner.callContaining("run")
	if call == nil {
		t.Fatal("expected docker run call")
	}
	for _, arg := range call {
		if strings.Contains(arg, types.SharedVolumesMountRoot) {
			t.Errorf("shared volume mount must be absent by default: %v", call)
		}
	}
}

func TestRunDoesNotMountDockerSocket(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: ""}
	defer useFakeDocker(runner)()

	svc := RunService{Report: nopReporter{}}
	err := svc.Run(QuickRunSpec{
		ContainerName: "dc-ssh",
		Image:         "img",
		Volumes:       []string{"myvol:/workspace"},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	call := runner.callContaining("run")
	if call == nil {
		t.Fatal("expected docker run call")
	}
	for _, arg := range call {
		if strings.Contains(arg, "docker.sock") {
			t.Errorf("docker.sock must never be mounted by default; calls=%v", call)
		}
	}
}

func TestRunMapsPortsBoundToLoopback(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: ""}
	defer useFakeDocker(runner)()

	svc := RunService{Report: nopReporter{}}
	err := svc.Run(QuickRunSpec{
		ContainerName: "dc-ssh",
		Image:         "img",
		Ports:         []string{"2222:22", "8080:80"},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	call := runner.callContaining("run")
	if call == nil {
		t.Fatal("expected docker run call")
	}
	for _, p := range []string{"127.0.0.1:2222:22", "127.0.0.1:8080:80"} {
		if !slices.Contains(call, p) {
			t.Errorf("run call missing loopback-bound port mapping %q: %v", p, call)
		}
	}
	for _, p := range []string{"2222:22", "8080:80"} {
		if slices.Contains(call, p) {
			t.Errorf("port mapping %q must be bound to 127.0.0.1, not published raw: %v", p, call)
		}
	}
}

func TestRunCopyAIScripts(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: "running"}
	defer useFakeDocker(runner)()

	svc := RunService{Report: nopReporter{}}
	if err := svc.CopyAIScripts("c1", []string{"install-claude-code"}); err != nil {
		t.Fatalf("CopyAIScripts: %v", err)
	}

	cp := runner.callContaining("cp")
	if cp == nil {
		t.Fatalf("expected a docker cp call; calls=%v", runner.calls)
	}
	if !slices.Contains(cp, "c1:/home/devuser/install-claude-code.sh") {
		t.Errorf("cp must target the devuser home dest: %v", cp)
	}

	// The copied script is left owned by devuser and executable.
	var chowned bool
	for _, call := range runner.calls {
		for _, arg := range call {
			if strings.Contains(arg, "chown devuser:devuser") && strings.Contains(arg, "chmod +x") {
				chowned = true
			}
		}
	}
	if !chowned {
		t.Errorf("expected a chown devuser:devuser + chmod +x call; calls=%v", runner.calls)
	}
}

func TestRunCopyAIScriptsNoopWhenEmpty(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: "running"}
	defer useFakeDocker(runner)()

	svc := RunService{Report: nopReporter{}}
	if err := svc.CopyAIScripts("c1", nil); err != nil {
		t.Fatalf("CopyAIScripts: %v", err)
	}
	if runner.callContaining("cp") != nil {
		t.Errorf("no copy should happen for an empty list; calls=%v", runner.calls)
	}
}

func TestRunMapsPortsExposeAll(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: ""}
	defer useFakeDocker(runner)()

	svc := RunService{Report: nopReporter{}}
	err := svc.Run(QuickRunSpec{
		ContainerName: "dc-ssh",
		Image:         "img",
		Ports:         []string{"2222:22", "8080:80"},
		ExposeAll:     true,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	call := runner.callContaining("run")
	if call == nil {
		t.Fatal("expected docker run call")
	}
	for _, p := range []string{"2222:22", "8080:80"} {
		if !slices.Contains(call, p) {
			t.Errorf("with ExposeAll the raw port mapping %q must be published: %v", p, call)
		}
	}
	for _, arg := range call {
		if strings.HasPrefix(arg, "127.0.0.1:") {
			t.Errorf("ExposeAll must not bind to 127.0.0.1: %v", call)
		}
	}
}

func TestRunSetsSharedVolumeEnv(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: ""}
	defer useFakeDocker(runner)()

	err := RunService{Report: nopReporter{}}.Run(QuickRunSpec{
		ContainerName: "dc-py",
		Image:         "img",
		SharedVolumes: []string{"python"},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	call := runner.callContaining("run")
	if !slices.Contains(call, "UV_LINK_MODE=copy") {
		t.Errorf("python shared volume must set UV_LINK_MODE=copy: %v", call)
	}
}

func TestRunFailsWhenSharedVolumeCannotBeCreated(t *testing.T) {
	runner := &perCmdRunner{replies: map[string]cmdReply{
		"volume inspect": {status: 1},
		"volume create":  {status: 1, stderr: "permission denied"},
	}}
	defer useFakeDocker(runner)()

	err := RunService{Report: nopReporter{}}.Run(QuickRunSpec{
		ContainerName: "dc-java",
		Image:         "img",
		SharedVolumes: []string{"java"},
	})
	if err == nil || !strings.Contains(err.Error(), "devcontainer-cli config volume create java") {
		t.Fatalf("want error naming 'devcontainer-cli config volume create java', got %v", err)
	}
	for _, call := range runner.calls {
		if slices.Contains(call, "-d") {
			t.Fatalf("docker run must not start with an unlabelled volume: %v", call)
		}
	}
}
