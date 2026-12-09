package service

import (
	"archive/zip"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/modules/dockerfile"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/assets"
)

type cmdReply struct {
	status int
	stdout string
	stderr string
}

type perCmdRunner struct {
	replies map[string]cmdReply
	calls   [][]string
}

func (r *perCmdRunner) Run(_ context.Context, args []string, _ string, _ string, _ map[string]string) (int, string, string) {
	if len(args) >= 2 && args[1] == "version" {
		return 0, "27.0.0", ""
	}
	r.calls = append(r.calls, args)
	joined := strings.Join(args, " ")
	for k, rep := range r.replies {
		if strings.Contains(joined, k) {
			return rep.status, rep.stdout, rep.stderr
		}
	}
	return 0, "", ""
}

func (r *perCmdRunner) callContaining(sub string) []string {
	for _, c := range r.calls {
		if slices.Contains(c, sub) {
			return c
		}
	}
	return nil
}

func requireGNUCoreutils(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}
	if runtime.GOOS == "darwin" {
		if out, err := exec.Command("readlink", "--version").CombinedOutput(); err != nil || !strings.Contains(string(out), "GNU") {
			t.Skip("GNU coreutils (readlink -m) required for sync script shell test")
		}
	}
}

func evalTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCleanupModuleShipsSharedVolumesLibAndGeneratedTable(t *testing.T) {
	if !slices.Contains(dockerfile.CleanupModule.CopyFiles, types.SharedVolumesLibFile) {
		t.Errorf("cleanup module must copy %s into the build dir", types.SharedVolumesLibFile)
	}
	if slices.Contains(dockerfile.CleanupModule.CopyFiles, types.SharedVolumesTableFileName) {
		t.Errorf("%s is generated; it must not go through Preflight", types.SharedVolumesTableFileName)
	}
	rendered := dockerfile.CleanupModule.Render(nil)
	for _, want := range []string{
		fmt.Sprintf("COPY %s %s/%s", types.SharedVolumesLibFile, types.SharedVolumesLibDir, types.SharedVolumesLibFile),
		fmt.Sprintf("COPY %s %s/%s", types.SharedVolumesTableFileName, types.SharedVolumesLibDir, types.SharedVolumesTableFileName),
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("cleanup Dockerfile must contain %q, got:\n%s", want, rendered)
		}
	}
}

func TestSharedVolumesCatalogueIsDeclaredOnlyInGo(t *testing.T) {
	for _, name := range []string{types.SharedVolumesLibFile, "shared-volumes-sync.sh", "entrypoint.sh"} {
		data, err := assets.Content(name)
		if err != nil {
			t.Fatalf("reading asset %s: %v", name, err)
		}
		text := string(data)
		for _, forbidden := range []string{".claude.json", ".config/herdr", ".cargo/registry", ".yarn/berry"} {
			if strings.Contains(text, forbidden) {
				t.Errorf("asset %s must not hardcode catalogue entry %q", name, forbidden)
			}
		}
	}
}

func TestEnsureSharedVolumeLabelsAndFailure(t *testing.T) {
	okRunner := &perCmdRunner{
		replies: map[string]cmdReply{
			"volume inspect devcontainer-vol-java": {status: 1},
			"volume create":                        {status: 0},
		},
	}
	defer useFakeDocker(okRunner)()

	if err := EnsureSharedVolumes([]string{"java"}); err != nil {
		t.Fatalf("EnsureSharedVolumes: %v", err)
	}
	createCall := okRunner.callContaining("create")
	if createCall == nil {
		t.Fatal("expected docker volume create call")
	}
	joined := strings.Join(createCall, " ")
	for _, want := range []string{
		types.LabelManaged + "=true",
		types.LabelSharedVolume + "=java",
		"devcontainer-vol-java",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("docker volume create missing %q: %v", want, createCall)
		}
	}

	failRunner := &perCmdRunner{
		replies: map[string]cmdReply{
			"volume inspect": {status: 1},
			"volume create":  {status: 1, stderr: "permission denied"},
		},
	}
	defer useFakeDocker(failRunner)()

	if err := EnsureSharedVolumes([]string{"java"}); err == nil {
		t.Fatal("expected error when docker volume create exits non-zero")
	}
	svc := SharedVolumeService{Report: nopReporter{}}
	if _, _, err := svc.Create([]string{"java"}); err == nil {
		t.Fatal("expected Create to fail when docker volume create exits non-zero")
	}
}

func TestSharedVolumeService_ListCreateClean(t *testing.T) {
	runner := &perCmdRunner{
		replies: map[string]cmdReply{
			"volume ls":                              {status: 0, stdout: "devcontainer-vol-java\n"},
			"volume inspect devcontainer-vol-java":   {status: 0},
			"volume inspect devcontainer-vol-python": {status: 1},
			"volume create":                          {status: 0},
			"volume rm":                              {status: 0},
		},
	}
	defer useFakeDocker(runner)()

	svc := SharedVolumeService{Report: nopReporter{}}
	statuses, err := svc.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(statuses) != len(catalog.AllSharedVolumes()) {
		t.Fatalf("List returned %d items, want %d", len(statuses), len(catalog.AllSharedVolumes()))
	}
	var javaFound bool
	for _, st := range statuses {
		if st.Spec.ID == "java" {
			javaFound = true
			if !st.Exists {
				t.Error("expected java volume to be marked Exists=true")
			}
		}
	}
	if !javaFound {
		t.Error("expected java in List()")
	}

	created, existing, err := svc.Create([]string{"java", "python", "java"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !slices.Equal(existing, []string{"java"}) || !slices.Equal(created, []string{"python"}) {
		t.Errorf("Create = (created=%v, existing=%v), want ([python], [java])", created, existing)
	}

	if _, _, err := svc.Create([]string{"nope"}); err == nil {
		t.Error("expected error for unknown volume id")
	}

	dryRemoved, err := svc.Clean([]string{"java"}, CleanOptions{DryRun: true, Interactive: false})
	if err != nil {
		t.Fatalf("Clean dry-run: %v", err)
	}
	if !slices.Equal(dryRemoved, []string{"java"}) {
		t.Errorf("Clean dry-run = %v, want [java]", dryRemoved)
	}
	if runner.callContaining("rm") != nil {
		t.Error("dry-run must not invoke docker volume rm")
	}

	if _, err := svc.Clean([]string{"java"}, CleanOptions{Interactive: false, Yes: false}); err == nil {
		t.Error("expected error in non-interactive mode without --yes")
	}

	removed, err := svc.Clean([]string{"java", "java"}, CleanOptions{Yes: true, Interactive: false})
	if err != nil {
		t.Fatalf("Clean --yes: %v", err)
	}
	if !slices.Equal(removed, []string{"java"}) {
		t.Errorf("Clean --yes = %v, want [java]", removed)
	}
	if runner.callContaining("rm") == nil {
		t.Error("expected docker volume rm call")
	}
}

func TestSharedVolumeService_SyncFromHostAndAliases(t *testing.T) {
	runner := &fakeRunner{status: 0, stdout: "COPIED\n"}
	defer useFakeDocker(runner)()

	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := SharedVolumeService{Report: nopReporter{}}
	claudeSpec, _ := catalog.SharedVolumeByID("claude-code")
	codexSpec, _ := catalog.SharedVolumeByID("codex-cli")

	res, err := svc.SyncFromHost([]types.SharedVolumeSpec{claudeSpec, codexSpec}, home, false)
	if err != nil {
		t.Fatalf("SyncFromHost: %v", err)
	}
	if len(res.Copied) != 2 || len(res.Missing) != 1 {
		t.Errorf("SyncFromHost = %+v, want 2 copied and 1 missing", res)
	}
	runCall := runner.callContaining("run")
	if runCall == nil || !slices.Contains(runCall, "devcontainer-vol-claude-code:/vol") {
		t.Errorf("expected mount of devcontainer-vol-claude-code, got %v", runCall)
	}

	if err := svc.SyncAliases("alias gs='git status'\n"); err != nil {
		t.Fatalf("SyncAliases: %v", err)
	}
}

func TestSyncAliasesFailure(t *testing.T) {
	runner := &perCmdRunner{
		replies: map[string]cmdReply{
			"volume inspect": {status: 0},
			"run":            {status: 1, stderr: "boom"},
		},
	}
	defer useFakeDocker(runner)()

	svc := SharedVolumeService{Report: nopReporter{}}
	if err := svc.SyncAliases("alias x=y\n"); err == nil {
		t.Fatal("expected SyncAliases to return error on helper failure")
	}
}

func TestSharedVolumeService_BackupToZip(t *testing.T) {
	claudeSpec, _ := catalog.SharedVolumeByID("claude-code")
	missingRunner := &perCmdRunner{
		replies: map[string]cmdReply{
			"volume inspect": {status: 1},
		},
	}
	defer useFakeDocker(missingRunner)()

	svc := SharedVolumeService{Report: nopReporter{}}
	if _, err := svc.BackupToZip([]types.SharedVolumeSpec{claudeSpec}, filepath.Join(t.TempDir(), "out.zip")); err == nil {
		t.Fatal("expected error when no requested shared volumes exist")
	}

	// Verify writeZipFromDir + BackupToZip error path when helper returns no files.
	emptyRunner := &perCmdRunner{
		replies: map[string]cmdReply{
			"volume inspect": {status: 0},
			"run":            {status: 0},
		},
	}
	defer useFakeDocker(emptyRunner)()
	if _, err := svc.BackupToZip([]types.SharedVolumeSpec{claudeSpec}, filepath.Join(t.TempDir(), "out.zip")); err == nil {
		t.Fatal("expected error when volume contains no backed up entries")
	}
}

func TestSharedVolumeService_BackupAndRestoreZip(t *testing.T) {
	stageDir := t.TempDir()
	zipPath := filepath.Join(t.TempDir(), "backup.zip")

	if err := os.MkdirAll(filepath.Join(stageDir, "claude-code", "claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stageDir, "claude-code", "claude", "cfg"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeZipFromDir(stageDir, zipPath, []string{"claude-code"}); err != nil {
		t.Fatalf("writeZipFromDir: %v", err)
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	var hasCfg bool
	for _, f := range zr.File {
		if f.Name == "claude-code/claude/cfg" {
			hasCfg = true
		}
	}
	zr.Close()
	if !hasCfg {
		t.Fatal("expected claude-code/claude/cfg in zip")
	}

	runner := &fakeRunner{status: 0, stdout: "RESTORED claude\n"}
	defer useFakeDocker(runner)()

	svc := SharedVolumeService{Report: nopReporter{}}
	claudeSpec, _ := catalog.SharedVolumeByID("claude-code")
	ghSpec, _ := catalog.SharedVolumeByID("github-cli")

	res, err := svc.RestoreFromZip(zipPath, []types.SharedVolumeSpec{claudeSpec, ghSpec}, false)
	if err != nil {
		t.Fatalf("RestoreFromZip: %v", err)
	}
	if !slices.Equal(res.Restored, []string{"claude-code/claude"}) {
		t.Errorf("Restored = %v, want [claude-code/claude]", res.Restored)
	}
	if !slices.Equal(res.Missing, []string{"github-cli"}) {
		t.Errorf("Missing = %v, want [github-cli]", res.Missing)
	}
}

func TestExtractZipToDir_RejectsSymlinkZipSlip(t *testing.T) {
	root := evalTempDir(t)
	outside := filepath.Join(root, "outside")
	dest := filepath.Join(root, "dest")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}

	zipPath := filepath.Join(root, "evil.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)

	// Symlink entry pointing outside dest.
	symHdr := &zip.FileHeader{Name: "escape", Method: zip.Deflate}
	symHdr.SetMode(os.ModeSymlink | 0o777)
	sw, err := zw.CreateHeader(symHdr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sw.Write([]byte(outside)); err != nil {
		t.Fatal(err)
	}

	// Regular file attempting to write through the symlink.
	fileHdr := &zip.FileHeader{Name: "escape/pwned.txt", Method: zip.Deflate}
	fileHdr.SetMode(0o644)
	fw, err := zw.CreateHeader(fileHdr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte("pwned")); err != nil {
		t.Fatal(err)
	}
	// 2-symlink attack: symlink #1 escapes outside, symlink #2 creates nested
	// parent through symlink #1. ensureSafeParent must reject before MkdirAll.
	symHdr2 := &zip.FileHeader{Name: "escape/nested/pwned", Method: zip.Deflate}
	symHdr2.SetMode(os.ModeSymlink | 0o777)
	sw2, err := zw.CreateHeader(symHdr2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sw2.Write([]byte("foo")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()

	if err := extractZipToDir(zipPath, dest); err == nil {
		t.Fatal("expected extractZipToDir to reject symlink zip-slip")
	}
	if _, err := os.Stat(filepath.Join(outside, "pwned.txt")); !os.IsNotExist(err) {
		t.Fatalf("symlink zip-slip must never write outside dest (err=%v)", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "nested")); !os.IsNotExist(err) {
		t.Fatalf("symlink zip-slip must never create directories outside dest (err=%v)", err)
	}
}

func TestStageInScriptSucceedsWithEmptyOwner(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}
	root := t.TempDir()
	vol := filepath.Join(root, "vol")
	stage := filepath.Join(root, "stage")
	for _, d := range []string{vol, filepath.Join(stage, "claude")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(stage, "claude", "cfg"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := strings.ReplaceAll(stageInScript, "/vol", vol)
	script = strings.ReplaceAll(script, "/stage", stage)
	cmd := exec.Command("sh", "-c", script)
	cmd.Env = append(os.Environ(), "ENTRY_IDS=claude", "ENTRY_FORCE=1", "SC_OWNER=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("stageInScript with empty SC_OWNER failed: %v\n%s", err, out)
	}
}

func TestSyncEntryScriptLoadsBothLibraries(t *testing.T) {
	script := syncEntryScript()
	for _, fn := range []string{"shared_volume_aliases", "shared_volume_target_vol", "fix_symlinks"} {
		if !strings.Contains(script, fn) {
			t.Errorf("syncEntryScript missing %q", fn)
		}
	}
}

func TestSyncEntryScriptFixesSymlinks(t *testing.T) {
	requireGNUCoreutils(t)
	root := evalTempDir(t)
	vol := filepath.Join(root, "vol")
	host := filepath.Join(root, "host")
	for _, d := range []string{
		vol,
		filepath.Join(host, ".agents", "skills", "cross-skill"),
		filepath.Join(host, ".claude", "skills"),
		filepath.Join(host, ".claude", "extra"),
		filepath.Join(host, ".config", "antigravity", "sub"),
		filepath.Join(host, ".gemini", "antigravity-cli", "skills"),
		filepath.Join(host, "host-only"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(host, ".claude", "extra", "file.txt"), []byte("same"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(host, "host-only", "data.txt"), []byte("hostdata"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Top-level same-volume relative link -> kept relative.
	if err := os.Symlink("../.claude.json", filepath.Join(host, ".claude", "rel-same-vol")); err != nil {
		t.Fatal(err)
	}
	// 2. Cross-volume relative link -> repointed to $ENTRY_DEV_HOME/.agents/...
	if err := os.Symlink("../../.agents/skills/cross-skill", filepath.Join(host, ".claude", "skills", "cross-skill")); err != nil {
		t.Fatal(err)
	}
	// 3. Absolute host link into same volume -> repointed to $ENTRY_DEV_HOME/.claude/extra/file.txt.
	if err := os.Symlink(filepath.Join(host, ".claude", "extra", "file.txt"), filepath.Join(host, ".claude", "abs-same-vol")); err != nil {
		t.Fatal(err)
	}
	// 4. Non-shared host link -> replaced with real copy.
	if err := os.Symlink(filepath.Join(host, "host-only", "data.txt"), filepath.Join(host, ".claude", "non-shared")); err != nil {
		t.Fatal(err)
	}
	// 5. Dangling link -> preserved without failing.
	if err := os.Symlink("/nonexistent/target", filepath.Join(host, ".claude", "dangling")); err != nil {
		t.Fatal(err)
	}
	// 6. Nested-target same-volume relative link (.config/antigravity/sub -> ../../../.gemini/...) -> repointed to $ENTRY_DEV_HOME.
	if err := os.Symlink("../../../.gemini/antigravity-cli/skills", filepath.Join(host, ".config", "antigravity", "sub", "nested-rel")); err != nil {
		t.Fatal(err)
	}

	runSync := func(volID, entryID, target string) {
		t.Helper()
		script := strings.ReplaceAll(syncEntryScript(), "/vol", vol)
		script = strings.ReplaceAll(script, "/host", host)
		cmd := exec.Command("sh", "-c", script)
		cmd.Env = append(os.Environ(),
			"ENTRY_VOL_ID="+volID,
			"ENTRY_ID="+entryID,
			"ENTRY_TARGET="+target,
			"ENTRY_KIND=dir",
			"ENTRY_FORCE=1",
			"SC_OWNER=",
			"ENTRY_HOST_HOME="+host,
			"ENTRY_DEV_HOME=/home/devuser",
			"SC_ENTRIES="+catalog.RenderSharedVolumesTable(),
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("syncEntryScript(%s/%s) failed: %v\n%s", volID, entryID, err, out)
		}
	}

	runSync("claude-code", "claude", ".claude")
	runSync("antigravity-cli", "antigravity-config", ".config/antigravity")

	if got, err := os.Readlink(filepath.Join(vol, "claude", "rel-same-vol")); err != nil || got != "../.claude.json" {
		t.Errorf("top-level same-volume relative link = %q (err=%v), want ../.claude.json", got, err)
	}
	if got, err := os.Readlink(filepath.Join(vol, "claude", "skills", "cross-skill")); err != nil || got != "/home/devuser/.agents/skills/cross-skill" {
		t.Errorf("cross-volume link = %q (err=%v), want /home/devuser/.agents/skills/cross-skill", got, err)
	}
	if got, err := os.Readlink(filepath.Join(vol, "claude", "abs-same-vol")); err != nil || got != "/home/devuser/.claude/extra/file.txt" {
		t.Errorf("abs same-volume link = %q (err=%v), want /home/devuser/.claude/extra/file.txt", got, err)
	}
	if info, err := os.Lstat(filepath.Join(vol, "claude", "non-shared")); err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Errorf("non-shared link must be replaced with real file (info=%v, err=%v)", info, err)
	}
	if got, err := os.Readlink(filepath.Join(vol, "claude", "dangling")); err != nil || got != "/nonexistent/target" {
		t.Errorf("dangling link = %q (err=%v), want /nonexistent/target", got, err)
	}
	if got, err := os.Readlink(filepath.Join(vol, "antigravity-config", "sub", "nested-rel")); err != nil || got != "/home/devuser/.gemini/antigravity-cli/skills" {
		t.Errorf("nested-target same-volume relative link = %q (err=%v), want /home/devuser/.gemini/antigravity-cli/skills", got, err)
	}
}

const composeWithSharedVolumes = `services:
  devcontainer:
    volumes:
      - devcontainer-vol-java:/mnt/shared/java
volumes:
  devcontainer-vol-java:
    external: true
  project-data: {}
`

func writeComposeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "docker-compose.yml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLifecycleUpCreatesMissingSharedVolumesBeforeCompose(t *testing.T) {
	runner := &perCmdRunner{replies: map[string]cmdReply{
		"volume inspect devcontainer-vol-java": {status: 1},
	}}
	defer useFakeDocker(runner)()

	composeFile := writeComposeFile(t, composeWithSharedVolumes)
	if err := (LifecycleService{Report: nopReporter{}}).Up(composeFile, "demo", false); err != nil {
		t.Fatalf("Up: %v", err)
	}

	createIdx, upIdx := -1, -1
	for i, call := range runner.calls {
		joined := strings.Join(call, " ")
		switch {
		case strings.Contains(joined, "volume create") && strings.Contains(joined, "devcontainer-vol-java"):
			createIdx = i
		case strings.Contains(joined, "compose") && strings.Contains(joined, "up"):
			upIdx = i
		}
	}
	if createIdx < 0 || upIdx < 0 || createIdx > upIdx {
		t.Fatalf("want volume create before compose up, got calls %v", runner.calls)
	}
}

func TestSshComposeUpCreatesMissingSharedVolumes(t *testing.T) {
	runner := &perCmdRunner{replies: map[string]cmdReply{
		"volume inspect devcontainer-vol-java": {status: 1},
	}}
	defer useFakeDocker(runner)()

	if err := (SshService{Report: nopReporter{}}).ComposeUp(writeComposeFile(t, composeWithSharedVolumes)); err != nil {
		t.Fatalf("ComposeUp: %v", err)
	}
	if runner.callContaining("create") == nil {
		t.Fatalf("expected docker volume create before compose up, got %v", runner.calls)
	}
}

func TestEnsureComposeSharedVolumesFailureNamesRecoveryCommand(t *testing.T) {
	runner := &perCmdRunner{replies: map[string]cmdReply{
		"volume inspect": {status: 1},
		"volume create":  {status: 1, stderr: "permission denied"},
	}}
	defer useFakeDocker(runner)()

	err := EnsureComposeSharedVolumes(writeComposeFile(t, composeWithSharedVolumes))
	if err == nil || !strings.Contains(err.Error(), "devcontainer-cli config volume create java") {
		t.Fatalf("want error naming 'devcontainer-cli config volume create java', got %v", err)
	}
}

func TestEnsureComposeSharedVolumesIgnoresProjectVolumes(t *testing.T) {
	runner := &perCmdRunner{}
	defer useFakeDocker(runner)()

	compose := "services: {}\nvolumes:\n  project-data: {}\n"
	if err := EnsureComposeSharedVolumes(writeComposeFile(t, compose)); err != nil {
		t.Fatalf("EnsureComposeSharedVolumes: %v", err)
	}
	if runner.callContaining("create") != nil {
		t.Fatalf("no shared volume declared, want no volume create, got %v", runner.calls)
	}
}

func writeTestZip(t *testing.T, entries func(zw *zip.Writer)) string {
	t.Helper()
	zipPath := filepath.Join(t.TempDir(), "in.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	entries(zw)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return zipPath
}

func addZipEntry(t *testing.T, zw *zip.Writer, name string, mode os.FileMode, body string) {
	t.Helper()
	hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
	hdr.SetMode(mode)
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
}

func TestExtractZipToDir_RejectsSymlinkAsVolumeEntry(t *testing.T) {
	zipPath := writeTestZip(t, func(zw *zip.Writer) {
		addZipEntry(t, zw, "java/m2", os.ModeSymlink|0o777, "/etc")
	})
	if err := extractZipToDir(zipPath, evalTempDir(t)); err == nil {
		t.Fatal("a symlink standing for a whole volume entry must be refused")
	}
}

func TestExtractZipToDir_KeepsNestedSymlinks(t *testing.T) {
	dest := evalTempDir(t)
	zipPath := writeTestZip(t, func(zw *zip.Writer) {
		addZipEntry(t, zw, "claude-code/claude/settings.json", 0o644, "{}")
		addZipEntry(t, zw, "claude-code/claude/current", os.ModeSymlink|0o777, "settings.json")
	})
	if err := extractZipToDir(zipPath, dest); err != nil {
		t.Fatalf("extractZipToDir: %v", err)
	}
	if target, err := os.Readlink(filepath.Join(dest, "claude-code", "claude", "current")); err != nil || target != "settings.json" {
		t.Fatalf("nested symlink not restored: target=%q err=%v", target, err)
	}
}

func TestExtractZipToDir_RejectsOversizedArchive(t *testing.T) {
	defer func(prev uint64) { maxRestoreBytes = prev }(maxRestoreBytes)
	maxRestoreBytes = 4
	zipPath := writeTestZip(t, func(zw *zip.Writer) {
		addZipEntry(t, zw, "claude-code/claude/big", 0o644, "more than four bytes")
	})
	if err := extractZipToDir(zipPath, evalTempDir(t)); err == nil {
		t.Fatal("an archive declaring more than maxRestoreBytes must be refused")
	}
}

func TestExtractZipToDir_DropsSpecialModeBits(t *testing.T) {
	dest := evalTempDir(t)
	zipPath := writeTestZip(t, func(zw *zip.Writer) {
		addZipEntry(t, zw, "rust/cargo/bin/tool", os.ModeSetuid|0o755, "x")
	})
	if err := extractZipToDir(zipPath, dest); err != nil {
		t.Fatalf("extractZipToDir: %v", err)
	}
	info, err := os.Stat(filepath.Join(dest, "rust", "cargo", "bin", "tool"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSetuid != 0 {
		t.Fatalf("setuid bit must not survive extraction, got %v", info.Mode())
	}
}

func TestWriteZipFromDir_RefusesExistingFile(t *testing.T) {
	stageDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(stageDir, "java", "m2"), 0o755); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "backup.zip")
	if err := os.WriteFile(dest, []byte("previous backup"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeZipFromDir(stageDir, dest, []string{"java"}); err == nil {
		t.Fatal("writeZipFromDir must not overwrite an existing file")
	}
	if data, _ := os.ReadFile(dest); string(data) != "previous backup" {
		t.Fatalf("existing backup was modified: %q", data)
	}

	svc := SharedVolumeService{Report: nopReporter{}}
	javaSpec, _ := catalog.SharedVolumeByID("java")
	if _, err := svc.BackupToZip([]types.SharedVolumeSpec{javaSpec}, dest); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("BackupToZip must refuse an existing output before staging, got %v", err)
	}
}

// alias.sh is rendered from 'config alias' (the source of truth), so every
// sync must publish it, replacing what the volume held.
func TestWriteFileEntryScriptAlwaysReplacesAliases(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}
	vol := t.TempDir()
	dst := filepath.Join(vol, types.SharedVolumeAliasEntryID)
	if err := os.WriteFile(dst, []byte("alias old=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", strings.ReplaceAll(writeFileEntryScript, "/vol", vol))
	cmd.Env = append(os.Environ(), "ENTRY_ID="+types.SharedVolumeAliasEntryID, "ENTRY_CONTENT=alias new=1\n", "SC_OWNER=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("script: %v\n%s", err, out)
	}
	if data, _ := os.ReadFile(dst); string(data) != "alias new=1\n" {
		t.Fatalf("aliases not replaced: %q", data)
	}
}
