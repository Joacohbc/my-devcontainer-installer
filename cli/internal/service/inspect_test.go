package service

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

func TestInspectContainerStateAndImage(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: "running"}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	state, err := svc.ContainerState("c1")
	if err != nil || state != "running" {
		t.Fatalf("ContainerState = %q, %v; want running", state, err)
	}
	if img := svc.ContainerImage("c1"); img != "running" {
		t.Errorf("ContainerImage = %q (mock echoes stdout)", img)
	}
}

func TestInspectShellBuildsExecArgs(t *testing.T) {
	cases := []struct {
		name      string
		user      string
		shellType string
		workdir   string
		command   []string
		noTTY     bool
		wantUser  bool
	}{
		{"default shell", "", "", "", nil, false, false},
		{"typed shell", "devuser", "zsh", "", nil, false, true},
		{"as root with cmd", "root", "", "", []string{"echo", "hi"}, false, true},
		{"no-tty with cmd", "", "", "", []string{"pg_dump", "devdb"}, true, false},
		{"workdir with cmd", "", "", "/workspaces/ws", []string{"pwd"}, false, false},
		{"workdir shell", "devuser", "zsh", "/workspaces/ws", nil, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			runner := &fakeRunner{status: 0, stdout: "running"}
			defer useFakeDocker(runner)()

			svc := InspectService{Report: nopReporter{}}
			if err := svc.Shell("c1", c.user, c.shellType, c.workdir, c.command, c.noTTY); err != nil {
				t.Fatalf("Shell: %v", err)
			}
			call := runner.callContaining("exec")
			if call == nil || !slices.Contains(call, "c1") {
				t.Fatalf("unexpected exec call: %v", call)
			}
			// stdin stays open in both modes (-i); the TTY (-t) is dropped only
			// when noTTY is set, so a redirected stream isn't mangled.
			if !slices.Contains(call, "-i") {
				t.Errorf("expected -i in exec call: %v", call)
			}
			if hasTTY := slices.Contains(call, "-t"); hasTTY == c.noTTY {
				t.Errorf("-t presence = %v, want %v (noTTY=%v, call %v)", hasTTY, !c.noTTY, c.noTTY, call)
			}
			if slices.Contains(call, "-u") != c.wantUser {
				t.Errorf("-u presence = %v, want %v (call %v)", !c.wantUser, c.wantUser, call)
			}
			// Nothing in these images declares a WORKDIR, so Docker's default is
			// "/". -w is the only thing that puts a command in the project.
			if hasWorkdir := slices.Contains(call, "-w"); hasWorkdir != (c.workdir != "") {
				t.Errorf("-w presence = %v, want %v (call %v)", hasWorkdir, c.workdir != "", call)
			}
			if c.workdir != "" && !slices.Contains(call, c.workdir) {
				t.Errorf("expected workdir %q in exec call: %v", c.workdir, call)
			}
			// With no command, launch a login shell so profiles/rc files load.
			// HOME must be re-exported from the live passwd entry: docker exec
			// delivers a stale HOME=/ after the entrypoint's runtime UID remap.
			if len(c.command) == 0 {
				joined := strings.Join(call, " ")
				if !strings.Contains(joined, "exec \"$SH\" -l") || !strings.Contains(joined, "getent passwd") {
					t.Errorf("expected login-shell launcher, got %v", call)
				}
				if !strings.Contains(joined, `export HOME="$H"`) {
					t.Errorf("launcher must re-export HOME from passwd, got %v", call)
				}
				// The session cd's into the user's home, or into the workdir when
				// one was asked for — docker's -w alone is not enough, the home cd
				// would undo it. HOME stays re-exported either way (asserted above):
				// it is about finding rc files, not about where the shell opens.
				if c.workdir == "" && !strings.Contains(joined, `cd "$H"`) {
					t.Errorf("launcher must cd into the user's home, got %v", call)
				}
				if c.workdir != "" {
					if !strings.Contains(joined, "cd '"+c.workdir+"'") {
						t.Errorf("launcher must cd into the workdir %q, got %v", c.workdir, call)
					}
					if strings.Contains(joined, `cd "$H"`) {
						t.Errorf("launcher must not also cd home when a workdir is set, got %v", call)
					}
				}
				if c.shellType != "" && !strings.Contains(joined, "command -v "+c.shellType) {
					t.Errorf("launcher must resolve the typed shell %q, got %v", c.shellType, call)
				}
			}
		})
	}
}

func TestInspectShellFailsWhenNotRunning(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: "exited"}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	if err := svc.Shell("c1", "", "", "", nil, false); err == nil {
		t.Error("expected error when container is not running")
	}
}

func TestInspectLsArgs(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: "running"}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	if err := svc.Ls("c1", "/tmp", true, true); err != nil {
		t.Fatalf("Ls: %v", err)
	}
	call := runner.callContaining("ls")
	if call == nil || !slices.Contains(call, "-l") || !slices.Contains(call, "-a") || !slices.Contains(call, "/tmp") {
		t.Errorf("unexpected ls call: %v", call)
	}
}

func TestInspectCopy(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: "running"}
	defer useFakeDocker(runner)()

	local := filepath.Join(t.TempDir(), "f.txt")
	if err := os.WriteFile(local, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := InspectService{Report: nopReporter{}}
	if err := svc.Copy("c1", local, "/dest"); err != nil {
		t.Fatalf("Copy: %v", err)
	}
	if call := runner.callContaining("cp"); call == nil || !slices.Contains(call, "c1:/dest") {
		t.Errorf("unexpected cp call: %v", call)
	}

	if err := svc.Copy("c1", filepath.Join(t.TempDir(), "missing"), "/dest"); err == nil {
		t.Error("expected error for missing local path")
	}
}

func TestInspectCopyFromContainer(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: "running"}
	defer useFakeDocker(runner)()

	dest := filepath.Join(t.TempDir(), "out.log")
	svc := InspectService{Report: nopReporter{}}
	if err := svc.CopyFromContainer("c1", "/var/log/out.log", dest); err != nil {
		t.Fatalf("CopyFromContainer: %v", err)
	}
	call := runner.callContaining("cp")
	if call == nil || !slices.Contains(call, "c1:/var/log/out.log") || !slices.Contains(call, dest) {
		t.Errorf("unexpected cp call: %v", call)
	}
}

func TestInspectCopyAsset(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: "running"}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}

	// Unknown asset must fail before touching docker.
	if err := svc.CopyAsset("c1", "not-a-real-asset", ""); err == nil {
		t.Error("expected error for unknown asset")
	}

	if err := svc.CopyAsset("c1", "install-claude-code", ""); err != nil {
		t.Fatalf("CopyAsset: %v", err)
	}
	cp := runner.callContaining("cp")
	if cp == nil || !slices.Contains(cp, "c1:/home/devuser/install-claude-code.sh") {
		t.Errorf("expected cp into devuser home, got %v", cp)
	}
	// A follow-up exec must fix ownership/permissions.
	exec := runner.callContaining("exec")
	if exec == nil || !strings.Contains(strings.Join(exec, " "), "chown devuser:devuser") || !strings.Contains(strings.Join(exec, " "), "chmod +x") {
		t.Errorf("expected chown/chmod exec call, got calls %v", runner.calls)
	}
}

func TestInspectCopyAssetCustomDest(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: "running"}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	if err := svc.CopyAsset("c1", "install-opencode", "/tmp/oc.sh"); err != nil {
		t.Fatalf("CopyAsset: %v", err)
	}
	if cp := runner.callContaining("cp"); cp == nil || !slices.Contains(cp, "c1:/tmp/oc.sh") {
		t.Errorf("expected cp to custom dest, got %v", cp)
	}
}

// Context runs the container's own get-devcontainer-context when the image
// already ships it on PATH — no copy required.
func TestInspectContextUsesInstalledScript(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: "running"}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	if err := svc.Context("c1", false); err != nil {
		t.Fatalf("Context: %v", err)
	}

	// The first mention is the `test -x` probe; the run itself is the last one.
	call := runner.lastCallContaining("/home/devuser/.local/bin/get-devcontainer-context")
	if call == nil {
		t.Fatalf("expected the installed script to be executed, got calls %v", runner.calls)
	}
	if !slices.Contains(call, "-u") || !slices.Contains(call, "devuser") {
		t.Errorf("context must run as devuser, got %v", call)
	}
	if slices.Contains(call, "--json") {
		t.Errorf("--json must not be passed unless asked for, got %v", call)
	}
	// Nothing was copied in: the script was already there.
	if cp := runner.callContaining("cp"); cp != nil {
		t.Errorf("expected no docker cp when the script is installed, got %v", cp)
	}
}

func TestInspectContextJSON(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: "running"}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	if err := svc.Context("c1", true); err != nil {
		t.Fatalf("Context: %v", err)
	}
	call := runner.callContaining("--json")
	if call == nil || !slices.Contains(call, "/home/devuser/.local/bin/get-devcontainer-context") {
		t.Errorf("expected --json to be forwarded to the script, got calls %v", runner.calls)
	}
}

// Images built before the aliases module do not ship the script, so Context
// copies it in and runs it from there instead of failing.
func TestInspectContextFallsBackToCopy(t *testing.T) {
	runner := &missingScriptRunner{fakeRunner: fakeRunner{status: 0, stdout: "running"}}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	if err := svc.Context("c1", false); err != nil {
		t.Fatalf("Context: %v", err)
	}

	dest := "/home/devuser/get-devcontainer-context.sh"
	if cp := runner.callContaining("cp"); cp == nil || !slices.Contains(cp, "c1:"+dest) {
		t.Errorf("expected the script to be copied in, got calls %v", runner.calls)
	}
	run := runner.lastCallContaining(dest)
	if run == nil || !slices.Contains(run, "exec") || !slices.Contains(run, "devuser") {
		t.Errorf("expected the copied script to be executed as devuser, got calls %v", runner.calls)
	}
}

// missingScriptRunner behaves like fakeRunner except that the `test -x` probe
// for the installed context script fails, standing in for an older image.
type missingScriptRunner struct{ fakeRunner }

func (r *missingScriptRunner) Run(ctx context.Context, args []string, dir, stdin string, env map[string]string) (int, string, string) {
	if slices.Contains(args, "test") && slices.Contains(args, contextBinPath) {
		return 1, "", ""
	}
	return r.fakeRunner.Run(ctx, args, dir, stdin, env)
}

func TestInspectComposeLogsArgs(t *testing.T) {
	runner := &fakeRunner{status: 0}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	if err := svc.ComposeLogs("compose.yml", true, "100", []string{"web"}); err != nil {
		t.Fatalf("ComposeLogs: %v", err)
	}
	call := runner.callContaining("logs")
	if call == nil || !slices.Contains(call, "--follow") || !slices.Contains(call, "--tail") || !slices.Contains(call, "web") {
		t.Errorf("unexpected compose logs call: %v", call)
	}
}

func TestInspectContainerDetails(t *testing.T) {
	jsonOut := `{
		"Name": "/mycontainer",
		"Config": {"Image": "myimage:latest"},
		"State": {"Status": "running", "StartedAt": "2024-05-15T10:30:05.000000000Z"},
		"Created": "2024-05-15T10:30:00.000000000Z",
		"Mounts": [
			{"Type": "volume", "Name": "myvol", "Source": "/var/lib/docker/volumes/myvol/_data", "Destination": "/home"},
			{"Type": "bind", "Source": "/var/run/docker.sock", "Destination": "/var/run/docker.sock"}
		],
		"NetworkSettings": {
			"Ports": {"22/tcp": [{"HostPort": "2222"}]},
			"Networks": {"bridge": {"IPAddress": "172.17.0.2", "Aliases": ["api", "web"]}}
		}
	}`
	runner := &fakeRunner{status: 0, stdout: jsonOut}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	info, err := svc.ContainerDetails("mycontainer")
	if err != nil {
		t.Fatalf("ContainerDetails: %v", err)
	}
	if info.Name != "mycontainer" {
		t.Errorf("Name = %q, want mycontainer", info.Name)
	}
	if info.Image != "myimage:latest" {
		t.Errorf("Image = %q", info.Image)
	}
	if info.Status != StateRunning {
		t.Errorf("Status = %q", info.Status)
	}
	if info.Created.Year() != 2024 {
		t.Errorf("Created year = %d", info.Created.Year())
	}
	if info.StartedAt.Year() != 2024 {
		t.Errorf("StartedAt year = %d", info.StartedAt.Year())
	}
	if len(info.Volumes) != 2 {
		t.Fatalf("Volumes = %v, want 2 entries", info.Volumes)
	}
	if len(info.Ports) != 1 || info.Ports[0].HostPort != "2222" || info.Ports[0].ContainerPort != "22" || info.Ports[0].Protocol != "tcp" {
		t.Errorf("Ports = %v, want [{2222 22 tcp}]", info.Ports)
	}
	if len(info.IPs) != 1 || info.IPs[0].Network != "bridge" || info.IPs[0].IP != "172.17.0.2" {
		t.Errorf("IPs = %v, want [{bridge 172.17.0.2}]", info.IPs)
	}
	if !slices.Equal(info.IPs[0].Aliases, []string{"api", "web"}) {
		t.Errorf("IPs[0].Aliases = %v, want [api web]", info.IPs[0].Aliases)
	}
}

func TestInspectContainerDetailsNotFound(t *testing.T) {
	runner := &fakeRunner{status: 1}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	if _, err := svc.ContainerDetails("missing"); err == nil {
		t.Error("expected error for missing container")
	}
}

func TestInspectContainerNetworkIPs(t *testing.T) {
	cases := []struct {
		name    string
		stdout  string
		status  int
		wantLen int
		wantErr bool
	}{
		{
			name:    "single network",
			stdout:  "bridge 172.17.0.2\n",
			status:  0,
			wantLen: 1,
		},
		{
			name:    "multiple networks",
			stdout:  "bridge 172.17.0.2\nmynet 10.0.0.5\n",
			status:  0,
			wantLen: 2,
		},
		{
			name:    "docker error",
			stdout:  "",
			status:  1,
			wantErr: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			runner := &fakeRunner{status: c.status, stdout: c.stdout}
			defer useFakeDocker(runner)()

			svc := InspectService{Report: nopReporter{}}
			ips, err := svc.ContainerNetworkIPs("c1")
			if c.wantErr {
				if err == nil {
					t.Error("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("ContainerNetworkIPs: %v", err)
			}
			if len(ips) != c.wantLen {
				t.Fatalf("got %d entries, want %d: %v", len(ips), c.wantLen, ips)
			}
		})
	}
}

func TestInspectListUsers(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: "root\ndaemon\ndevuser\n"}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	users := svc.ListUsers("c1")
	want := []string{"root", "daemon", "devuser"}
	if !slices.Equal(users, want) {
		t.Errorf("ListUsers = %v, want %v", users, want)
	}
}

func TestInspectListUsersUnavailable(t *testing.T) {
	runner := &fakeRunner{status: 1}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	if users := svc.ListUsers("c1"); users != nil {
		t.Errorf("expected nil on docker error, got %v", users)
	}
}

func TestInspectListDir(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: "a\nb/\n\nc"}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	entries, err := svc.ListDir("c1", "/")
	if err != nil {
		t.Fatalf("ListDir: %v", err)
	}
	want := []string{"a", "b/", "c"}
	if !slices.Equal(entries, want) {
		t.Errorf("entries = %v, want %v", entries, want)
	}
	call := runner.callContaining("ls")
	if call == nil || slices.Contains(call, "-a") {
		t.Errorf("expected no -a flag in default ListDir call: %v", call)
	}
}

func TestInspectListDirAll(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: ".dot\na\nb/\n"}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	entries, err := svc.ListDir("c1", "/", true)
	if err != nil {
		t.Fatalf("ListDir: %v", err)
	}
	want := []string{".dot", "a", "b/"}
	if !slices.Equal(entries, want) {
		t.Errorf("entries = %v, want %v", entries, want)
	}
	call := runner.callContaining("ls")
	if call == nil || !slices.Contains(call, "-a") {
		t.Errorf("expected -a flag in ListDir call when all=true: %v", call)
	}
}

func TestInspectListDirEntries(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: ".dot\nfile.txt\ndir/\n"}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	entries, err := svc.ListDirEntries("c1", "/", true)
	if err != nil {
		t.Fatalf("ListDirEntries: %v", err)
	}
	want := []types.DirEntry{
		{Name: ".dot", Dir: false},
		{Name: "file.txt", Dir: false},
		{Name: "dir", Dir: true},
	}
	if !slices.Equal(entries, want) {
		t.Errorf("entries = %+v, want %+v", entries, want)
	}
}

func TestParsePSLines(t *testing.T) {
	stdout := `{"Names":"ws1-devcontainer-ssh","Image":"img1","Status":"Up 2 minutes","State":"running","Labels":"a=b","Ports":"22/tcp"}
{"Names":"ws2-devcontainer-ssh","Image":"img2","Status":"Exited (0)","State":"exited","Labels":"","Ports":""}

not-json-should-be-skipped
{"Image":"no-name-skipped","State":"running"}
`
	lines := parsePSLines(stdout)
	if len(lines) != 2 {
		t.Fatalf("expected 2 parsed lines, got %d: %+v", len(lines), lines)
	}
	if lines[0].Names != "ws1-devcontainer-ssh" || lines[0].Image != "img1" || lines[0].State != "running" {
		t.Errorf("line[0] mis-parsed: %+v", lines[0])
	}
	if lines[1].Names != "ws2-devcontainer-ssh" || lines[1].State != "exited" {
		t.Errorf("line[1] mis-parsed: %+v", lines[1])
	}
}

func TestParsePSLines_Empty(t *testing.T) {
	if lines := parsePSLines("   \n\n"); len(lines) != 0 {
		t.Errorf("expected no lines for blank input, got %+v", lines)
	}
}

func TestInspectListManaged(t *testing.T) {
	stdout := `{"Names":"c1","Image":"img1","Status":"Up 2 minutes","State":"running","Labels":"dev.devcontainer-installer.managed=true","Ports":"22/tcp"}`
	runner := &fakeRunner{status: 0, stdout: stdout}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	containers := svc.ListManaged()
	if len(containers) != 1 {
		t.Fatalf("expected 1 container, got %d", len(containers))
	}
	c := containers[0]
	if c.Name != "c1" || c.Image != "img1" || !c.Managed || c.State != "running" {
		t.Errorf("unexpected container: %+v", c)
	}
}

func TestInspectListAll(t *testing.T) {
	stdout := `{"Names":"c1","Image":"img1","Status":"Up 2 minutes","State":"running","Labels":"dev.devcontainer-installer.managed=true","Ports":"22/tcp"}
{"Names":"c2","Image":"img2","Status":"Up 5 minutes","State":"running","Labels":"other=label","Ports":"80/tcp"}`
	runner := &fakeRunner{status: 0, stdout: stdout}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	containers := svc.ListAll()
	if len(containers) != 2 {
		t.Fatalf("expected 2 containers, got %d", len(containers))
	}
	if !containers[0].Managed {
		t.Errorf("expected container 0 to be managed")
	}
	if containers[1].Managed {
		t.Errorf("expected container 1 to not be managed")
	}
}

func TestInspectListContainers(t *testing.T) {
	stdout := `{"Names":"c1","Image":"img1","Status":"Up 2 minutes","State":"running","Labels":"dev.devcontainer-installer.managed=true","Ports":"22/tcp"}
{"Names":"c2","Image":"img2","Status":"Up 5 minutes","State":"running","Labels":"other=label","Ports":"80/tcp"}`
	runner := &fakeRunner{status: 0, stdout: stdout}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	containers, err := svc.ListContainers(false)
	if err != nil {
		t.Fatalf("ListContainers error: %v", err)
	}
	if len(containers) != 2 {
		t.Fatalf("expected 2 containers, got %d", len(containers))
	}
	if !containers[0].Managed {
		t.Errorf("expected container 0 to be managed")
	}
	if containers[1].Managed {
		t.Errorf("expected container 1 to not be managed")
	}

	call := runner.callContaining("ps")
	if call == nil {
		t.Fatalf("expected docker ps call")
	}
	foundA := false
	for _, arg := range call {
		if arg == "-a" {
			foundA = true
			break
		}
	}
	if !foundA {
		t.Errorf("expected -a flag in docker ps call: %v", call)
	}
}

func TestInspectListContainers_FormatOmitsSize(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: ""}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	if _, err := svc.ListContainers(false); err != nil {
		t.Fatalf("ListContainers error: %v", err)
	}

	call := runner.callContaining("ps")
	if call == nil {
		t.Fatal("expected docker ps call")
	}
	fmtIdx := slices.Index(call, "--format")
	if fmtIdx < 0 || fmtIdx+1 >= len(call) {
		t.Fatalf("expected --format argument in docker ps call: %v", call)
	}
	format := call[fmtIdx+1]
	if format == "{{json .}}" || strings.Contains(format, ".Size") {
		t.Errorf("docker ps --format must avoid {{json .}} and .Size (triggers daemon size=1 walk), got %q", format)
	}
	for _, field := range []string{".Names", ".Image", ".Status", ".State", ".Labels", ".Ports"} {
		if !strings.Contains(format, field) {
			t.Errorf("docker ps --format missing %s: %q", field, format)
		}
	}
}

func TestInspectListContainersWorkspace(t *testing.T) {
	// A compose-managed devcontainer (workspace from the compose project label),
	// a quick-run standalone container, and an unmanaged container.
	stdout := `{"Names":"myws-devcontainer-ssh","Image":"img1","Status":"Up","State":"running","Labels":"dev.devcontainer-installer.managed=true,com.docker.compose.project=myws","Ports":""}
{"Names":"quick-node","Image":"img2","Status":"Exited (0)","State":"exited","Labels":"dev.devcontainer-installer.managed=true,dev.devcontainer-installer.quick-run=nodejs","Ports":""}
{"Names":"other","Image":"img3","Status":"Up","State":"running","Labels":"foo=bar","Ports":""}`
	runner := &fakeRunner{status: 0, stdout: stdout}
	defer useFakeDocker(runner)()

	svc := InspectService{Report: nopReporter{}}
	containers, err := svc.ListContainers(false)
	if err != nil {
		t.Fatalf("ListContainers error: %v", err)
	}
	if len(containers) != 3 {
		t.Fatalf("expected 3 containers, got %d", len(containers))
	}
	want := map[string]struct {
		workspace string
		managed   bool
	}{
		"myws-devcontainer-ssh": {"myws", true},
		"quick-node":            {"standalone", true},
		"other":                 {"", false},
	}
	for _, c := range containers {
		w, ok := want[c.Name]
		if !ok {
			t.Errorf("unexpected container %q", c.Name)
			continue
		}
		if c.Workspace != w.workspace {
			t.Errorf("%s: Workspace = %q, want %q", c.Name, c.Workspace, w.workspace)
		}
		if c.Managed != w.managed {
			t.Errorf("%s: Managed = %v, want %v", c.Name, c.Managed, w.managed)
		}
	}
}

type inspectErrRunner struct {
	status int
	stdout string
	stderr string
}

func (r *inspectErrRunner) Run(_ context.Context, args []string, _ string, _ string, _ map[string]string) (int, string, string) {
	if len(args) >= 2 && args[1] == "version" {
		return 0, "27.0.0", ""
	}
	return r.status, r.stdout, r.stderr
}

func TestInspectContainerStateAndIPs(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		stdout     string
		stderr     string
		wantState  ContainerState
		wantIPs    int
		wantExists bool
		wantErr    bool
	}{
		{
			name:       "running with networks",
			status:     0,
			stdout:     "running\nbridge 172.17.0.2\nmynet 10.0.0.5\n",
			wantState:  StateRunning,
			wantIPs:    2,
			wantExists: true,
		},
		{
			name:       "stopped without networks",
			status:     0,
			stdout:     "exited\n",
			wantState:  StateExited,
			wantIPs:    0,
			wantExists: true,
		},
		{
			name:       "absent no such object",
			status:     1,
			stderr:     "Error: No such object: missing\n",
			wantExists: false,
		},
		{
			name:       "absent no such container",
			status:     1,
			stderr:     "Error response from daemon: No such container: missing\n",
			wantExists: false,
		},
		{
			name:    "daemon unreachable returns error",
			status:  1,
			stderr:  "Cannot connect to the Docker daemon at unix:///var/run/docker.sock",
			wantErr: true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			defer useFakeDocker(&inspectErrRunner{
				status: c.status,
				stdout: c.stdout,
				stderr: c.stderr,
			})()
			svc := InspectService{Report: nopReporter{}}
			state, ips, exists, err := svc.ContainerStateAndIPs("c1")
			if c.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if exists != c.wantExists {
				t.Fatalf("exists = %v, want %v", exists, c.wantExists)
			}
			if state != c.wantState {
				t.Errorf("state = %q, want %q", state, c.wantState)
			}
			if len(ips) != c.wantIPs {
				t.Errorf("len(ips) = %d, want %d (%v)", len(ips), c.wantIPs, ips)
			}
		})
	}
}
