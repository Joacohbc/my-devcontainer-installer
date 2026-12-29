package assets_test

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

const capyWebService = "service-capy-web.sh"

// capyWebHome is a throwaway home whose stubs replace the network, the pauses
// and capy-web itself.
type capyWebHome struct {
	t   *testing.T
	dir string
}

func newCapyWebHome(t *testing.T) capyWebHome {
	t.Helper()
	for _, tool := range []string{"flock", "getent", "timeout"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available: the service only runs in the Linux container", tool)
		}
	}
	if os.Getuid() == 0 {
		t.Skip("the service refuses to run as root")
	}
	h := capyWebHome{t: t, dir: t.TempDir()}
	h.script("stubs/sleep", `echo "$1" >> "$HOME/sleeps"; exec /bin/sleep 0.05`)
	h.script("stubs/curl", `echo 'exit 1'`)
	return h
}

func (h capyWebHome) path(name string) string { return filepath.Join(h.dir, name) }

func (h capyWebHome) write(name, content string, mode os.FileMode) {
	h.t.Helper()
	if err := os.MkdirAll(filepath.Dir(h.path(name)), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(h.path(name), []byte(content), mode); err != nil {
		h.t.Fatal(err)
	}
}

func (h capyWebHome) script(name, body string) {
	h.t.Helper()
	h.write(name, "#!/bin/bash\n"+body+"\n", 0o755)
}

func (h capyWebHome) read(name string) string {
	b, _ := os.ReadFile(h.path(name))
	return string(b)
}

// installed leaves capy-web as a finished install would.
func (h capyWebHome) installed(capyWeb string) {
	h.t.Helper()
	h.script(".local/bin/capy-web", capyWeb)
	h.write(".local/state/capy-web-service/installed", "", 0o600)
}

func (h capyWebHome) command(args ...string) *exec.Cmd {
	cmd := exec.Command("bash", append([]string{capyWebService}, args...)...)
	cmd.Env = append(os.Environ(),
		"HOME="+h.dir, "PATH="+h.path("stubs")+":"+os.Getenv("PATH"), "SHELL=/bin/false",
		"DC_WORKSPACE_DIR="+h.dir, "DC_WORKSPACE=demo", "DC_SCRIPT_PHASE=service")
	return cmd
}

func (h capyWebHome) url() string {
	h.t.Helper()
	out, err := h.command("url").Output()
	if err != nil {
		h.t.Fatal(err)
	}
	return string(out)
}

// start runs the service with its output in service.log, as the entrypoint does.
func (h capyWebHome) start() *exec.Cmd {
	h.t.Helper()
	log, err := os.Create(h.path("service.log"))
	if err != nil {
		h.t.Fatal(err)
	}
	defer log.Close()
	cmd := h.command()
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		_ = cmd.Wait()
	})
	return cmd
}

func (h capyWebHome) waitFor(what string, done func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out waiting for %s; log:\n%s", what, h.read("service.log"))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The address must keep working across restarts, and only devuser may read it.
func TestCapyWebServiceKeepsOnePrivateToken(t *testing.T) {
	h := newCapyWebHome(t)
	first := h.url()
	if !regexp.MustCompile(`^http://127\.0\.0\.1:7474/#token=[0-9a-f]{64}\n$`).MatchString(first) {
		t.Fatalf("unexpected address %q", first)
	}
	if h.url() != first {
		t.Error("the token must not change between runs")
	}
	token := ".local/state/capy-web-service/token"
	info, err := os.Stat(h.path(token))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("token mode = %o, want 600", info.Mode().Perm())
	}

	h.write(token, "", 0o600)
	if !strings.Contains(h.url(), "#token=") || len(h.read(token)) != 64 {
		t.Error("an empty token file must be replaced")
	}
}

// The entrypoint sends the service output to a log file, and capy-web prints its
// token to stdout: it must reach neither that log nor the process arguments.
func TestCapyWebServiceRunsAndRestartsCapyWeb(t *testing.T) {
	h := newCapyWebHome(t)
	h.installed(`echo "$CAPY_WEB_TOKEN" | tee "$HOME/seen-token"
echo "$*" > "$HOME/seen-args"
echo "${SHELL}|${DC_SCRIPT_PHASE-}${DC_WORKSPACE-}${DC_WORKSPACE_DIR-}|$PWD" > "$HOME/seen-env"
echo run >> "$HOME/runs"`)
	h.start()
	h.waitFor("a second run", func() bool { return strings.Count(h.read("runs"), "run") >= 2 })

	token := strings.TrimSpace(h.read("seen-token"))
	if len(token) != 64 {
		t.Fatalf("capy-web got the token %q", token)
	}
	if strings.Contains(h.read("service.log"), token) {
		t.Error("the token must not reach the log")
	}
	if got := strings.TrimSpace(h.read("seen-args")); got != "--bind 0.0.0.0 --port 7474" {
		t.Errorf("capy-web arguments = %q", got)
	}

	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	entry, err := exec.Command("getent", "passwd", me.Username).Output()
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Split(strings.TrimSpace(string(entry)), ":")
	want := fields[len(fields)-1] + "||" + h.dir
	if got := strings.TrimSpace(h.read("seen-env")); got != want {
		t.Errorf("terminal environment = %q, want %q", got, want)
	}
}

// The installer writes capy-web first: a run that fails after that must not pass
// for a complete install, and each failure must wait longer than the last.
func TestCapyWebServiceRetriesAnUnfinishedInstall(t *testing.T) {
	h := newCapyWebHome(t)
	h.script("stubs/curl", `cat <<'INSTALLER'
echo attempt >> "$HOME/attempts"
mkdir -p "$HOME/.local/bin"
printf '#!/bin/bash\necho run >> "$HOME/runs"\n' > "$HOME/.local/bin/capy-web"
chmod +x "$HOME/.local/bin/capy-web"
[ "$(wc -l < "$HOME/attempts")" -ge 3 ]
INSTALLER`)
	h.start()
	h.waitFor("two runs", func() bool { return strings.Count(h.read("runs"), "run") >= 2 })

	if got := strings.Count(h.read("attempts"), "attempt"); got != 3 {
		t.Errorf("install attempts = %d, want 3 (two failures and one success)", got)
	}
	if got := h.read("sleeps"); !strings.HasPrefix(got, "10\n20\n10\n") {
		t.Errorf("waits = %q, want 10 and 20 after the failures, then 10", got)
	}
}

// A capy-web left behind would keep the port and block the next service.
func TestCapyWebServiceStopsCapyWebWithIt(t *testing.T) {
	h := newCapyWebHome(t)
	h.installed(`trap 'echo stopped > "$HOME/stopped"; exit 0' TERM
echo up > "$HOME/up"
while true; do /bin/sleep 0.05; done`)
	cmd := h.start()
	h.waitFor("capy-web", func() bool { return h.read("up") != "" })

	out, err := h.command().CombinedOutput()
	if err != nil || !strings.Contains(string(out), "already running") {
		t.Errorf("a second service must step aside, got %q (%v)", out, err)
	}

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	h.waitFor("capy-web to stop", func() bool { return h.read("stopped") != "" })
}
