package domain

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/catalog"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

// SkillDirName is where user-defined agent skills are written and read from.
const SkillDirName = "skills"

// SkillDir is the directory a new user-defined skill is written to.
func SkillDir() string {
	return filepath.Join(GlobalConfigDir(), SkillDirName)
}

// SkillDirs is every directory user-defined skills are read from. Unlike
// ProfileDirs there is no legacy predecessor to also read — skills are new.
func SkillDirs() []string {
	return []string{SkillDir()}
}

// UserSkillPath returns the on-disk path of a user-defined skill id in either
// accepted extension (.yml or .yaml).
func UserSkillPath(id string) (string, bool) {
	for _, ext := range []string{".yml", ".yaml"} {
		p := filepath.Join(SkillDir(), id+ext)
		info, err := os.Stat(p)
		if err == nil && !info.IsDir() {
			return p, true
		}
	}
	return "", false
}

// ValidateSkillID rejects empty ids and ids with characters outside the
// [a-zA-Z0-9_-] set used for the on-disk skill manifest name — the same
// charset ValidateProfileID enforces, for the same reason (it becomes a file
// name).
func ValidateSkillID(id string) error {
	if id == "" {
		return fmt.Errorf("skill ID cannot be empty")
	}
	for _, r := range id {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return fmt.Errorf("invalid skill ID: %s. Use only alphanumeric characters, dashes, and underscores", id)
		}
	}
	return nil
}

// skillRefURLPrefixes are the repository URL forms a skill ref may take
// besides the owner/repo shorthand.
var skillRefURLPrefixes = []string{"https://", "http://", "git@"}

// ValidateSkillRef rejects a skill source the installer cannot take: it must be
// an owner/repo shorthand or a repository URL, and stay a single token without
// the skill selector separator, because refs travel space-separated and the
// selector is appended by the CLI.
func ValidateSkillRef(ref string) error {
	if ref == "" {
		return fmt.Errorf("skill ref cannot be empty")
	}
	if strings.IndexFunc(ref, unicode.IsSpace) >= 0 {
		return fmt.Errorf("skill ref %q cannot contain spaces", ref)
	}
	if strings.Contains(ref, types.SkillRefSeparator) {
		return fmt.Errorf("skill ref %q cannot contain %q; the skill to take from the repository goes in its own selector", ref, types.SkillRefSeparator)
	}
	for _, prefix := range skillRefURLPrefixes {
		if rest, ok := strings.CutPrefix(ref, prefix); ok {
			if rest == "" {
				return fmt.Errorf("skill ref %q is missing the repository after %q", ref, prefix)
			}
			return nil
		}
	}
	if strings.Contains(ref, "://") {
		return fmt.Errorf("skill ref %q must use https://, http:// or git@", ref)
	}
	owner, repo, ok := strings.Cut(ref, "/")
	if !ok || owner == "" || repo == "" || strings.Contains(repo, "/") {
		return fmt.Errorf("skill ref %q must be owner/repo or a repository URL", ref)
	}
	return nil
}

// DescribeSkillRef spells out where a valid skill ref points: the GitHub
// repository a shorthand stands for, or the URL as given.
func DescribeSkillRef(ref string) string {
	for _, prefix := range skillRefURLPrefixes {
		if strings.HasPrefix(ref, prefix) {
			return "repository URL " + ref
		}
	}
	return "GitHub repository github.com/" + ref
}

// ValidateSkills rejects unknown skill ids and an unknown mode, before either
// can reach a compose file that would then install nothing. "Unknown" checks
// both the built-in catalogue and the user's own skills under SkillDirs.
func ValidateSkills(config types.SkillsConfig) error {
	if config.Mode != "" && !slices.Contains(types.SkillModes, config.Mode) {
		return fmt.Errorf("invalid skills mode %q: expected one of %s", config.Mode, skillModeList())
	}
	for _, id := range catalog.ExpandSkillGroups(config.Skills) {
		if catalog.GetAgentSkill(id, SkillDirs()...) == nil {
			return fmt.Errorf("unknown skill: %s", id)
		}
	}
	return nil
}

func skillModeList() string {
	modes := make([]string, 0, len(types.SkillModes))
	for _, m := range types.SkillModes {
		modes = append(modes, string(m))
	}
	return strings.Join(modes, ", ")
}

// ApplySelectedSkills makes the config's module list reflect its skills: the
// skills module carries the installer, and requiring nodejs is what puts npx in
// the image. It is applied to the config rather than resolved at render time so
// the persisted project says plainly which modules it has.
func ApplySelectedSkills(config *types.DevcontainerConfig) {
	if config.Skills.IsEmpty() {
		return
	}
	if slices.ContainsFunc(config.Dockerfile.Modules, func(m types.SelectedModule) bool {
		return m.ID == types.ModuleSkills
	}) {
		return
	}
	config.Dockerfile.Modules = append(config.Dockerfile.Modules, types.SelectedModule{ID: types.ModuleSkills})
}

// SkillRefs are the selected skills as the installer receives them, in catalogue
// order and without duplicates. Unknown ids are skipped; ValidateSkills is what
// turns them into an error.
func SkillRefs(config types.SkillsConfig) []string {
	seen := map[types.SkillID]bool{}
	expanded := catalog.ExpandSkillGroups(config.Skills)
	refs := make([]string, 0, len(expanded))
	for _, spec := range catalog.AllAgentSkills(SkillDirs()...) {
		if !slices.Contains(expanded, spec.ID) || seen[spec.ID] {
			continue
		}
		seen[spec.ID] = true
		refs = append(refs, spec.InstallRef())
	}
	return refs
}

// SkillsEnv is the compose environment carrying the project's skills into the
// container. Both entries are literal values rather than `${NAME:-}` lookups:
// they are the CLI's own answer, not something the user fills into the .env.
func SkillsEnv(config types.SkillsConfig) []string {
	if config.IsEmpty() {
		return nil
	}
	return []string{
		fmt.Sprintf("%s=%s", types.SkillsEnvVar, strings.Join(SkillRefs(config), " ")),
		fmt.Sprintf("%s=%s", types.SkillsModeEnvVar, config.ResolvedMode()),
	}
}

// MissingSkillModules are the modules a selected skill needs and the project
// does not have. They are reported rather than added silently: a skill wanting
// a whole toolchain is a decision for the user, unlike the installer's own
// nodejs requirement.
func MissingSkillModules(config *types.DevcontainerConfig) []types.ModuleID {
	selected := map[types.ModuleID]bool{}
	for _, m := range config.Dockerfile.Modules {
		selected[m.ID] = true
	}
	var missing []types.ModuleID
	expanded := catalog.ExpandSkillGroups(config.Skills.Skills)
	for _, id := range expanded {
		spec := catalog.GetAgentSkill(id, SkillDirs()...)
		if spec == nil {
			continue
		}
		for _, required := range spec.RequiresModules {
			if !selected[required] && !slices.Contains(missing, required) {
				missing = append(missing, required)
			}
		}
	}
	return missing
}
