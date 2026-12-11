package service

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/git"
)

// GitRepoService initialises a project's git repository when the user has asked
// the CLI to offer that.
type GitRepoService struct {
	Report Reporter
	Prompt Prompter
}

// EnsureRepo creates a repository in dir when the global `git-init` setting is
// on and dir is not one yet, and reports whether it created one.
//
// It writes into the user's own directory rather than into the CLI's own
// `.dc_<ws>/`, which is why nothing happens unless the setting was turned on,
// and why an interactive run still asks. With the setting on and no terminal to
// ask at, the opt-in already answered the question.
func (s GitRepoService) EnsureRepo(dir string, interactive bool) (bool, error) {
	if !domain.GitInitEnabled() || git.IsRepo(dir) {
		return false, nil
	}
	if !git.IsAvailable() {
		s.Report.Warn("git-init is on but git is not installed; leaving %s as it is.", dir)
		return false, nil
	}

	if interactive {
		proceed, err := confirmField(s.Prompt, gitInitField(dir))
		if err != nil {
			return false, err
		}
		if !proceed {
			return false, nil
		}
	}

	if err := git.Init(dir); err != nil {
		return false, err
	}
	s.Report.Success("Initialised a git repository in %s", dir)
	return true, nil
}

// gitignoreEntries are the patterns a project's .gitignore should carry.
var gitignoreEntries = []string{
	".dc_*/",
	"devcontainer.config.json",
}

// MissingGitignoreEntries returns the devcontainer-cli patterns dir's
// .gitignore lacks, or nil when dir is not a git repository.
func (s GitRepoService) MissingGitignoreEntries(dir string) []string {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return nil
	}
	existing := ""
	if data, err := os.ReadFile(filepath.Join(dir, ".gitignore")); err == nil {
		existing = string(data)
	}
	var missing []string
	for _, entry := range gitignoreEntries {
		if !strings.Contains(existing, entry) {
			missing = append(missing, entry)
		}
	}
	return missing
}

// AppendGitignore appends entries to dir's .gitignore under a marker comment.
func (s GitRepoService) AppendGitignore(dir string, entries []string) error {
	block := "\n# devcontainer-cli\n" + strings.Join(entries, "\n") + "\n"
	f, err := os.OpenFile(filepath.Join(dir, ".gitignore"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("could not open .gitignore: %w", err)
	}
	defer f.Close()
	if _, err := f.WriteString(block); err != nil {
		return fmt.Errorf("could not write .gitignore: %w", err)
	}
	return nil
}

// gitInitField is the question asked before creating a repository: it names
// the directory and why the question is asked at all.
func gitInitField(dir string) Field {
	return Field{
		Kind:        FieldConfirm,
		Title:       "This directory is not a git repository. Initialise one?",
		Description: fmt.Sprintf("Runs 'git init' in %s. It is offered because the git-init setting is on; 'devcontainer-cli config git-init false' stops the offer.", dir),
	}
}
