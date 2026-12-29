package assets_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

const capyWebService = "service-capy-web.sh"

func capyWebServiceCmd(ctx context.Context, home string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "bash", append([]string{capyWebService}, args...)...)
	cmd.Env = append(os.Environ(), "HOME="+home, "DC_WORKSPACE_DIR="+home)
	return cmd
}

// The address must keep working across restarts, and only devuser may read it.
func TestCapyWebServiceKeepsOnePrivateToken(t *testing.T) {
	home := t.TempDir()
	first, err := capyWebServiceCmd(t.Context(), home, "url").Output()
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^http://127\.0\.0\.1:7474/#token=[0-9a-f]{64}\n$`).Match(first) {
		t.Fatalf("unexpected address %q", first)
	}
	second, err := capyWebServiceCmd(t.Context(), home, "url").Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Error("the token must not change between runs")
	}
	info, err := os.Stat(filepath.Join(home, ".local/state/capy-web-service/token"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("token mode = %o, want 600", info.Mode().Perm())
	}
}

// The entrypoint sends the service output to a log file, and capy-web prints its
// token to stdout: it must reach neither that log nor the process arguments.
func TestCapyWebServiceHidesTheToken(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, ".local/bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	stub := "#!/bin/bash\nprintf '%s' \"$CAPY_WEB_TOKEN\" > \"$HOME/seen-token\"\necho \"$CAPY_WEB_TOKEN\"\nprintf '%s' \"$*\" > \"$HOME/seen-args\"\n"
	if err := os.WriteFile(filepath.Join(bin, "capy-web"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}

	log := filepath.Join(home, "service.log")
	out, err := os.Create(log)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cmd := capyWebServiceCmd(ctx, home)
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()

	deadline := time.Now().Add(10 * time.Second)
	logged := func() string { b, _ := os.ReadFile(log); return string(b) }
	for !strings.Contains(logged(), "starting it again") {
		if time.Now().After(deadline) {
			t.Fatalf("the service never ran capy-web; log: %s", logged())
		}
		time.Sleep(20 * time.Millisecond)
	}
	token, _ := os.ReadFile(filepath.Join(home, "seen-token"))
	args, _ := os.ReadFile(filepath.Join(home, "seen-args"))
	if len(token) != 64 {
		t.Fatalf("capy-web got the token %q", token)
	}
	if strings.Contains(logged(), string(token)) {
		t.Error("the token must not reach the log")
	}
	if got := string(args); got != "--bind 0.0.0.0 --port 7474" {
		t.Errorf("capy-web arguments = %q", got)
	}
}
