package service

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/assets"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/docker"
)

func ensureSharedVolume(id string) (bool, error) {
	volName := types.SharedVolumeName(id)
	if status, _, _, err := docker.DockerCapture([]string{"volume", "inspect", volName}); err == nil && status == 0 {
		return false, nil
	}
	status, _, stderr, err := docker.DockerCapture([]string{
		"volume", "create",
		"--label", types.LabelManaged + "=true",
		"--label", types.LabelSharedVolume + "=" + id,
		volName,
	})
	if err != nil {
		return false, err
	}
	if status != 0 {
		return false, fmt.Errorf("create shared volume %s (status %d): %s", volName, status, strings.TrimSpace(stderr))
	}
	return true, nil
}

// EnsureSharedVolumes idempotently creates every named shared volume
// (devcontainer-vol-<id>), labelling new ones managed + shared-volume.
func EnsureSharedVolumes(ids []string) error {
	for _, id := range dedupeStrings(ids) {
		if _, err := ensureSharedVolume(id); err != nil {
			return err
		}
	}
	return nil
}

// EnsureComposeSharedVolumes creates the external shared volumes a rendered
// compose file declares, so every 'compose up' path survives a volume removed
// with 'config volume clean'. With docker unavailable it does nothing: compose
// reports that failure itself.
func EnsureComposeSharedVolumes(composeFile string) error {
	data, err := os.ReadFile(composeFile)
	if err != nil {
		return nil
	}
	ids, err := domain.ComposeSharedVolumeIDs(data)
	if err != nil || len(ids) == 0 || !docker.IsDockerAvailable() {
		return nil
	}
	if err := EnsureSharedVolumes(ids); err != nil {
		return fmt.Errorf("%w (create them with 'devcontainer-cli config volume create %s')", err, strings.Join(ids, " "))
	}
	return nil
}

func dedupeStrings(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		if !seen[item] {
			seen[item] = true
			out = append(out, item)
		}
	}
	return out
}

// SharedVolumeService manages reusable per-module Docker volumes.
type SharedVolumeService struct {
	Report Reporter
	Prompt Prompter
}

// SharedVolumeStatus pairs a catalog shared volume spec with its Docker state.
type SharedVolumeStatus struct {
	Spec       types.SharedVolumeSpec
	VolumeName string
	Exists     bool
	Modules    []types.ModuleID
}

// List returns the status of every shared volume in the catalog.
func (s SharedVolumeService) List() ([]SharedVolumeStatus, error) {
	existing := map[string]bool{}
	if docker.IsDockerAvailable() {
		for _, v := range listCliVolumes(false) {
			if types.IsSharedVolumeName(v.Name) {
				existing[v.Name] = true
			}
		}
	}

	all := catalog.AllSharedVolumes()
	out := make([]SharedVolumeStatus, 0, len(all))
	for _, spec := range all {
		volName := types.SharedVolumeName(spec.ID)
		out = append(out, SharedVolumeStatus{
			Spec:       spec,
			VolumeName: volName,
			Exists:     existing[volName],
			Modules:    catalog.SharedVolumeModules(spec.ID),
		})
	}
	return out, nil
}

// Create validates and idempotently creates the requested shared volumes.
func (s SharedVolumeService) Create(ids []string) (created, existing []string, err error) {
	if err := docker.EnsureDocker(); err != nil {
		return nil, nil, err
	}
	unique := dedupeStrings(ids)
	for _, id := range unique {
		if _, ok := catalog.SharedVolumeByID(id); !ok {
			return nil, nil, fmt.Errorf("unknown shared volume %q (see 'devcontainer-cli config volume list')", id)
		}
	}
	for _, id := range unique {
		wasCreated, err := ensureSharedVolume(id)
		if err != nil {
			return created, existing, err
		}
		if wasCreated {
			created = append(created, id)
		} else {
			existing = append(existing, id)
		}
	}
	return created, existing, nil
}

// Clean removes the specified shared volumes (or all existing shared volumes
// when opts.All is true), honoring DryRun and confirmation gates.
func (s SharedVolumeService) Clean(ids []string, opts CleanOptions) ([]string, error) {
	if err := docker.EnsureDocker(); err != nil {
		return nil, err
	}

	targets, err := s.resolveCleanTargets(dedupeStrings(ids), opts.All)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		s.Report.Info("No matching shared volumes found in Docker.")
		return nil, nil
	}

	s.Report.Info("Shared volume(s) to remove:")
	for _, id := range targets {
		s.Report.Info("  - %s (%s)", id, types.SharedVolumeName(id))
	}
	if opts.DryRun {
		s.Report.Warn("Dry run — nothing removed. Re-run without --dry-run to apply.")
		return targets, nil
	}

	ok, err := (PruneService{Report: s.Report, Prompt: s.Prompt}).confirmDestructive(
		opts,
		fmt.Errorf("pass --yes to remove shared volumes in non-interactive mode"),
		fmt.Sprintf("Remove %d shared volume(s)? This deletes cached/persisted data inside them.", len(targets)),
	)
	if err != nil || !ok {
		return nil, err
	}

	return s.removeSharedVolumes(targets)
}

func (s SharedVolumeService) resolveCleanTargets(ids []string, all bool) ([]string, error) {
	existingSet := map[string]bool{}
	for _, v := range listCliVolumes(false) {
		if types.IsSharedVolumeName(v.Name) {
			existingSet[strings.TrimPrefix(v.Name, types.SharedVolumePrefix)] = true
		}
	}

	if all && len(ids) == 0 {
		var targets []string
		for _, spec := range catalog.AllSharedVolumes() {
			if existingSet[spec.ID] {
				targets = append(targets, spec.ID)
			}
		}
		var orphans []string
		for id := range existingSet {
			if _, ok := catalog.SharedVolumeByID(id); !ok {
				orphans = append(orphans, id)
			}
		}
		sort.Strings(orphans)
		return append(targets, orphans...), nil
	}

	var targets []string
	for _, id := range ids {
		if _, ok := catalog.SharedVolumeByID(id); !ok && !existingSet[id] {
			return nil, fmt.Errorf("unknown shared volume %q (see 'devcontainer-cli config volume list')", id)
		}
		if existingSet[id] {
			targets = append(targets, id)
			continue
		}
		s.Report.Warn("  - %s (%s): not present in Docker, skipped", id, types.SharedVolumeName(id))
	}
	return targets, nil
}

func (s SharedVolumeService) removeSharedVolumes(targets []string) ([]string, error) {
	var removed []string
	var failed int
	for _, id := range targets {
		volName := types.SharedVolumeName(id)
		status, _, stderr, rerr := docker.DockerCapture([]string{"volume", "rm", volName})
		if rerr == nil && status == 0 {
			removed = append(removed, id)
			s.Report.Success("  ✓ Removed %s (%s)", id, volName)
			continue
		}
		failed++
		msg := strings.TrimSpace(stderr)
		if rerr != nil {
			msg = rerr.Error()
		}
		s.Report.Error("  ✗ Failed to remove %s (%s): %s", id, volName, msg)
	}
	if failed > 0 {
		return removed, fmt.Errorf("%d shared volume(s) could not be removed (stop or destroy containers using them first)", failed)
	}
	return removed, nil
}

// SyncResult summarizes a SyncFromHost run.
type SyncResult struct {
	Copied  []string // entries copied into a volume (<vol_id>/<entry_id>)
	Skipped []string // entries that already had data in the volume (use force)
	Missing []string // entries with no config present on the host
}

const syncHelperImage = "ghcr.io/joacohbc/devcontainer-utils:latest"

var syncHelperLibs = []string{types.SharedVolumesLibFile, "shared-volumes-sync.sh"}

func mustAsset(file string) string {
	data, err := assets.Content(file)
	if err != nil {
		panic("embedded asset " + file + " is missing: " + err.Error())
	}
	return string(data)
}

const syncEntryBody = `dst="/vol/$ENTRY_ID"
src="/host/$ENTRY_TARGET"
shared_volume_aliases /vol "$ENTRY_VOL_ID"
[ -n "$SC_OWNER" ] && chown "$SC_OWNER" /vol
if [ -z "$ENTRY_FORCE" ]; then
  if [ "$ENTRY_KIND" = dir ]; then
    if [ -d "$dst" ] && [ -n "$(ls -A "$dst" 2>/dev/null)" ]; then echo SKIPPED; exit 0; fi
  else
    if [ -s "$dst" ]; then echo SKIPPED; exit 0; fi
  fi
fi
if [ "$ENTRY_KIND" = dir ]; then
  rm -rf "$dst"; mkdir -p "$dst"; cp -a "$src/." "$dst/"
  fix_symlinks "$dst" "$src"
else
  rm -f "$dst"
  if [ -L "$src" ] && [ ! -e "$src" ]; then
    cp -a "$src" "$dst"
  else
    cp -aL "$src" "$dst"
  fi
fi
[ -n "$SC_OWNER" ] && chown -hR "$SC_OWNER" "$dst"
echo COPIED`

func syncEntryScript() string {
	script := "set -e\n"
	for _, lib := range syncHelperLibs {
		script += mustAsset(lib)
	}
	return script + syncEntryBody
}

// SyncFromHost copies each spec's host paths (hostHome + entry.Target) into
// its corresponding per-module shared volume via a throwaway helper container.
func (s SharedVolumeService) SyncFromHost(specs []types.SharedVolumeSpec, hostHome string, force bool) (SyncResult, error) {
	res := SyncResult{}
	if err := docker.EnsureDocker(); err != nil {
		return res, err
	}

	owner := hostOwnerString()
	table := catalog.RenderSharedVolumesTable()

	for _, spec := range specs {
		if err := s.syncSpec(spec, hostHome, owner, table, force, &res); err != nil {
			return res, err
		}
	}
	return res, nil
}

func (s SharedVolumeService) syncSpec(spec types.SharedVolumeSpec, hostHome, owner, table string, force bool, res *SyncResult) error {
	ensured := false
	for _, e := range spec.Entries {
		hostPath := filepath.Join(hostHome, filepath.FromSlash(e.Target))
		label := spec.ID + "/" + e.ID
		if _, statErr := os.Stat(hostPath); statErr != nil {
			s.Report.Warn("  - %s: not found on host (%s), skipped", label, hostPath)
			res.Missing = append(res.Missing, label)
			continue
		}
		if !ensured {
			if _, err := ensureSharedVolume(spec.ID); err != nil {
				return err
			}
			ensured = true
		}
		copied, err := s.syncEntry(spec.ID, e, hostHome, owner, table, force)
		if err != nil {
			return fmt.Errorf("sync %s: %w", label, err)
		}
		if copied {
			s.Report.Success("  ✓ %s: %s → %s", label, hostPath, types.SharedVolumeName(spec.ID))
			res.Copied = append(res.Copied, label)
		} else {
			s.Report.Warn("  - %s: volume already has data, skipped (use --force to replace)", label)
			res.Skipped = append(res.Skipped, label)
		}
	}
	return nil
}

func (s SharedVolumeService) syncEntry(volID string, e types.SharedVolumeEntry, hostHome, owner, table string, force bool) (bool, error) {
	forceVal := ""
	if force {
		forceVal = "1"
	}
	status, stdout, stderr, err := docker.DockerCapture([]string{
		"run", "--rm",
		"-v", types.SharedVolumeName(volID) + ":/vol",
		"-v", hostHome + ":/host:ro",
		"-e", "ENTRY_VOL_ID=" + volID,
		"-e", "ENTRY_ID=" + e.ID,
		"-e", "ENTRY_TARGET=" + e.Target,
		"-e", "ENTRY_KIND=" + string(e.Kind),
		"-e", "ENTRY_FORCE=" + forceVal,
		"-e", "SC_OWNER=" + owner,
		"-e", "ENTRY_HOST_HOME=" + strings.TrimSuffix(filepath.ToSlash(hostHome), "/"),
		"-e", "ENTRY_DEV_HOME=" + types.DevUserHome,
		"-e", "SC_ENTRIES=" + table,
		syncHelperImage, "sh", "-c", syncEntryScript(),
	})
	if err != nil {
		return false, err
	}
	if status != 0 {
		return false, fmt.Errorf("helper failed (status %d): %s", status, strings.TrimSpace(stderr))
	}
	return strings.Contains(stdout, "COPIED"), nil
}

const writeFileEntryScript = `set -e
dst="/vol/$ENTRY_ID"
printf '%s' "$ENTRY_CONTENT" > "$dst"
[ -n "$SC_OWNER" ] && chown "$SC_OWNER" /vol "$dst"
echo COPIED`

// SyncAliases writes the rendered alias script into devcontainer-vol-aliases.
// Unlike host-copied entries it always overwrites: alias.sh is rendered from
// 'config alias', which is the source of truth, and 'config alias set' tells
// the user to run 'config volume sync aliases' to publish each change.
func (s SharedVolumeService) SyncAliases(content string) error {
	if err := docker.EnsureDocker(); err != nil {
		return err
	}
	if _, err := ensureSharedVolume(types.SharedVolumeAliasesID); err != nil {
		return err
	}
	status, _, stderr, err := docker.DockerCapture([]string{
		"run", "--rm",
		"-v", types.SharedVolumeName(types.SharedVolumeAliasesID) + ":/vol",
		"-e", "ENTRY_ID=" + types.SharedVolumeAliasEntryID,
		"-e", "ENTRY_CONTENT=" + content,
		"-e", "SC_OWNER=" + hostOwnerString(),
		syncHelperImage, "sh", "-c", writeFileEntryScript,
	})
	if err != nil {
		return err
	}
	if status != 0 {
		return fmt.Errorf("writing aliases into %s failed (status %d): %s", types.SharedVolumeName(types.SharedVolumeAliasesID), status, strings.TrimSpace(stderr))
	}
	return nil
}

func hostOwnerString() string {
	if uid := os.Getuid(); uid >= 0 {
		return fmt.Sprintf("%d:%d", uid, os.Getgid())
	}
	return ""
}

const stageOutScript = `set -e
for id in $ENTRY_IDS; do
  src="/vol/$id"
  [ -e "$src" ] || continue
  cp -a "$src" "/stage/$id"
done`

const stageInScript = `set -e
for id in $ENTRY_IDS; do
  src="/stage/$id"
  [ -e "$src" ] || continue
  dst="/vol/$id"
  has_data=0
  if [ -d "$dst" ]; then
    [ -n "$(ls -A "$dst" 2>/dev/null)" ] && has_data=1
  elif [ -s "$dst" ]; then
    has_data=1
  fi
  if [ -z "$ENTRY_FORCE" ] && [ "$has_data" = 1 ]; then
    echo "SKIPPED $id"
    continue
  fi
  rm -rf "$dst"
  cp -a "$src" "$dst"
  [ -n "$SC_OWNER" ] && chown -hR "$SC_OWNER" "$dst"
  echo "RESTORED $id"
done
if [ -n "$SC_OWNER" ]; then chown "$SC_OWNER" /vol; fi`

// BackupResult summarizes a BackupToZip run.
type BackupResult struct {
	Included []string // volume IDs included in the zip
	Missing  []string // volume IDs absent or empty
}

func entryIDsForSpec(spec types.SharedVolumeSpec) []string {
	ids := make([]string, len(spec.Entries))
	for i, e := range spec.Entries {
		ids[i] = e.ID
	}
	return ids
}

func sharedVolumeExists(id string) bool {
	status, _, _, err := docker.DockerCapture([]string{"volume", "inspect", types.SharedVolumeName(id)})
	return err == nil && status == 0
}

// BackupToZip writes a zip archive of the requested shared volumes to destZip,
// storing each volume's entries under <vol_id>/<entry_id>.
func (s SharedVolumeService) BackupToZip(specs []types.SharedVolumeSpec, destZip string) (BackupResult, error) {
	res := BackupResult{}
	if _, err := os.Lstat(destZip); err == nil {
		return res, fmt.Errorf("%s already exists; pass another path with -o or remove it first", destZip)
	}
	if err := docker.EnsureDocker(); err != nil {
		return res, err
	}

	stageDir, err := os.MkdirTemp("", "dc-shared-volumes-backup-")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(stageDir)

	for _, spec := range specs {
		included, err := s.backupSpec(spec, stageDir)
		if err != nil {
			return res, err
		}
		if included {
			res.Included = append(res.Included, spec.ID)
		} else {
			res.Missing = append(res.Missing, spec.ID)
		}
	}

	if len(res.Included) == 0 {
		return res, fmt.Errorf("no data found in Docker for the requested shared volumes")
	}
	if err := writeZipFromDir(stageDir, destZip, res.Included); err != nil {
		return res, err
	}
	return res, nil
}

func (s SharedVolumeService) backupSpec(spec types.SharedVolumeSpec, stageDir string) (bool, error) {
	if !sharedVolumeExists(spec.ID) {
		return false, nil
	}
	volStage := filepath.Join(stageDir, spec.ID)
	if err := os.MkdirAll(volStage, 0o755); err != nil {
		return false, err
	}
	ids := entryIDsForSpec(spec)
	status, _, stderr, err := docker.DockerCapture([]string{
		"run", "--rm",
		"-v", types.SharedVolumeName(spec.ID) + ":/vol:ro",
		"-v", volStage + ":/stage",
		"-e", "ENTRY_IDS=" + strings.Join(ids, " "),
		syncHelperImage, "sh", "-c", stageOutScript,
	})
	if err != nil {
		return false, err
	}
	if status != 0 {
		return false, fmt.Errorf("helper failed for %s (status %d): %s", spec.ID, status, strings.TrimSpace(stderr))
	}
	for _, id := range ids {
		if _, statErr := os.Lstat(filepath.Join(volStage, id)); statErr == nil {
			return true, nil
		}
	}
	return false, nil
}

// RestoreResult summarizes a RestoreFromZip run.
type RestoreResult struct {
	Restored []string // entries copied from the zip (<vol_id>/<entry_id>)
	Skipped  []string // entries the volume already had data for (use force)
	Missing  []string // requested volume IDs not present in the zip
}

// RestoreFromZip loads a zip produced by BackupToZip back into the requested
// shared volumes.
func (s SharedVolumeService) RestoreFromZip(zipPath string, specs []types.SharedVolumeSpec, force bool) (RestoreResult, error) {
	res := RestoreResult{}
	if err := docker.EnsureDocker(); err != nil {
		return res, err
	}

	stageDir, err := os.MkdirTemp("", "dc-shared-volumes-restore-")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(stageDir)

	if err := extractZipToDir(zipPath, stageDir); err != nil {
		return res, err
	}

	anyVolumeInZip := false
	for _, spec := range specs {
		found, err := s.restoreSpec(spec, stageDir, force, &res)
		if err != nil {
			return res, err
		}
		if found {
			anyVolumeInZip = true
		} else {
			res.Missing = append(res.Missing, spec.ID)
		}
	}
	if !anyVolumeInZip {
		return res, fmt.Errorf("zip contains none of the requested shared volumes")
	}
	return res, nil
}

func (s SharedVolumeService) restoreSpec(spec types.SharedVolumeSpec, stageDir string, force bool, res *RestoreResult) (bool, error) {
	volStage := filepath.Join(stageDir, spec.ID)
	var ids []string
	for _, e := range spec.Entries {
		if _, statErr := os.Lstat(filepath.Join(volStage, e.ID)); statErr == nil {
			ids = append(ids, e.ID)
		}
	}
	if len(ids) == 0 {
		return false, nil
	}
	if _, err := ensureSharedVolume(spec.ID); err != nil {
		return true, err
	}

	forceVal := ""
	if force {
		forceVal = "1"
	}
	status, stdout, stderr, err := docker.DockerCapture([]string{
		"run", "--rm",
		"-v", types.SharedVolumeName(spec.ID) + ":/vol",
		"-v", volStage + ":/stage:ro",
		"-e", "ENTRY_IDS=" + strings.Join(ids, " "),
		"-e", "ENTRY_FORCE=" + forceVal,
		"-e", "SC_OWNER=" + hostOwnerString(),
		syncHelperImage, "sh", "-c", stageInScript,
	})
	if err != nil {
		return true, err
	}
	if status != 0 {
		return true, fmt.Errorf("helper failed for %s (status %d): %s", spec.ID, status, strings.TrimSpace(stderr))
	}
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "RESTORED "):
			res.Restored = append(res.Restored, spec.ID+"/"+strings.TrimPrefix(line, "RESTORED "))
		case strings.HasPrefix(line, "SKIPPED "):
			res.Skipped = append(res.Skipped, spec.ID+"/"+strings.TrimPrefix(line, "SKIPPED "))
		}
	}
	return true, nil
}

// writeZipFromDir zips each topLevel directory of srcDir into a new destZip. It
// never overwrites: a backup silently replacing an older one loses data.
func writeZipFromDir(srcDir, destZip string, topLevel []string) (err error) {
	f, err := os.OpenFile(destZip, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s already exists; pass another path with -o or remove it first", destZip)
	}
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}()

	zw := zip.NewWriter(f)
	for _, name := range topLevel {
		walkErr := filepath.Walk(filepath.Join(srcDir, name), func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(srcDir, path)
			if err != nil {
				return err
			}
			return writeZipEntry(zw, path, filepath.ToSlash(rel), info)
		})
		if walkErr != nil {
			zw.Close()
			return walkErr
		}
	}
	return zw.Close()
}

func writeZipEntry(zw *zip.Writer, path, rel string, info os.FileInfo) error {
	if info.IsDir() {
		_, err := zw.Create(rel + "/")
		return err
	}
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = rel
	hdr.Method = zip.Deflate
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, target)
		return err
	}
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	_, err = io.Copy(w, in)
	return err
}

// maxRestoreBytes caps the total uncompressed size a backup may declare, so a
// crafted zip cannot fill the host's temp dir (archive/zip already refuses an
// entry that inflates past its declared size).
var maxRestoreBytes uint64 = 32 << 30

func extractZipToDir(zipPath, destDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open zip: %w", err)
	}
	defer r.Close()

	if err := checkZipSize(r.File); err != nil {
		return err
	}
	cleanDest, err := filepath.EvalSymlinks(filepath.Clean(destDir))
	if err != nil {
		return err
	}

	var symlinks []*zip.File
	for _, f := range r.File {
		if f.Mode()&os.ModeSymlink != 0 {
			symlinks = append(symlinks, f)
			continue
		}
		if err := extractZipEntry(cleanDest, f); err != nil {
			return err
		}
	}

	// Extract symlinks only after all regular files/dirs are written so a
	// crafted symlink cannot redirect a subsequent regular file write outside
	// cleanDest.
	for _, f := range symlinks {
		if err := extractZipSymlinkEntry(cleanDest, f); err != nil {
			return err
		}
	}
	return nil
}

func checkZipSize(files []*zip.File) error {
	var total uint64
	for _, f := range files {
		total += f.UncompressedSize64
		if total > maxRestoreBytes {
			return fmt.Errorf("zip declares more than %d bytes uncompressed; refusing to extract", maxRestoreBytes)
		}
	}
	return nil
}

func extractZipEntry(cleanDest string, f *zip.File) error {
	target, err := safeZipTarget(cleanDest, f.Name)
	if err != nil {
		return err
	}
	if f.FileInfo().IsDir() {
		return os.MkdirAll(target, 0o755)
	}
	if err := ensureSafeParent(cleanDest, target); err != nil {
		return err
	}
	return extractZipFile(f, target)
}

// extractZipSymlinkEntry refuses a symlink standing for a whole volume or a
// whole entry (<vol>/<entry>): the entrypoint chowns that path as root, so a
// link there would hand ownership of an arbitrary container path to devuser.
func extractZipSymlinkEntry(cleanDest string, f *zip.File) error {
	if depth := len(strings.Split(strings.Trim(filepath.ToSlash(filepath.Clean(f.Name)), "/"), "/")); depth <= 2 {
		return fmt.Errorf("zip entry %s is a symlink in place of a volume entry; refusing to restore it", f.Name)
	}
	target, err := safeZipTarget(cleanDest, f.Name)
	if err != nil {
		return err
	}
	if err := ensureSafeParent(cleanDest, target); err != nil {
		return err
	}
	return extractZipSymlink(f, target)
}

func safeZipTarget(cleanDest, rawName string) (string, error) {
	cleanName := filepath.Clean(rawName)
	if cleanName == "." || cleanName == ".." || strings.HasPrefix(cleanName, ".."+string(os.PathSeparator)) || filepath.IsAbs(cleanName) {
		return "", fmt.Errorf("zip entry has unsafe path: %s", rawName)
	}
	target := filepath.Join(cleanDest, cleanName)
	if !isWithin(cleanDest, target) {
		return "", fmt.Errorf("zip entry escapes destination: %s", rawName)
	}
	return target, nil
}

func isWithin(root, path string) bool {
	return path == root || strings.HasPrefix(path, root+string(os.PathSeparator))
}

func ensureSafeParent(cleanDest, target string) error {
	parent := filepath.Dir(target)
	if err := rejectSymlinkAncestors(cleanDest, parent); err != nil {
		return err
	}
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	resolvedParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return err
	}
	if !isWithin(cleanDest, resolvedParent) {
		return fmt.Errorf("zip entry parent escapes destination: %s", target)
	}
	return nil
}

// rejectSymlinkAncestors walks parent's existing components below cleanDest and
// fails on the first symlink, before MkdirAll could create directories through it.
func rejectSymlinkAncestors(cleanDest, parent string) error {
	rel, err := filepath.Rel(cleanDest, parent)
	if err != nil || rel == "." {
		return err
	}
	cur := cleanDest
	for _, part := range strings.Split(rel, string(os.PathSeparator)) {
		cur = filepath.Join(cur, part)
		info, lerr := os.Lstat(cur)
		if os.IsNotExist(lerr) {
			return nil
		}
		if lerr != nil {
			return lerr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("zip entry parent traverses symlink: %s", cur)
		}
	}
	return nil
}

func extractZipSymlink(f *zip.File, target string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	linkTarget, err := io.ReadAll(rc)
	if err != nil {
		return err
	}
	return os.Symlink(string(linkTarget), target)
}

func extractZipFile(f *zip.File, target string) (err error) {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	mode := f.Mode().Perm()
	if mode == 0 {
		mode = 0o644
	}
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
	}()
	_, err = io.Copy(out, rc)
	return err
}
