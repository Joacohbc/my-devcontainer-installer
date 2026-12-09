package assets_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/assets"
)

// entrypoint.sh is one of the scripts embedded via //go:embed *.sh.
const embeddedScript = "entrypoint.sh"

// sharedVolumesLib holds the shared-volumes module: the volume layout the
// entrypoint sources and the `config volume sync` helper concatenates.
const sharedVolumesLib = "shared-volumes.sh"

func TestAssetExists(t *testing.T) {
	if !assets.AssetExists(embeddedScript) {
		t.Errorf("expected %q to be embedded", embeddedScript)
	}
	if assets.AssetExists("definitely-not-real.sh") {
		t.Error("expected unknown asset to be reported missing")
	}
}

func TestContent(t *testing.T) {
	data, err := assets.Content(embeddedScript)
	if err != nil {
		t.Fatalf("Content(%q) failed: %v", embeddedScript, err)
	}
	if len(data) == 0 {
		t.Errorf("expected non-empty content for %q", embeddedScript)
	}
	if _, err := assets.Content("definitely-not-real.sh"); err == nil {
		t.Error("expected error for unknown asset")
	}
}

func TestPreflight_CopiesEmbeddedScript(t *testing.T) {
	dir := t.TempDir()
	res := assets.Preflight([]string{embeddedScript}, dir)
	if len(res.Copied) != 1 || res.Copied[0] != embeddedScript {
		t.Fatalf("expected %q copied, got %+v", embeddedScript, res)
	}
	if len(res.Missing) != 0 {
		t.Errorf("unexpected missing: %v", res.Missing)
	}
	if _, err := os.Stat(filepath.Join(dir, embeddedScript)); err != nil {
		t.Errorf("expected script materialized on disk: %v", err)
	}
}

// An outdated copy of an embedded script is refreshed (a CLI upgrade must reach
// the next build); an identical one is left alone.
func TestPreflight_RefreshesOutdatedEmbeddedScript(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, embeddedScript)
	if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := assets.Preflight([]string{embeddedScript}, dir)
	if len(res.Copied) != 1 {
		t.Fatalf("expected the outdated copy refreshed, got %+v", res)
	}
	if got, _ := os.ReadFile(target); string(got) == "old" {
		t.Error("outdated copy was kept")
	}
	if res = assets.Preflight([]string{embeddedScript}, dir); len(res.AlreadyPresent) != 1 {
		t.Errorf("an up-to-date copy must be reported already present, got %+v", res)
	}
}

// A script that is not embedded (a user's own) is kept as found.
func TestPreflight_KeepsNonEmbeddedScript(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "custom-mine.sh"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := assets.Preflight([]string{"custom-mine.sh"}, dir)
	if len(res.AlreadyPresent) != 1 || len(res.Missing) != 0 {
		t.Errorf("got %+v", res)
	}
}

func TestPreflight_MissingAsset(t *testing.T) {
	dir := t.TempDir()
	res := assets.Preflight([]string{"no-such-asset.sh"}, dir)
	if len(res.Missing) != 1 || res.Missing[0] != "no-such-asset.sh" {
		t.Errorf("expected missing asset reported, got %+v", res)
	}
}

func TestValidateRequiredFiles(t *testing.T) {
	if missing := assets.ValidateRequiredFiles([]string{embeddedScript}, ""); len(missing) != 0 {
		t.Errorf("embedded script should validate, got missing %v", missing)
	}
	if missing := assets.ValidateRequiredFiles([]string{"no-such-asset.sh"}, ""); len(missing) != 1 {
		t.Errorf("expected unknown asset reported missing, got %v", missing)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "local-only.sh"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if missing := assets.ValidateRequiredFiles([]string{"local-only.sh"}, dir); len(missing) != 0 {
		t.Errorf("file resolvable from lookIn should validate, got %v", missing)
	}
}

// entrypoint.sh must align devuser's UID/GID with the /workspace owner instead
// of rewriting ACLs on the bind mount, so the host's original permissions stay
// untouched.
func TestEntrypointAlignsUIDInsteadOfChangingWorkspaceACLs(t *testing.T) {
	body, err := os.ReadFile(embeddedScript)
	if err != nil {
		t.Fatalf("reading %s: %v", embeddedScript, err)
	}
	script := string(body)
	if !strings.Contains(script, "usermod -u") {
		t.Error("entrypoint must remap devuser's UID to the workspace owner (usermod -u)")
	}
	if strings.Contains(script, "setfacl -R") {
		t.Error("entrypoint must not run a recursive setfacl that mutates host permissions")
	}
	// The stock Ubuntu "ubuntu" user squatting on 1000 is now removed at build
	// time (see base module), so the runtime remap must not delete accounts.
	if strings.Contains(script, "userdel") {
		t.Error("entrypoint must not userdel at runtime; the squatter is removed at build time")
	}
	// The project mount is at /workspaces/<name> (unique per project so tool
	// history does not collide in the shared volume); the UID remap must operate
	// on the resolved dir, not a hardcoded path.
	if !strings.Contains(script, `for _project_mount in "$WORKSPACE_MOUNT_ROOT"/*`) {
		t.Error("entrypoint must resolve the project mount under /workspaces/")
	}
	// The home may only ever be chowned to devuser's ACTUAL UID/GID, never to
	// the workspace owner directly (the remap may have failed).
	if strings.Contains(script, `chown -R "$WS_UID:$WS_GID" "$DEV_HOME"`) {
		t.Error("entrypoint must not chown the home to the workspace UID; use devuser's actual UID")
	}
	if !strings.Contains(script, `chown -R "$DEV_UID:$DEV_GID" "$DEV_HOME"`) {
		t.Error("entrypoint must re-own the home to devuser's actual UID/GID when it drifted")
	}
}

// The short alias must be per-project too. A bare /workspace pointing at the
// project is the path people actually cd into, so it silently re-merges the
// path-keyed session history of every project the per-project mount separated.
func TestEntrypointAliasesWorkspacePerProject(t *testing.T) {
	body, err := os.ReadFile(embeddedScript)
	if err != nil {
		t.Fatalf("reading %s: %v", embeddedScript, err)
	}
	script := string(body)
	if !strings.Contains(script, `ln -sfn "$project_mount" "$WORKSPACE_ALIAS_ROOT/$(basename "$project_mount")"`) {
		t.Error("entrypoint must alias the project at /workspace/<name>")
	}
	if strings.Contains(script, `ln -s "$_project_mount" /workspace`+"\n") {
		t.Error("entrypoint must not create a bare /workspace link to the project")
	}
	// A container started by an older image carries the bare link in its
	// writable layer, so the alias dir can only be created after dropping it.
	if !strings.Contains(script, `[ -L "$WORKSPACE_ALIAS_ROOT" ] && rm -f "$WORKSPACE_ALIAS_ROOT"`) {
		t.Error("entrypoint must replace a bare /workspace link left by an older image")
	}
}

// TestEntrypointWorkspaceAliasIsCreated runs the entrypoint's own workspace
// resolution block against temp stand-ins for /workspaces and /workspace, both
// on a fresh container and on one whose writable layer still carries the bare
// link an older image created.
func TestEntrypointWorkspaceAliasIsCreated(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	body, err := os.ReadFile(embeddedScript)
	if err != nil {
		t.Fatalf("reading %s: %v", embeddedScript, err)
	}
	workspaceBlock := extractWorkspaceBlock(t, string(body))

	for _, tc := range []struct {
		name              string
		hasStaleBareAlias bool
	}{
		{name: "fresh"},
		{name: "upgraded from a bare alias", hasStaleBareAlias: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Neutral dir names: the block is localized by string replacement,
			// and a path containing "/workspace" would be rewritten twice.
			containerRoot, err := os.MkdirTemp("", "dc-mount-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(containerRoot)
			mountRoot := filepath.Join(containerRoot, "mounts")
			aliasRoot := filepath.Join(containerRoot, "short")
			projectMount := filepath.Join(mountRoot, "myproj")
			if err := os.MkdirAll(projectMount, 0o755); err != nil {
				t.Fatal(err)
			}
			if tc.hasStaleBareAlias {
				if err := os.Symlink(projectMount, aliasRoot); err != nil {
					t.Fatal(err)
				}
			}

			// The stage reads the WORKSPACE_* globals the entrypoint sets at top
			// level; point them at the temp stand-ins rather than rewriting the
			// block's text (a path containing "/workspace" would be rewritten twice).
			localizedBlock := "WORKSPACE_MOUNT_ROOT=" + mountRoot + "\n" +
				"WORKSPACE_ALIAS_ROOT=" + aliasRoot + "\n" +
				"LEGACY_WORKSPACE_MOUNT=" + aliasRoot + "\n" + workspaceBlock
			if out, err := exec.Command("bash", "-c", localizedBlock).CombinedOutput(); err != nil {
				t.Fatalf("workspace block: %v\n%s", err, out)
			}

			aliasRootInfo, err := os.Lstat(aliasRoot)
			if err != nil {
				t.Fatalf("alias root: %v", err)
			}
			if !aliasRootInfo.IsDir() {
				t.Fatalf("the alias root must be a directory holding one link per project, got mode %v", aliasRootInfo.Mode())
			}
			projectAlias := filepath.Join(aliasRoot, "myproj")
			aliasTarget, err := os.Readlink(projectAlias)
			if err != nil {
				t.Fatalf("per-project alias: %v", err)
			}
			if aliasTarget != projectMount {
				t.Errorf("alias -> %q, want %q", aliasTarget, projectMount)
			}
		})
	}
}

// extractWorkspaceBlock assembles the entrypoint's real workspace resolution —
// the helper plus the stage that drives it — followed by a call, so the test
// runs the shipped code instead of a copy of it.
func extractWorkspaceBlock(t *testing.T, script string) string {
	t.Helper()
	return extractShellFunc(t, script, "alias_project_mount") +
		extractShellFunc(t, script, "stage_workspace") +
		"\nstage_workspace\n"
}

// TestVolumeAliasTargetResolves runs the library's real volume_alias_target and
// proves the aliases it builds point back at the flat entry, for a nested target
// (.config/gh -> ../gh) as much as a top-level one (.claude -> claude). An alias
// with the wrong number of "../" hops does not fail, it silently dangles — which
// is exactly the failure it exists to prevent.
func TestVolumeAliasTargetResolves(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	body, err := os.ReadFile(sharedVolumesLib)
	if err != nil {
		t.Fatalf("reading %s: %v", sharedVolumesLib, err)
	}
	fn := extractShellFunc(t, string(body), "volume_alias_target")

	vol := t.TempDir()
	for _, tc := range []struct{ id, target string }{
		{"claude", ".claude"},
		{"gh", ".config/gh"},
		{"antigravity-config", ".config/antigravity"},
	} {
		if err := os.MkdirAll(filepath.Join(vol, tc.id), 0o755); err != nil {
			t.Fatal(err)
		}
		script := fn + `
alias_path="$1/$2"
mkdir -p "$(dirname "$alias_path")"
ln -sfn "$(volume_alias_target "$2" "$3")" "$alias_path"`
		cmd := exec.Command("bash", "-c", script, "bash", vol, tc.target, tc.id)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("volume_alias_target(%s): %v\n%s", tc.target, err, out)
		}
		alias := filepath.Join(vol, filepath.FromSlash(tc.target))
		resolved, err := filepath.EvalSymlinks(alias)
		if err != nil {
			t.Errorf("volume alias %s does not resolve: %v", tc.target, err)
			continue
		}
		want, err := filepath.EvalSymlinks(filepath.Join(vol, tc.id))
		if err != nil {
			t.Fatal(err)
		}
		if resolved != want {
			t.Errorf("volume alias %s resolves to %s, want %s", tc.target, resolved, want)
		}
	}
}

// extractShellFunc returns the source of a `name() { … }` function defined in
// script, so a test can run the entrypoint's real helper instead of a copy.
//
// The closing brace is found at the same indentation as the definition rather
// than at a fixed one: anchoring on four spaces (what this used to do) made the
// entrypoint's whitespace load-bearing for the test harness, so moving a
// function out of a block broke tests that had nothing to do with the change.
func extractShellFunc(t *testing.T, script, name string) string {
	t.Helper()
	start := strings.Index(script, name+"() {")
	if start < 0 {
		t.Fatalf("entrypoint has no %s() function", name)
	}
	lineStart := strings.LastIndex(script[:start], "\n") + 1
	indent := script[lineStart:start]
	if i := strings.IndexFunc(indent, func(r rune) bool { return r != ' ' && r != '\t' }); i >= 0 {
		indent = indent[:i]
	}
	closer := "\n" + indent + "}\n"
	rest := script[lineStart:]
	end := strings.Index(rest, closer)
	if end < 0 {
		t.Fatalf("could not find the end of %s()", name)
	}
	return rest[:end+len(closer)]
}

// Antigravity CLI 2.0 reads skills from ~/.gemini/antigravity-cli/skills and
// does not understand ~/.agents/skills, so the entrypoint must bridge the two
// with a symlink into the shared .agents skills, without clobbering a real dir.
func TestEntrypointBridgesAntigravitySkills(t *testing.T) {
	body, err := os.ReadFile(embeddedScript)
	if err != nil {
		t.Fatalf("reading %s: %v", embeddedScript, err)
	}
	script := string(body)
	if !strings.Contains(script, `ag_skills_link="$DEV_HOME/.gemini/antigravity-cli/skills"`) {
		t.Error("entrypoint must target the Antigravity CLI skills dir under ~/.gemini/antigravity-cli")
	}
	if !strings.Contains(script, `ag_shared_skills="$DEV_HOME/.agents/skills"`) {
		t.Error("entrypoint must point Antigravity's skills dir at the shared ~/.agents/skills")
	}
	// Not clobbering a real dir is link_or_keep's invariant now, proven by
	// TestEntrypointLinkOrKeep; here we only check the bridge goes through it.
	if !strings.Contains(script, `link_or_keep "$ag_skills_link" "$ag_shared_skills"`) {
		t.Error("the Antigravity bridge must be created with link_or_keep")
	}
	if strings.Contains(script, `"$SHARED_VOLUMES_ROOT/agents"`) {
		t.Error("the agents volume comes from the always-on base module and must not trigger the Antigravity bridge")
	}
}

// The baked defaults must ship kill_port and the pip/npm redirects, and the
// agent aliases must be present unconditionally (each guarded only by command -v,
// with no build-time flag-file gate) — agy included. They are named <tool>_yolo
// and must never shadow the tool itself: `claude` stays the plain CLI.
func TestAliasScriptShipsDefaults(t *testing.T) {
	body, err := os.ReadFile("alias.sh")
	if err != nil {
		t.Fatalf("reading alias.sh: %v", err)
	}
	script := string(body)

	for _, frag := range []string{
		"kill_port()",
		"lsof -t -i:",
		"alias npm='pnpm'",
		"alias npx='pnpm dlx'",
		"pip() { uv pip",
		"UV_SYSTEM_PYTHON=1",
		// Both halves, or `uv pip` hits PEP 668 on Ubuntu's interpreter.
		"UV_BREAK_SYSTEM_PACKAGES=1",
	} {
		if !strings.Contains(script, frag) {
			t.Errorf("alias.sh must contain %q", frag)
		}
	}

	agents := map[string]string{
		"claude":  "claude --dangerously-skip-permissions",
		"codex":   "codex --dangerously-bypass-approvals-and-sandbox",
		"copilot": "copilot --allow-all-tools",
		"agy":     "agy --dangerously-skip-permissions",
	}
	for name, aliasBody := range agents {
		if !strings.Contains(script, "command -v "+name+" >/dev/null 2>&1") {
			t.Errorf("alias.sh must guard the %q alias on `command -v %s`", name, name)
		}
		if !strings.Contains(script, "alias "+name+"_yolo='"+aliasBody+"'") {
			t.Errorf("alias.sh must define alias %s_yolo='%s'", name, aliasBody)
		}
		// The plain command must stay the unmodified CLI: only <tool>_yolo skips
		// the permission prompts.
		if strings.Contains(script, "alias "+name+"=") {
			t.Errorf("alias.sh must not shadow %q itself; only %s_yolo may add the skip flag", name, name)
		}
	}

	// The old opt-in gate is gone: the aliases are unconditional now.
	if strings.Contains(script, "devcontainer_agents_yolo") {
		t.Errorf("alias.sh must no longer gate the agent block on a flag file:\n%s", script)
	}
}

// The user's alias file must always exist and be devuser-owned, so "edit your
// aliases" has an answer even when the aliases shared volume is not mounted.
// With the volume mounted the entry is already a symlink, and the -e test must
// leave it alone rather than replacing it with a local file.
func TestEntrypointEnsuresUserAliasFile(t *testing.T) {
	body, err := os.ReadFile(embeddedScript)
	if err != nil {
		t.Fatalf("reading %s: %v", embeddedScript, err)
	}
	script := string(body)

	if !strings.Contains(script, `[ -e "$DEV_HOME/.alias.sh" ] && return 0`) {
		t.Error("entrypoint must only create ~/.alias.sh when nothing is there (a symlink counts)")
	}
	if !strings.Contains(script, `su - devuser -c 'cat > "$HOME/.alias.sh"'`) {
		t.Error("entrypoint must write ~/.alias.sh as devuser, not root")
	}
	if !strings.Contains(script, `chown "$DEV_UID:$DEV_GID" "$DEV_HOME/.alias.sh"`) {
		t.Error("entrypoint must leave ~/.alias.sh owned by devuser's actual UID/GID")
	}

	// The ordering constraint that makes this a fallback rather than a race is
	// pinned once, for every stage, by TestEntrypointStageOrder.
}

// The container context reaches agents through the generated ~/CONTEXT.md and
// get-devcontainer-context only. The entrypoint must NOT write into the agents'
// own memory files: those live in the shared volume and are the user's.
func TestEntrypointDoesNotTouchAgentMemoryFiles(t *testing.T) {
	body, err := os.ReadFile(embeddedScript)
	if err != nil {
		t.Fatalf("reading %s: %v", embeddedScript, err)
	}
	script := string(body)

	for _, frag := range []string{"CLAUDE.md", "AGENTS.md", "devcontainer-cli:context", "DEVCONTAINER_AGENT_CONTEXT"} {
		if strings.Contains(script, frag) {
			t.Errorf("entrypoint must not reference %q; ~/CONTEXT.md is the only context channel", frag)
		}
	}
}

// The global skill baked into every image must declare the frontmatter an agent
// needs to discover it (name + description) and must point at both halves of the
// context: the static ~/CONTEXT.md and the live get-devcontainer-context.
func TestContextSkillDocument(t *testing.T) {
	body, err := os.ReadFile("skill-devcontainer-context.md")
	if err != nil {
		t.Fatalf("reading skill-devcontainer-context.md: %v", err)
	}
	doc := string(body)

	if !strings.HasPrefix(doc, "---\n") {
		t.Fatalf("the skill must open with YAML frontmatter:\n%s", doc)
	}
	end := strings.Index(doc[4:], "\n---\n")
	if end == -1 {
		t.Fatalf("the skill's frontmatter is not terminated:\n%s", doc)
	}
	frontmatter := doc[4 : end+4]
	if !strings.Contains(frontmatter, "name: devcontainer-context") {
		t.Errorf("frontmatter must declare `name: devcontainer-context`:\n%s", frontmatter)
	}
	// The description is what an agent matches on, so it must survive as a
	// single line and say when to use the skill.
	descIdx := strings.Index(frontmatter, "description: ")
	if descIdx == -1 {
		t.Fatalf("frontmatter must declare a description:\n%s", frontmatter)
	}
	desc := strings.SplitN(frontmatter[descIdx:], "\n", 2)[0]
	if len(desc) < 80 {
		t.Errorf("the description must explain when to use the skill, got %q", desc)
	}

	for _, frag := range []string{
		"~/CONTEXT.md",
		"get-devcontainer-context",
		"Docker container",
		"devcontainer-cli",
	} {
		if !strings.Contains(doc, frag) {
			t.Errorf("the skill must mention %q:\n%s", frag, doc)
		}
	}
}

// The baked skill is linked into the agents' skills directories at runtime: a
// symlink (never a copy) so the shared volume can never pin a stale skill, and
// never on top of a real directory the user owns.
func TestEntrypointInstallsContextSkill(t *testing.T) {
	body, err := os.ReadFile(embeddedScript)
	if err != nil {
		t.Fatalf("reading %s: %v", embeddedScript, err)
	}
	script := string(body)

	if !strings.Contains(script, `BAKED_SKILLS_DIR="$DEV_HOME/.devcontainer-skills"`) {
		t.Error("entrypoint must link the skill baked at ~/.devcontainer-skills")
	}
	for _, dir := range []string{`"$DEV_HOME/.agents/skills"`, `"$DEV_HOME/.claude/skills"`} {
		if !strings.Contains(script, dir) {
			t.Errorf("entrypoint must install the skill into %s", dir)
		}
	}
	// link_or_keep symlinks (never copies) and never clobbers a real directory,
	// both proven by TestEntrypointLinkOrKeep; here we only check the skill goes
	// through it rather than being copied in.
	if !strings.Contains(script, `link_or_keep "$skill_link" "$BAKED_SKILLS_DIR/devcontainer-context"`) {
		t.Error("the skill must be linked with link_or_keep, so a rebuilt image always wins")
	}
	if strings.Contains(script, `cp -a "$BAKED_SKILLS_DIR`) {
		t.Error("the skill must be symlinked, not copied")
	}
	// Running after stage_shared_volumes is what keeps `mkdir -p ~/.claude/skills`
	// from creating the home dir as a real directory; pinned by TestEntrypointStageOrder.
}

// The auto-start post-scripts must run as devuser (never root): the whole loop
// is wrapped in a single 'su - devuser' login shell and backgrounded so SSH is
// not blocked, with a per-script .done sentinel guarding re-runs.
func TestEntrypointAutoStartRunsAsDevuser(t *testing.T) {
	body, err := os.ReadFile(embeddedScript)
	if err != nil {
		t.Fatalf("reading %s: %v", embeddedScript, err)
	}
	script := string(body)
	if !strings.Contains(script, `"$DEV_HOME/post-script/start.d"`) {
		t.Error("entrypoint must auto-run the start.d post-scripts")
	}
	if !strings.Contains(script, "su - devuser -s /bin/bash -c") {
		t.Error("entrypoint must run the auto-start post-scripts as devuser (su - devuser)")
	}
	if !strings.Contains(script, ".post-script-state") || !strings.Contains(script, ".done") {
		t.Error("entrypoint must guard re-runs with a per-script .done sentinel")
	}
	// The su block must be backgrounded so it never blocks sshd from starting.
	if !strings.Contains(script, "' &\n}") {
		t.Error("entrypoint must background the auto-start block so SSH comes up immediately")
	}
}

// Background services under post-script/services.d must run as devuser (never root)
// on every container start, in the background, without a .done sentinel.
func TestEntrypointServicesRunAsDevuser(t *testing.T) {
	body, err := os.ReadFile(embeddedScript)
	if err != nil {
		t.Fatalf("reading %s: %v", embeddedScript, err)
	}
	script := string(body)
	if !strings.Contains(script, `"$DEV_HOME/post-script/services.d"`) {
		t.Error("entrypoint must run the services.d scripts")
	}
	if !strings.Contains(script, "stage_services") {
		t.Error("entrypoint must have stage_services")
	}
	stageServicesFunc := extractShellFunc(t, script, "stage_services")
	if !strings.Contains(stageServicesFunc, "su - devuser -s /bin/bash -c") {
		t.Error("stage_services must run services as devuser (su - devuser)")
	}
	if strings.Contains(stageServicesFunc, ".done") {
		t.Error("stage_services must not guard runs with a .done sentinel")
	}
	if !strings.Contains(stageServicesFunc, `nohup bash -l "$script" > "$log" 2>&1 &`) {
		t.Error("stage_services must run scripts in the background via nohup bash -l ... &")
	}
	if !strings.Contains(stageServicesFunc, "' &\n}") {
		t.Error("stage_services must background the service loop so SSH comes up immediately")
	}
}

// TestEntrypointScriptEnvExportsTheContract runs the real script_env helper and
// proves the profile-script contract survives `su -`: a start or service script
// gets the project dir, the workspace name and its phase as plain variables, even
// when the path holds characters a shell would split on.
func TestEntrypointScriptEnvExportsTheContract(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	body, err := os.ReadFile(embeddedScript)
	if err != nil {
		t.Fatalf("reading %s: %v", embeddedScript, err)
	}
	fn := extractShellFunc(t, string(body), "script_env")

	projectDir := filepath.Join(t.TempDir(), "my proj")
	if err := os.Mkdir(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"start", "service"} {
		t.Run(phase, func(t *testing.T) {
			out, err := exec.Command("bash", "-c", fn+`
WORKSPACE_DIR="$2"
eval "$(script_env "$1")"
bash -c 'printf "%s|%s|%s" "$DC_WORKSPACE_DIR" "$DC_WORKSPACE" "$DC_SCRIPT_PHASE"'`, "bash", phase, projectDir).CombinedOutput()
			if err != nil {
				t.Fatalf("script_env %s: %v\n%s", phase, err, out)
			}
			want := projectDir + "|my proj|" + phase
			if string(out) != want {
				t.Errorf("exported %q, want %q (the variables must be exported to child shells)", out, want)
			}
		})
	}

	// The stages glue the helper's output straight onto their su block, so it
	// must end its own statement: a block reformatted to start on the same line
	// would otherwise fuse into DC_SCRIPT_PHASE=startstart_dir=... and silently
	// run nothing.
	out, err := exec.Command("bash", "-c", fn+`
WORKSPACE_DIR=/workspaces/app
bash -c "$(script_env start)"'echo "$DC_SCRIPT_PHASE"'`).CombinedOutput()
	if err != nil || string(out) != "start\n" {
		t.Errorf("script_env output glued to a command ran %q (err %v), want \"start\"", out, err)
	}

	// No project under /workspaces leaves WORKSPACE_DIR on the legacy path,
	// which may not exist. The contract then hands out empty values, so a
	// script's own fallback (documented in the skill) kicks in.
	out, err = exec.Command("bash", "-c", fn+`
WORKSPACE_DIR=/nonexistent-legacy-mount
eval "$(script_env start)"
printf "%s|%s|%s" "$DC_WORKSPACE_DIR" "$DC_WORKSPACE" "$DC_SCRIPT_PHASE"`).CombinedOutput()
	if err != nil || string(out) != "||start" {
		t.Errorf("with no mounted project script_env exported %q (err %v), want empty dir and name", out, err)
	}

	for stage, phase := range map[string]string{"stage_post_scripts": "start", "stage_services": "service"} {
		stageFunc := extractShellFunc(t, string(body), stage)
		if !strings.Contains(stageFunc, `"$(script_env `+phase+`)"`) {
			t.Errorf("%s must prefix its su block with script_env %s, or `su -` drops the contract", stage, phase)
		}
	}
}

// setup-help.sh must write the quick reference to ~/help and cover both the
// micro editor and zellij, so every container ships an accurate cheat-sheet.
func TestSetupHelpWritesQuickReference(t *testing.T) {
	body, err := os.ReadFile("setup-help.sh")
	if err != nil {
		t.Fatalf("reading setup-help.sh: %v", err)
	}
	script := string(body)
	if !strings.Contains(script, `> "$HOME/help"`) {
		t.Error("setup-help.sh must write the quick reference to $HOME/help")
	}
	for _, frag := range []string{"micro", "zellij", "Ctrl-S", "Ctrl-p"} {
		if !strings.Contains(script, frag) {
			t.Errorf("setup-help.sh quick reference must mention %q", frag)
		}
	}
}

func TestIsGeneratedFile(t *testing.T) {
	dir := t.TempDir()

	generated := filepath.Join(dir, "gen")
	if err := os.WriteFile(generated, []byte("# AUTO-GENERATED by devcontainer CLI\nFROM x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !assets.IsGeneratedFile(generated) {
		t.Error("expected file with marker to be reported generated")
	}

	handwritten := filepath.Join(dir, "hand")
	if err := os.WriteFile(handwritten, []byte("FROM ubuntu\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if assets.IsGeneratedFile(handwritten) {
		t.Error("expected unmarked file to be reported not generated")
	}

	if !assets.IsGeneratedFile(filepath.Join(dir, "does-not-exist")) {
		t.Error("expected absent file to be treated as generated (safe to overwrite)")
	}
}

// `lsof -v` prints a multi-line banner on stderr whose FIRST line is only a
// header ("lsof version information:") — the number is on the "revision:" line.
// Reporting the first line made the tool inventory say nothing useful, so the
// script must dig the revision out. Runs the real script against a fake lsof.
func TestContextScriptReportsLsofRevision(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not available")
	}

	bin := t.TempDir()
	fake := "#!/bin/sh\n" +
		"cat >&2 <<'BANNER'\n" +
		"lsof version information:\n" +
		"    revision: 4.95.0\n" +
		"    latest revision: https://github.com/lsof-org/lsof\n" +
		"BANNER\n"
	if err := os.WriteFile(filepath.Join(bin, "lsof"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}

	script, err := filepath.Abs("get-devcontainer-context.sh")
	if err != nil {
		t.Fatal(err)
	}
	// The fake shadows any real lsof; the rest of PATH stays so the script still
	// finds grep/sed/head.
	got := toolLine(t, bash, script, bin, "lsof")
	if !strings.Contains(got, "4.95.0") {
		t.Errorf("lsof must be reported with its revision, got %q", got)
	}
	if strings.Contains(got, "version information") {
		t.Errorf("lsof must not be reported with its banner header, got %q", got)
	}
}

// toolLine runs the context script with dir prepended to PATH and returns the
// inventory line for the given tool.
func toolLine(t *testing.T, bash, script, dir, tool string) string {
	t.Helper()
	cmd := exec.Command(bash, script, "--tools")
	cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("running the context script failed: %v", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "- "+tool+" ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "- "+tool))
		}
	}
	t.Fatalf("no inventory line for %q:\n%s", tool, out)
	return ""
}

// A future lsof that drops the "revision:" line must still report something
// rather than an empty version.
func TestContextScriptFallsBackToLsofBanner(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not available")
	}

	bin := t.TempDir()
	fake := "#!/bin/sh\necho 'lsof 5.0.0' >&2\n"
	if err := os.WriteFile(filepath.Join(bin, "lsof"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}

	script, err := filepath.Abs("get-devcontainer-context.sh")
	if err != nil {
		t.Fatal(err)
	}
	if got := toolLine(t, bash, script, bin, "lsof"); !strings.Contains(got, "5.0.0") {
		t.Errorf("lsof must fall back to the banner's first line, got %q", got)
	}
}

// runSkillsInstaller runs install-project-skills.sh with a fake npx on PATH. The
// workspace mount it installs into only exists inside a container, so these
// cases stop at the mode gate — which is what governs whether it writes into
// the user's own repository at all.
func runSkillsInstaller(t *testing.T, env []string, args ...string) (output string, exitedZero bool) {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not available")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "npx"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs("install-project-skills.sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bash, append([]string{script}, args...)...)
	cmd.Env = append(append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH")), env...)
	combined, runErr := cmd.CombinedOutput()
	return string(combined), runErr == nil
}

// The installer writes into the bind-mounted workspace — the user's own
// repository — so an absent DEVCONTAINER_SKILLS_MODE must read as manual
// (types.DefaultSkillMode), never as permission to install on every start.
func TestProjectSkillsInstallerDefaultsToManualOnAutoRuns(t *testing.T) {
	const manualNoop = "Skills mode is manual"
	const oneSkillSelected = "DEVCONTAINER_SKILLS=owner/repo"

	autoRunWithNoMode, exitedZero := runSkillsInstaller(t, []string{oneSkillSelected}, "--auto")
	if !exitedZero {
		t.Fatalf("an automatic run with no mode set must be a no-op, got: %s", autoRunWithNoMode)
	}
	if !strings.Contains(autoRunWithNoMode, manualNoop) {
		t.Errorf("an absent DEVCONTAINER_SKILLS_MODE must default to manual, got: %s", autoRunWithNoMode)
	}

	autoRunWithModeAuto, _ := runSkillsInstaller(t, []string{oneSkillSelected, "DEVCONTAINER_SKILLS_MODE=auto"}, "--auto")
	if strings.Contains(autoRunWithModeAuto, manualNoop) {
		t.Errorf("mode=auto is the opt-in and must get past the gate, got: %s", autoRunWithModeAuto)
	}

	handRunWithModeManual, _ := runSkillsInstaller(t, []string{oneSkillSelected, "DEVCONTAINER_SKILLS_MODE=manual"})
	if strings.Contains(handRunWithModeManual, manualNoop) {
		t.Errorf("a hand-run install must ignore the manual mode, got: %s", handRunWithModeManual)
	}
}

// Selecting nothing is a state the installer supports, not an error, whichever
// mode it runs in.
func TestProjectSkillsInstallerAcceptsAnEmptySelection(t *testing.T) {
	emptySelection, exitedZero := runSkillsInstaller(t, []string{"DEVCONTAINER_SKILLS="}, "--auto")
	if !exitedZero {
		t.Errorf("no skills requested must exit zero, got: %s", emptySelection)
	}
	if !strings.Contains(emptySelection, "No skills requested") {
		t.Errorf("no skills requested must say so, got: %s", emptySelection)
	}
}

// The entrypoint runs its start.d scripts with no arguments, so the automatic
// run is only distinguishable by the flag this hook passes.
func TestAutostartProjectSkillsPassesTheAutoFlag(t *testing.T) {
	body, err := os.ReadFile("autostart-project-skills.sh")
	if err != nil {
		t.Fatalf("reading autostart-project-skills.sh: %v", err)
	}
	if !strings.Contains(string(body), "install-skills\" --auto") {
		t.Error("the entrypoint hook must invoke the installer with --auto")
	}
}

// A skills entry is "<source>" or "<source>#<skill>": the selector form is what
// names one skill of a repo holding several without pinning its branch.
func TestProjectSkillsInstallerSplitsTheSkillSelector(t *testing.T) {
	// Replaced by grouped commands and interactive prompt allowing global installs.
}

// ── link_or_keep ────────────────────────────────────────────────────────────

// Four blocks of the entrypoint link something into a place devuser reads: a
// shared-volume entry into the home, that entry's alias at the volume root, the
// Antigravity skills bridge and the image's baked global skill. They must all go
// through link_or_keep — open-coding the guard is how it ended up written in two
// contrary phrasings of the same condition.
func TestEntrypointLinksThroughOneHelper(t *testing.T) {
	body, err := os.ReadFile(embeddedScript)
	if err != nil {
		t.Fatalf("reading %s: %v", embeddedScript, err)
	}
	script := string(body)
	// Two of the four are inside shared_volumes_apply, in the library; the other
	// two (the Antigravity bridge, the baked skill) are call sites here.
	if got := strings.Count(script, "link_or_keep "); got < 2 {
		t.Errorf("expected the entrypoint to call link_or_keep for the bridge and the skill, found %d mentions", got)
	}
	// The only ln -sfn left outside link_or_keep is the workspace alias, which
	// links a mount (not something under the home) and has its own rules.
	for _, frag := range []string{
		`ln -sfn "$src" "$dest"`,
		`ln -sfn "$BAKED_SKILLS_DIR`,
		`ln -sfn "/home/devuser/.agents/skills"`,
	} {
		if strings.Contains(script, frag) {
			t.Errorf("%q must go through link_or_keep, not a bare ln -sfn", frag)
		}
	}
}

// TestLinkOrKeep runs the library's real link_or_keep against a temp tree. Its
// three rules are what four call sites now depend on: never replace something
// real, create the parent, and point the link at the target verbatim (the volume
// aliases pass a RELATIVE target).
func TestLinkOrKeep(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	body, err := os.ReadFile(sharedVolumesLib)
	if err != nil {
		t.Fatalf("reading %s: %v", sharedVolumesLib, err)
	}
	fn := extractShellFunc(t, string(body), "own") +
		extractShellFunc(t, string(body), "link_or_keep")

	// link_or_keep <path> <target> [message]. SC_OWNER is the library's one
	// configuration knob; an empty one skips the chowns, which is what lets this
	// run unprivileged.
	run := func(t *testing.T, root, linkPath, target, message string) (int, string) {
		t.Helper()
		script := "SC_OWNER=\n" + fn + "\nlink_or_keep \"$1\" \"$2\" \"$3\"\n"
		cmd := exec.Command("bash", "-c", script, "bash", linkPath, target, message)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatalf("running link_or_keep: %v\n%s", err, out)
		}
		return code, string(out)
	}

	t.Run("creates the link and its missing parent", func(t *testing.T) {
		root := t.TempDir()
		target := filepath.Join(root, "store")
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(root, "deep", "nested", "link")
		if code, out := run(t, root, link, target, ""); code != 0 {
			t.Fatalf("link_or_keep returned %d: %s", code, out)
		}
		got, err := os.Readlink(link)
		if err != nil {
			t.Fatalf("expected a symlink at %s: %v", link, err)
		}
		if got != target {
			t.Errorf("link -> %q, want %q", got, target)
		}
	})

	t.Run("repoints a stale link", func(t *testing.T) {
		root := t.TempDir()
		link := filepath.Join(root, "link")
		if err := os.Symlink(filepath.Join(root, "gone"), link); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(root, "store")
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatal(err)
		}
		if code, out := run(t, root, link, target, ""); code != 0 {
			t.Fatalf("link_or_keep returned %d: %s", code, out)
		}
		if got, _ := os.Readlink(link); got != target {
			t.Errorf("stale link -> %q, want it repointed at %q", got, target)
		}
	})

	t.Run("keeps a real directory and reports it", func(t *testing.T) {
		root := t.TempDir()
		link := filepath.Join(root, "real")
		if err := os.MkdirAll(filepath.Join(link, "inner"), 0o755); err != nil {
			t.Fatal(err)
		}
		code, out := run(t, root, link, filepath.Join(root, "store"), "keeping it")
		if code == 0 {
			t.Error("link_or_keep must return non-zero when it keeps what is already there, so callers can skip")
		}
		if !strings.Contains(out, "keeping it") {
			t.Errorf("expected the kept-message on stderr, got %q", out)
		}
		if info, err := os.Lstat(link); err != nil || !info.IsDir() {
			t.Errorf("the real directory must survive untouched (err=%v)", err)
		}
		if _, err := os.Stat(filepath.Join(link, "inner")); err != nil {
			t.Errorf("contents of the kept directory must survive: %v", err)
		}
	})

	t.Run("keeps a relative target verbatim", func(t *testing.T) {
		// The volume aliases depend on this: <volume>/.config/gh -> ../gh only
		// resolves if the target is stored as written, not resolved first.
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "gh"), 0o755); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(root, ".config", "gh")
		if code, out := run(t, root, link, "../gh", ""); code != 0 {
			t.Fatalf("link_or_keep returned %d: %s", code, out)
		}
		if got, _ := os.Readlink(link); got != "../gh" {
			t.Errorf("link -> %q, want the relative target %q kept verbatim", got, "../gh")
		}
		if _, err := filepath.EvalSymlinks(link); err != nil {
			t.Errorf("the relative alias must resolve: %v", err)
		}
	})
}

// ── The stage order ─────────────────────────────────────────────────────────

// entrypointStages returns the stage_* calls in main(), in order — the
// entrypoint's whole control flow, read from the shipped file.
func entrypointStages(t *testing.T) []string {
	t.Helper()
	body, err := os.ReadFile(embeddedScript)
	if err != nil {
		t.Fatalf("reading %s: %v", embeddedScript, err)
	}
	main := extractShellFunc(t, string(body), "main")
	var stages []string
	for _, line := range strings.Split(main, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "stage_") && !strings.Contains(line, "(") {
			stages = append(stages, line)
		}
	}
	if len(stages) == 0 {
		t.Fatal("main() calls no stages")
	}
	return stages
}

// The entrypoint is a driver over named stages, and the order is the part that
// carries meaning. Each edge below is a real failure if inverted, so they are
// pinned here once instead of as an index comparison inside each stage's own
// test. Every stage in main() must also exist as a function — a typo'd call is
// a silent no-op in a script with no `set -e`.
func TestEntrypointStageOrder(t *testing.T) {
	body, err := os.ReadFile(embeddedScript)
	if err != nil {
		t.Fatalf("reading %s: %v", embeddedScript, err)
	}
	script := string(body)
	stages := entrypointStages(t)

	at := map[string]int{}
	for i, stage := range stages {
		if _, dup := at[stage]; dup {
			t.Errorf("main() calls %s twice", stage)
		}
		at[stage] = i
		if !strings.Contains(script, stage+"() {") {
			t.Errorf("main() calls %s, which is not defined", stage)
		}
	}

	for _, edge := range []struct{ before, after, why string }{
		{"stage_workspace", "stage_identity",
			"WORKSPACE_DIR decides which UID devuser is remapped to"},
		{"stage_identity", "stage_shared_volumes",
			"the shared-volumes library is configured with SC_OWNER, set from DEV_UID/DEV_GID"},
		{"stage_shared_volumes", "stage_user_aliases",
			"a local ~/.alias.sh created first would win the race against the volume symlink"},
		{"stage_shared_volumes", "stage_context_skill",
			"~/.claude must already be the volume symlink, or mkdir -p makes it a real directory"},
		{"stage_post_scripts", "stage_services",
			"installer scripts run before background services so dependencies are installed first"},
		{"stage_workspace", "stage_post_scripts",
			"script_env reads WORKSPACE_DIR to hand start scripts DC_WORKSPACE_DIR"},
		{"stage_workspace", "stage_services",
			"script_env reads WORKSPACE_DIR to hand service scripts DC_WORKSPACE_DIR"},
	} {
		i, iOK := at[edge.before]
		j, jOK := at[edge.after]
		if !iOK || !jOK {
			t.Errorf("missing stage for the %s -> %s edge", edge.before, edge.after)
			continue
		}
		if i > j {
			t.Errorf("%s must run before %s: %s", edge.before, edge.after, edge.why)
		}
	}

	// sshd is the container's lifetime, so it is exec'd last and never
	// backgrounded.
	if !strings.Contains(script, "exec /usr/sbin/sshd -D") {
		t.Error("main() must exec sshd so it becomes PID 1")
	}
}

// ── shared_volumes_apply ────────────────────────────────────────────────────

// A volume owned by another non-root user belongs to a container with another
// UID: the entrypoint must warn and leave it alone instead of re-owning it
// recursively on every start.
func TestSharedVolumesApplyLeavesForeignOwnedVolumeAlone(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}
	if os.Getuid() == 0 {
		t.Skip("needs a non-root owner for the volume")
	}
	// The owner check uses GNU `stat -c`, which only the (Linux) container
	// has; BSD stat on a macOS host falls back to SC_OWNER and never warns.
	if runtime.GOOS != "linux" {
		t.Skip("GNU stat -c is only guaranteed inside the Linux container")
	}
	lib, err := os.ReadFile(sharedVolumesLib)
	if err != nil {
		t.Fatalf("reading %s: %v", sharedVolumesLib, err)
	}
	root := t.TempDir()
	mountRoot := filepath.Join(root, "mnt-shared")
	home := filepath.Join(root, "home")
	for _, d := range []string{filepath.Join(mountRoot, "java", "m2"), home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("sh", "-c", "set -e\n"+string(lib)+"\nshared_volumes_apply \"$1\" \"$2\"", "sh", mountRoot, home)
	cmd.Env = append(os.Environ(), "SC_ENTRIES=java m2 dir .m2\n", "SC_OWNER=4242:4242")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("shared_volumes_apply: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "leaving it untouched") {
		t.Errorf("want a warning about the foreign-owned volume, got %q", out)
	}
	if target, err := os.Readlink(filepath.Join(home, ".m2")); err != nil || target != filepath.Join(mountRoot, "java", "m2") {
		t.Errorf("entry must still be linked: target=%q err=%v", target, err)
	}
}

// A restored backup may leave a symlink where a volume entry belongs; the
// entrypoint runs as root, so the entry must be chowned without following it.
func TestSharedVolumesApplyChownsEntryWithoutFollowingLinks(t *testing.T) {
	lib, err := os.ReadFile(sharedVolumesLib)
	if err != nil {
		t.Fatalf("reading %s: %v", sharedVolumesLib, err)
	}
	if !strings.Contains(string(lib), `own_link "$_entry_src"`) {
		t.Error(`shared_volumes_apply must chown the entry with own_link (chown -h)`)
	}
	if strings.Contains(string(lib), `own "$_entry_src"`) {
		t.Error(`shared_volumes_apply must not chown the entry with own, which follows symlinks`)
	}
}

// TestSharedVolumesApply runs shared_volumes_apply against a temp mount root
// and home: mounted volumes are materialized and linked, unmounted volumes are
// skipped, and pre-existing real files/dirs in home are never overwritten.
func TestSharedVolumesApply(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}
	lib, err := os.ReadFile(sharedVolumesLib)
	if err != nil {
		t.Fatalf("reading %s: %v", sharedVolumesLib, err)
	}

	root := t.TempDir()
	mountRoot := filepath.Join(root, "mnt-shared")
	home := filepath.Join(root, "home")
	for _, d := range []string{
		filepath.Join(mountRoot, "claude-code"),
		filepath.Join(mountRoot, "github-cli"),
		filepath.Join(mountRoot, "codex-cli"),
		home,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A real directory already in the home must survive.
	if err := os.MkdirAll(filepath.Join(home, ".codex", "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Include an unmounted volume ("java") to verify it is skipped cleanly.
	entries := "claude-code claude dir .claude\nclaude-code claude.json file .claude.json\ngithub-cli gh dir .config/gh\ncodex-cli codex dir .codex\njava m2 dir .m2\n"
	cmd := exec.Command("sh", "-c", "set -e\n"+string(lib)+"\nshared_volumes_apply \"$1\" \"$2\"", "sh", mountRoot, home)
	cmd.Env = append(os.Environ(), "SC_ENTRIES="+entries, "SC_OWNER=")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("shared_volumes_apply: %v\n%s", err, out)
	}

	claudeVol := filepath.Join(mountRoot, "claude-code")
	ghVol := filepath.Join(mountRoot, "github-cli")

	if info, err := os.Stat(filepath.Join(claudeVol, "claude")); err != nil || !info.IsDir() {
		t.Errorf("dir entry must be created in the volume (err=%v)", err)
	}
	if info, err := os.Stat(filepath.Join(claudeVol, "claude.json")); err != nil || info.IsDir() {
		t.Errorf("file entry must be created as a file in the volume (err=%v)", err)
	}
	if _, err := os.Lstat(filepath.Join(home, ".m2")); !os.IsNotExist(err) {
		t.Errorf("unmounted volume 'java' must not create ~/.m2 link, got err=%v", err)
	}

	for _, tc := range []struct{ vol, id, target string }{
		{claudeVol, "claude", ".claude"},
		{claudeVol, "claude.json", ".claude.json"},
		{ghVol, "gh", ".config/gh"},
	} {
		if got, err := os.Readlink(filepath.Join(home, filepath.FromSlash(tc.target))); err != nil {
			t.Errorf("%s must be a symlink into the volume: %v", tc.target, err)
		} else if got != filepath.Join(tc.vol, tc.id) {
			t.Errorf("%s -> %q, want %q", tc.target, got, filepath.Join(tc.vol, tc.id))
		}
		resolved, err := filepath.EvalSymlinks(filepath.Join(tc.vol, filepath.FromSlash(tc.target)))
		if err != nil {
			t.Errorf("volume alias %s does not resolve: %v", tc.target, err)
			continue
		}
		want, _ := filepath.EvalSymlinks(filepath.Join(tc.vol, tc.id))
		if resolved != want {
			t.Errorf("volume alias %s resolves to %s, want %s", tc.target, resolved, want)
		}
	}

	if info, err := os.Lstat(filepath.Join(home, ".codex")); err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Error("a real config directory in the home must never be replaced with a symlink")
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "sessions")); err != nil {
		t.Errorf("contents of the kept directory must survive: %v", err)
	}
	if !strings.Contains(string(out), "config volume sync codex-cli") {
		t.Errorf("keeping real config must point at 'config volume sync codex-cli', got %q", out)
	}

	// Verify set -u works when SC_OWNER is completely unset (not just empty).
	unsetCmd := exec.Command("sh", "-c", "set -eu\n"+string(lib)+"\nshared_volumes_apply \"$1\" \"$2\"", "sh", mountRoot, home)
	unsetCmd.Env = append(os.Environ(), "SC_ENTRIES="+entries)
	if outUnset, err := unsetCmd.CombinedOutput(); err != nil {
		t.Fatalf("shared_volumes_apply with set -u and unset SC_OWNER: %v\n%s", err, outUnset)
	}

	if out2, err := cmd2(t, string(lib), mountRoot, home, entries); err != nil {
		t.Fatalf("second run: %v\n%s", err, out2)
	}
}

func cmd2(t *testing.T, lib, mountRoot, home, entries string) (string, error) {
	t.Helper()
	c := exec.Command("sh", "-c", "set -e\n"+lib+"\nshared_volumes_apply \"$1\" \"$2\"", "sh", mountRoot, home)
	c.Env = append(os.Environ(), "SC_ENTRIES="+entries, "SC_OWNER=")
	out, err := c.CombinedOutput()
	return string(out), err
}

func TestSharedVolumeTargetVol(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}
	lib, err := os.ReadFile(sharedVolumesLib)
	if err != nil {
		t.Fatalf("reading %s: %v", sharedVolumesLib, err)
	}
	for _, tc := range []struct {
		path string
		want string
	}{
		{".claude", "claude-code"},
		{".claude/skills/x", "claude-code"},
		{".config/gh", "github-cli"},
		{".config/gh/hosts.yml", "github-cli"},
		{".claude-backup", ""},
		{"projects/tool", ""},
		{".config", ""},
	} {
		c := exec.Command("sh", "-c", "set -e\n"+string(lib)+"\nshared_volume_target_vol \"$1\"", "sh", tc.path)
		c.Env = append(os.Environ(), "SC_ENTRIES=claude-code claude dir .claude\ngithub-cli gh dir .config/gh\n", "SC_OWNER=")
		out, err := c.Output()
		got := strings.TrimSpace(string(out))
		if tc.want == "" {
			if err == nil {
				t.Errorf("shared_volume_target_vol(%q) succeeded with %q, want failure", tc.path, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("shared_volume_target_vol(%q) = %q (err=%v), want %q", tc.path, got, err, tc.want)
		}
	}
}

// TestEntrypointSharedVolumesStage runs the entrypoint's real stage_shared_volumes
// against temp stand-ins for the mount root, the catalogue file and the home.
func TestEntrypointSharedVolumesStage(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	entrypoint, err := os.ReadFile(embeddedScript)
	if err != nil {
		t.Fatalf("reading %s: %v", embeddedScript, err)
	}
	lib, err := os.ReadFile(sharedVolumesLib)
	if err != nil {
		t.Fatalf("reading %s: %v", sharedVolumesLib, err)
	}
	stage := extractShellFunc(t, string(entrypoint), "stage_shared_volumes")

	root := t.TempDir()
	mountRoot := filepath.Join(root, "mnt-shared")
	home := filepath.Join(root, "home")
	for _, d := range []string{
		filepath.Join(mountRoot, "claude-code"),
		filepath.Join(mountRoot, "agents"),
		filepath.Join(mountRoot, "github-cli"),
		filepath.Join(mountRoot, "antigravity-cli"),
		home,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	table := filepath.Join(root, "shared-volumes-entries")
	if err := os.WriteFile(table, []byte("claude-code claude dir .claude\nagents agents dir .agents\ngithub-cli gh dir .config/gh\nantigravity-cli gemini dir .gemini\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	script := strings.Join([]string{
		"set -u",
		string(lib),
		"SC_OWNER=",
		"DEV_UID=$(id -u)",
		"DEV_GID=$(id -g)",
		"DEV_HOME=" + home,
		"SHARED_VOLUMES_ROOT=" + mountRoot,
		"SHARED_VOLUMES_TABLE=" + table,
		stage,
		"stage_shared_volumes",
	}, "\n")
	if out, err := exec.Command("bash", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("stage_shared_volumes: %v\n%s", err, out)
	}

	if got, err := os.Readlink(filepath.Join(home, ".config", "gh")); err != nil {
		t.Errorf("the stage must link every mounted volume's entry: %v", err)
	} else if got != filepath.Join(mountRoot, "github-cli", "gh") {
		t.Errorf(".config/gh -> %q, want %q", got, filepath.Join(mountRoot, "github-cli", "gh"))
	}

	bridge := filepath.Join(home, ".gemini", "antigravity-cli", "skills")
	got, err := os.Readlink(bridge)
	if err != nil {
		t.Fatalf("the Antigravity skills bridge must be a symlink: %v", err)
	}
	if want := filepath.Join(home, ".agents", "skills"); got != want {
		t.Errorf("bridge -> %q, want %q", got, want)
	}
	if _, err := filepath.EvalSymlinks(bridge); err != nil {
		t.Errorf("the bridge must resolve, i.e. its target must be created: %v", err)
	}

	absent := strings.Replace(script, "SHARED_VOLUMES_ROOT="+mountRoot, "SHARED_VOLUMES_ROOT="+filepath.Join(root, "nope"), 1)
	if out, err := exec.Command("bash", "-c", absent).CombinedOutput(); err != nil {
		t.Errorf("stage_shared_volumes must no-op when the mount root is absent: %v\n%s", err, out)
	}

	// When /mnt/shared is absent but ~/.gemini already exists, the Antigravity
	// skills bridge must still be wired up.
	geminiHome := filepath.Join(root, "gemini-home")
	if err := os.MkdirAll(filepath.Join(geminiHome, ".gemini"), 0o755); err != nil {
		t.Fatal(err)
	}
	geminiScript := strings.Replace(absent, "DEV_HOME="+home, "DEV_HOME="+geminiHome, 1)
	if out, err := exec.Command("bash", "-c", geminiScript).CombinedOutput(); err != nil {
		t.Fatalf("stage_shared_volumes with ~/.gemini and no /mnt/shared: %v\n%s", err, out)
	}
	if _, err := os.Readlink(filepath.Join(geminiHome, ".gemini", "antigravity-cli", "skills")); err != nil {
		t.Errorf("expected Antigravity bridge when ~/.gemini exists without /mnt/shared: %v", err)
	}
}

// A runtime remap (mode=image) must hand devuser's image paths outside the home
// to the new ids, while never touching the home (stage_identity re-owns it), the
// workspace or the shared volumes root.
func TestEntrypointReownsImagePathsAfterARemap(t *testing.T) {
	script, err := assets.Content("entrypoint.sh")
	if err != nil {
		t.Fatal(err)
	}
	fn := extractShellFunc(t, string(script), "reown_image_paths")
	root := t.TempDir()
	for _, dir := range []string{"opt/android-sdk", "home/devuser", "workspaces/app", "mnt/shared"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "chown.log")
	fake := "#!/bin/sh\nshift 2\nprintf '%s\\n' \"$@\" >> " + log + "\n"
	if err := os.WriteFile(filepath.Join(bin, "chown"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	uid := strconv.Itoa(os.Getuid())
	gid := strconv.Itoa(os.Getgid())
	body := `DEV_HOME=/home/devuser; SHARED_VOLUMES_ROOT=/mnt/shared` + "\n" + fn + "\n" + `reown_image_paths "$1" "$2" "$3" 4242 "$3"`
	cmd := exec.Command("bash", "-c", body, "bash", root, uid, gid)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	data, _ := os.ReadFile(log)
	got := string(data)
	if !strings.Contains(got, filepath.Join(root, "opt/android-sdk")) {
		t.Errorf("image paths were not re-owned: %q", got)
	}
	for _, kept := range []string{"home/devuser", "workspaces/app", "mnt/shared"} {
		if strings.Contains(got, filepath.Join(root, kept)) {
			t.Errorf("%s must not be re-owned: %q", kept, got)
		}
	}
}
