package commands

import (
	"fmt"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/service"
)

// removalField is the confirmation asked before deleting user definitions:
// the count in the title, the ids spelled out in its help, and no as the
// starting answer.
func removalField(noun string, ids []string) service.Field {
	return service.Field{
		Kind:        service.FieldConfirm,
		Title:       fmt.Sprintf("Remove %d %s?", len(ids), noun),
		Description: fmt.Sprintf("Deletes %s from your user configuration; the removal is recorded as a commit in its git repository, so it can be reverted.", strings.Join(ids, ", ")),
		Initial:     false,
	}
}

// confirmRemoval asks removalField and reports whether the user agreed.
func confirmRemoval(noun string, ids []string) (bool, error) {
	answer, err := console.Prompt(removalField(noun, ids))
	if err != nil {
		return false, err
	}
	yes, _ := answer.(bool)
	return yes, nil
}
