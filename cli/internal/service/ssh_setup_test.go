package service

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/sshdefaults"
)

// stdoutSetupUI prints like the real console, so tests can capture stdout.
type stdoutSetupUI struct{ nopReporter }

func (stdoutSetupUI) Info(format string, args ...any)    { fmt.Printf(format+"\n", args...) }
func (stdoutSetupUI) Warn(format string, args ...any)    { fmt.Printf(format+"\n", args...) }
func (stdoutSetupUI) Success(format string, args ...any) { fmt.Printf(format+"\n", args...) }
func (stdoutSetupUI) Print(s string)                     { fmt.Print(s) }
func (stdoutSetupUI) Ok(s string)                        { fmt.Println(s) }
func (stdoutSetupUI) Log(s string)                       { fmt.Println(s) }
func (stdoutSetupUI) Select(_ string, _ []Option, initial Option) (Option, error) {
	return initial, nil
}
func (stdoutSetupUI) ConfirmDefault(_ string, initial bool) (bool, error) { return initial, nil }
func (stdoutSetupUI) AskDefault(_ string, initial string, _ func(string) error) (string, error) {
	return initial, nil
}

// scriptedAliasPrompter is a fake aliasPrompter: it returns a canned Select
// choice and, for the rename branch, a canned alias from AskDefault.
type scriptedAliasPrompter struct {
	selectValue string
	renameTo    string
	selectErr   error
}

func (p scriptedAliasPrompter) AskDefault(_ string, initial string, validate func(string) error) (string, error) {
	val := p.renameTo
	if val == "" {
		val = initial
	}
	if validate != nil {
		if err := validate(val); err != nil {
			return "", err
		}
	}
	return val, nil
}

func (p scriptedAliasPrompter) Select(_ string, _ []Option, initial Option) (Option, error) {
	if p.selectErr != nil {
		return Option{}, p.selectErr
	}
	return Option{Value: p.selectValue}, nil
}

// The remote config block builds purely from the alias, remote host and
// container — with no container IP — proving no key generation or
// installation needs to have happened first.
func TestBuildConfigBlock_RemoteNeedsNoKeyInstall(t *testing.T) {
	f := &SshSetupRequest{
		Alias:     "myws",
		User:      "devuser",
		Key:       "~/.ssh/id_myws",
		Remote:    "user@host",
		Container: "myws-devcontainer-ssh",
	}
	block, err := BuildConfigBlock(sshdefaults.ModeRemote, *f, "", sshdefaults.KindWorkspace, "myws")
	if err != nil {
		t.Fatalf("buildConfigBlock(remote): %v", err)
	}
	for _, want := range []string{"# devcontainer-cli:managed v=1 kind=workspace ref=myws alias=myws", "Host myws", "ProxyCommand ssh user@host", "myws-devcontainer-ssh"} {
		if !strings.Contains(block, want) {
			t.Errorf("remote block missing %q:\n%s", want, block)
		}
	}
}

// EmitRemoteConfig hands over the shared managed key: it renders the export
// snippet (embedding the private+public key bytes) plus a config block whose
// IdentityFile uses the ~/.ssh form, never this host's absolute home path.
func TestEmitRemoteConfig_ExportsSharedKey(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "id_devcontainer")
	if err := os.WriteFile(keyPath, []byte("PRIV-KEY"), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	if err := os.WriteFile(keyPath+".pub", []byte("ssh-ed25519 PUB"), 0o644); err != nil {
		t.Fatalf("write pub: %v", err)
	}

	f := &SshSetupRequest{
		Alias:     "myws",
		User:      "devuser",
		Key:       keyPath,
		Remote:    "user@host",
		Container: "myws-devcontainer-ssh",
	}

	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout = w
	emitErr := (SshSetupService{UI: stdoutSetupUI{}}).EmitRemoteConfig(*f, sshdefaults.KindWorkspace, "myws")
	_ = w.Close()
	os.Stdout = orig
	if emitErr != nil {
		t.Fatalf("EmitRemoteConfig: %v", emitErr)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read captured stdout: %v", err)
	}
	got := string(out)

	if !strings.Contains(got, "IdentityFile ~/.ssh/"+sshdefaults.KeyName) {
		t.Errorf("remote block should render IdentityFile with ~/.ssh, got:\n%s", got)
	}
	for _, frag := range []string{"PRIV-KEY", "ssh-ed25519 PUB", "ProxyCommand ssh user@host"} {
		if !strings.Contains(got, frag) {
			t.Errorf("export output missing %q:\n%s", frag, got)
		}
	}
	// The container already has the shared key in authorized_keys from the host
	// run, so remote output must not include a container-install one-liner.
	if strings.Contains(got, "docker exec") || strings.Contains(got, "authorized_keys") {
		t.Errorf("remote output must not install into the container, got:\n%s", got)
	}
	if strings.Contains(got, dir) {
		t.Errorf("remote output must not leak this host's absolute key path, got:\n%s", got)
	}
	// f itself must stay untouched — the tilde rewrite is local to the render.
	if f.Key != keyPath {
		t.Errorf("EmitRemoteConfig mutated req.Key to %q", f.Key)
	}
}

// The shared key is reused by every workspace: applyWorkspaceDefaults rewrites
// the alias/container but must NOT rewrite the key per workspace.
func TestApplyWorkspaceDefaults_KeepsSharedKey(t *testing.T) {
	managed := domain.DefaultManagedSSHKeyPath()
	f := &SshSetupRequest{
		Alias:     sshdefaults.Alias,
		Key:       managed,
		Container: sshdefaults.ServiceName,
	}
	ApplyWorkspaceDefaults(f, "myws")
	if f.Key != managed {
		t.Errorf("applyWorkspaceDefaults rewrote f.Key to %q; the shared key must be left untouched", f.Key)
	}
	if f.Alias != "myws" {
		t.Errorf("expected alias defaulted to workspace, got %q", f.Alias)
	}
}

// In assume-yes mode an existing alias is overwritten without prompting,
// preserving the previous non-interactive default.
func TestResolveAliasConflict_AssumeYesOverwrites(t *testing.T) {
	f := &SshSetupRequest{Alias: "myws", AssumeYes: true}
	// A prompter that would explode if consulted proves assume-yes short-circuits.
	got, err := ResolveAliasConflict(scriptedAliasPrompter{selectErr: errProbe}, f)
	if err != nil {
		t.Fatalf("ResolveAliasConflict: %v", err)
	}
	if got != AliasOverwrite {
		t.Errorf("assume-yes action = %v, want AliasOverwrite", got)
	}
	if f.Alias != "myws" {
		t.Errorf("assume-yes must not rename alias, got %q", f.Alias)
	}
}

func TestResolveAliasConflict_Overwrite(t *testing.T) {
	f := &SshSetupRequest{Alias: "myws"}
	got, err := ResolveAliasConflict(scriptedAliasPrompter{selectValue: "overwrite"}, f)
	if err != nil {
		t.Fatalf("ResolveAliasConflict: %v", err)
	}
	if got != AliasOverwrite {
		t.Errorf("action = %v, want AliasOverwrite", got)
	}
	if f.Alias != "myws" {
		t.Errorf("overwrite must keep alias, got %q", f.Alias)
	}
}

func TestResolveAliasConflict_Skip(t *testing.T) {
	f := &SshSetupRequest{Alias: "myws"}
	got, err := ResolveAliasConflict(scriptedAliasPrompter{selectValue: "skip"}, f)
	if err != nil {
		t.Fatalf("ResolveAliasConflict: %v", err)
	}
	if got != AliasSkip {
		t.Errorf("action = %v, want AliasSkip", got)
	}
}

// Choosing "rename" prompts for a new alias and updates f.Alias so the caller
// rebuilds (and re-checks) the block under the new name.
func TestResolveAliasConflict_RenameUpdatesAlias(t *testing.T) {
	f := &SshSetupRequest{Alias: "myws"}
	got, err := ResolveAliasConflict(scriptedAliasPrompter{selectValue: "rename", renameTo: "myws-2"}, f)
	if err != nil {
		t.Fatalf("ResolveAliasConflict: %v", err)
	}
	if got != AliasRename {
		t.Errorf("action = %v, want AliasRename", got)
	}
	if f.Alias != "myws-2" {
		t.Errorf("rename should set alias to %q, got %q", "myws-2", f.Alias)
	}
}

func TestValidateAliasName(t *testing.T) {
	cases := []struct {
		in      string
		wantErr bool
	}{
		{"myws", false},
		{"", true},
		{"   ", true},
	}
	for _, c := range cases {
		err := ValidateAliasName(c.in)
		if (err != nil) != c.wantErr {
			t.Errorf("ValidateAliasName(%q) err=%v, wantErr=%v", c.in, err, c.wantErr)
		}
	}
}

// The exported remote block lands in another machine's ~/.ssh/config, so — like
// IdentityFile — its known_hosts path must be ~-relative, never this host's.
func TestEmitRemoteConfig_KnownHostsIsTildeRelative(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "id_devcontainer")
	if err := os.WriteFile(keyPath, []byte("PRIV-KEY"), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	if err := os.WriteFile(keyPath+".pub", []byte("ssh-ed25519 PUB"), 0o644); err != nil {
		t.Fatalf("write pub: %v", err)
	}

	f := &SshSetupRequest{
		Alias:      "myws",
		User:       "devuser",
		Key:        keyPath,
		KnownHosts: filepath.Join(dir, "known_hosts"),
		Remote:     "user@host",
		Container:  "myws-devcontainer-ssh",
	}

	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout = w
	emitErr := (SshSetupService{UI: stdoutSetupUI{}}).EmitRemoteConfig(*f, sshdefaults.KindWorkspace, "myws")
	_ = w.Close()
	os.Stdout = orig
	if emitErr != nil {
		t.Fatalf("EmitRemoteConfig: %v", emitErr)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read captured stdout: %v", err)
	}
	got := string(out)

	if !strings.Contains(got, "UserKnownHostsFile "+sshdefaults.RemoteKnownHostsPath) {
		t.Errorf("remote block should point at %s:\n%s", sshdefaults.RemoteKnownHostsPath, got)
	}
	if strings.Contains(got, dir) {
		t.Errorf("remote output must not leak this host's absolute paths:\n%s", got)
	}
	// The rewrite is local to the render; f keeps this host's managed path.
	if f.KnownHosts == sshdefaults.RemoteKnownHostsPath {
		t.Error("EmitRemoteConfig mutated req.KnownHosts")
	}
}

var errProbe = fmtError("prompter should not be consulted")

type fmtError string

func (e fmtError) Error() string { return string(e) }

func TestSshSetupRun_ViaRequiresContainer(t *testing.T) {
	_, err := SshSetupService{UI: stdoutSetupUI{}}.Run(SshSetupRequest{Via: "me@b"})
	if err == nil || !strings.Contains(err.Error(), "container") {
		t.Fatalf("err = %v, want an error requiring a container", err)
	}
}

// An explicit --container bypasses workspace discovery: no compose file, the
// default alias becomes the container name, and the block is keyed by it.
func TestResolveTarget_ExplicitContainerSkipsTheWorkspace(t *testing.T) {
	req := SshSetupRequest{Cwd: t.TempDir(), Alias: sshdefaults.Alias, Container: "loose", ContainerExplicit: true, ComposeFile: "x.yml"}
	ws, err := SshSetupService{UI: stdoutSetupUI{}}.resolveTarget(&req)
	if err != nil {
		t.Fatalf("resolveTarget: %v", err)
	}
	if ws != NoWorkspace || req.Alias != "loose" || req.ComposeFile != "" {
		t.Errorf("got ws=%q alias=%q compose=%q", ws, req.Alias, req.ComposeFile)
	}
}

// Without a project compose file, workspace mode asks the command layer's
// picker, and fails with a --container hint when there is none.
func TestResolveTarget_NoComposeUsesThePicker(t *testing.T) {
	dir := t.TempDir()
	svc := SshSetupService{UI: stdoutSetupUI{}}
	req := SshSetupRequest{Cwd: dir, Alias: sshdefaults.Alias, ComposeFile: RelativeComposeFile("ws")}
	if _, err := svc.resolveTarget(&req); err == nil || !strings.Contains(err.Error(), "--container") {
		t.Fatalf("err = %v, want a --container hint", err)
	}
	req = SshSetupRequest{Cwd: dir, Alias: sshdefaults.Alias, ComposeFile: RelativeComposeFile("ws"), PickContainer: func() (string, error) { return "picked", nil }}
	if _, err := svc.resolveTarget(&req); err != nil {
		t.Fatalf("resolveTarget: %v", err)
	}
	if req.Container != filepath.Base(dir)+"-"+sshdefaults.ServiceName && req.Container != domain.SanitizeDockerName(filepath.Base(dir), "devcontainer")+"-"+sshdefaults.ServiceName {
		t.Errorf("container = %q, want the workspace devcontainer", req.Container)
	}
}

// 'container start' only reaches the local daemon, so the hint must not name
// it for a container behind 'access ssh via'.
func TestContainerNotRunningError_NamesStartOnlyLocally(t *testing.T) {
	local := ContainerStoppedError("box", "").Error()
	if !strings.Contains(local, "devcontainer-cli container start box") {
		t.Errorf("local hint = %q, want 'container start box'", local)
	}
	remote := ContainerStoppedError("box", "me@host").Error()
	if strings.Contains(remote, "container start") || !strings.Contains(remote, "me@host") {
		t.Errorf("via hint = %q, want the remote host and no 'container start'", remote)
	}
}

func TestReversePrefixesAreLowercase(t *testing.T) {
	_, err := ParseTunnelSpec("reverse:0.0.0.0:8080:80", "", false)
	if err == nil || !strings.Contains(err.Error(), "'reverse:'") {
		t.Errorf("err = %v, want the documented lowercase 'reverse:' wording", err)
	}
	for _, p := range ReversePrefixes {
		if p != strings.ToLower(p) {
			t.Errorf("prefix %q is not lowercase", p)
		}
	}
}

func TestValidatePullProfile(t *testing.T) {
	if err := RequireSingleProfile("nodejs"); err != nil {
		t.Errorf("single profile rejected: %v", err)
	}
	if err := ValidatePullProfile("nodejs,go"); err == nil || !strings.Contains(err.Error(), "accepts exactly one profile") {
		t.Errorf("err = %v, want the single-profile error", err)
	}
	if err := ValidatePullProfile("definitely-not-a-profile"); err == nil {
		t.Error("unknown profile accepted")
	}
}

func TestKeyExistsNeedsBothHalves(t *testing.T) {
	key := filepath.Join(t.TempDir(), "id")
	if err := os.WriteFile(key, []byte("k"), 0o600); err != nil {
		t.Fatal(err)
	}
	if (SshService{}).KeyExists(key) {
		t.Error("KeyExists true without the .pub half")
	}
	if err := os.WriteFile(key+".pub", []byte("p"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !(SshService{}).KeyExists(key) {
		t.Error("KeyExists false with both halves")
	}
}

// A container that is gone was told to 'container start' it, which cannot
// bring back a container that no longer exists.
func TestEnsureStack_GoneContainerIsNotToldToStart(t *testing.T) {
	defer useFakeDocker(&fakeRunner{status: 1, stderr: "Error: No such object: box"})()

	req := SshSetupRequest{Container: "box", ContainerExplicit: true}
	err := SshSetupService{UI: stdoutSetupUI{}}.ensureStack(&req)
	if err == nil || !strings.Contains(err.Error(), "not found") || strings.Contains(err.Error(), "container start") || strings.Contains(err.Error(), "system clean ssh") {
		t.Fatalf("error = %v, want the gone-container hint", err)
	}
}
