package service

import (
	"errors"
	"slices"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/docker"
)

func TestWithHostOverride_RedirectsDockerCallsDuringFn(t *testing.T) {
	fake := &fakeRunner{status: 0}
	defer useFakeDocker(fake)()

	err := WithHostOverride("me@remote-host", func() error {
		_, _, _, derr := docker.DockerCapture([]string{"ps"})
		return derr
	})
	if err != nil {
		t.Fatalf("WithHostOverride: %v", err)
	}
	if got, want := fake.lastEnv["DOCKER_HOST"], "ssh://me@remote-host"; got != want {
		t.Errorf("DOCKER_HOST during fn = %q, want %q", got, want)
	}

	// The override must not leak past WithHostOverride's return.
	if _, _, _, derr := docker.DockerCapture([]string{"ps"}); derr != nil {
		t.Fatalf("DockerCapture after WithHostOverride: %v", derr)
	}
	if fake.lastEnv != nil {
		t.Errorf("DOCKER_HOST leaked after WithHostOverride returned: %v", fake.lastEnv)
	}
}

func TestWithHostOverride_EmptyHostRunsUnchanged(t *testing.T) {
	fake := &fakeRunner{status: 0}
	defer useFakeDocker(fake)()

	called := false
	err := WithHostOverride("", func() error {
		called = true
		_, _, _, derr := docker.DockerCapture([]string{"ps"})
		return derr
	})
	if err != nil {
		t.Fatalf("WithHostOverride: %v", err)
	}
	if !called {
		t.Error("expected fn to be called with an empty host")
	}
	if fake.lastEnv != nil {
		t.Errorf("expected no env override with an empty host, got %v", fake.lastEnv)
	}
}

func TestWithHostOverride_PropagatesFnError(t *testing.T) {
	wantErr := errors.New("boom")
	err := WithHostOverride("me@remote-host", func() error { return wantErr })
	if err != wantErr {
		t.Errorf("WithHostOverride error = %v, want %v", err, wantErr)
	}
}

func TestWithRemoteCompletion_DelegatesToInfra(t *testing.T) {
	docker.SetCompletionCacheDir(t.TempDir())
	t.Cleanup(func() { docker.SetCompletionCacheDir("") })

	fake := &fakeRunner{status: 0, stdout: "ctr-a\n"}
	defer useFakeDocker(fake)()

	err := WithRemoteCompletion("me@remote-host", func() error {
		_, _, _, derr := docker.DockerCapture([]string{"ps"})
		return derr
	})
	if err != nil {
		t.Fatalf("WithRemoteCompletion: %v", err)
	}
	if got, want := fake.lastEnv["DOCKER_HOST"], "ssh://me@remote-host"; got != want {
		t.Errorf("DOCKER_HOST = %q, want %q", got, want)
	}
	if got, want := fake.lastEnv["DC_SSH_COMPLETION"], "1"; got != want {
		t.Errorf("DC_SSH_COMPLETION = %q, want %q", got, want)
	}
}

func TestPrewarmRemoteContainers_TriggersInfraPrewarm(t *testing.T) {
	docker.SetCompletionCacheDir(t.TempDir())
	t.Cleanup(func() {
		docker.SetCompletionCacheDir("")
		docker.SetCompletionRefreshHook(nil)
	})

	var hosts []string
	docker.SetCompletionRefreshHook(func(host string, args []string) {
		hosts = append(hosts, host)
	})

	PrewarmRemoteContainers("", "host-1", "host-2", "host-3", "host-4", "host-5")
	if len(hosts) != 4 {
		t.Fatalf("expected prewarm to cap at 4 hosts, got %v", hosts)
	}
	if hosts[0] != "host-1" || hosts[3] != "host-4" {
		t.Errorf("unexpected prewarmed hosts order: %v", hosts)
	}
}

func TestPrewarmRemoteContainers_UsesNonSizeFormat(t *testing.T) {
	docker.SetCompletionCacheDir(t.TempDir())
	t.Cleanup(func() {
		docker.SetCompletionCacheDir("")
		docker.SetCompletionRefreshHook(nil)
	})

	var capturedArgs []string
	docker.SetCompletionRefreshHook(func(_ string, args []string) {
		capturedArgs = append([]string(nil), args...)
	})

	PrewarmRemoteContainers("host-1")
	fmtIdx := slices.Index(capturedArgs, "--format")
	if fmtIdx < 0 || fmtIdx+1 >= len(capturedArgs) {
		t.Fatalf("expected --format argument in prewarm args: %v", capturedArgs)
	}
	if capturedArgs[fmtIdx+1] == "{{json .}}" {
		t.Errorf("PrewarmRemoteContainers must not use {{json .}} (triggers size=1), got %v", capturedArgs)
	}
}

func TestPrewarmRemoteContainerUsers_TriggersInfraPrewarm(t *testing.T) {
	docker.SetCompletionCacheDir(t.TempDir())
	t.Cleanup(func() {
		docker.SetCompletionCacheDir("")
		docker.SetCompletionRefreshHook(nil)
	})

	type call struct {
		host string
		args []string
	}
	var calls []call
	docker.SetCompletionRefreshHook(func(host string, args []string) {
		calls = append(calls, call{host: host, args: args})
	})

	PrewarmRemoteContainerUsers("", "c1", "c2")
	if len(calls) != 0 {
		t.Fatalf("expected 0 calls for empty host, got %v", calls)
	}

	PrewarmRemoteContainerUsers("me@remote", "", "c1", "c2", "", "c3", "c4", "c5")
	if len(calls) != 4 {
		t.Fatalf("expected prewarm to cap at 4 containers, got %d (%v)", len(calls), calls)
	}
	wantNames := []string{"c1", "c2", "c3", "c4"}
	for i, wantName := range wantNames {
		if calls[i].host != "me@remote" {
			t.Errorf("call[%d].host = %q, want me@remote", i, calls[i].host)
		}
		if !slices.Equal(calls[i].args, listUsersDockerArgs(wantName)) {
			t.Errorf("call[%d].args = %v, want %v", i, calls[i].args, listUsersDockerArgs(wantName))
		}
	}
}
