package catalog

import "testing"

// Every module and service the wizard offers carries a one-line description,
// shown under the list while the entry is hovered.
func TestSelectableEntriesHaveDescription(t *testing.T) {
	for category, entries := range SelectableByCategory() {
		for _, e := range entries {
			if e.Description == "" {
				t.Errorf("%s entry %q has no Description", category, e.ID)
			}
		}
	}
}
