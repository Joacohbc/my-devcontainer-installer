package dockerfile

import (
	"fmt"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

var JavaTemurinModule = &ModuleSpec{
	ID:           types.ModuleJavaTemurin,
	Label:        "Java — Eclipse Temurin JDK + Maven",
	Category:     types.CategoryLang,
	UICategory:   types.UICategoryLanguages,
	Conflicts:    []types.ModuleID{types.ModuleJavaOpenjdk},
	SharedVolume: javaSharedVolume,
	Options: []types.ModuleOption{
		{
			ID:    "versions",
			Label: "JDK versions",
			Type:  types.ModuleOptionMultiselect,
			Choices: []types.ModuleOptionChoice{
				{Value: "none", Label: "none (No JDK versions)"},
				{Value: "11", Label: "Temurin JDK 11"},
				{Value: "17", Label: "Temurin JDK 17"},
				{Value: "21", Label: "Temurin JDK 21"},
			},
			Default: []string{"17", "21"},
		},
		{
			ID:      "maven",
			Label:   "Install Maven",
			Type:    types.ModuleOptionConfirm,
			Default: true,
		},
	},
	Context: func(opts map[string]any) *types.ContextSection {
		versions := types.StringsOpt(opts, "versions", []string{"17", "21"})
		installed := make([]string, 0, len(versions))
		for _, v := range versions {
			if v != "none" {
				installed = append(installed, "JDK "+v)
			}
		}
		if len(installed) == 0 {
			return nil
		}
		lines := []string{
			"Eclipse Temurin, with " + strings.Join(installed, " and ") + " installed.",
			"Switch between them with `sudo update-alternatives --config java`.",
		}
		if types.BoolOpt(opts, "maven", true) {
			lines = append(lines, "", "Maven (`mvn`) is installed. Gradle is not — use the project's `./gradlew`.")
		} else {
			lines = append(lines, "", "Neither Maven nor Gradle is installed; use the project's own wrapper.")
		}
		return &types.ContextSection{Title: "Java", Body: ctxBody(lines...)}
	},
	Render: func(opts map[string]any) string {
		versions := types.StringsOpt(opts, "versions", []string{"17", "21"})
		maven := types.BoolOpt(opts, "maven", true)
		pkgs := make([]string, 0, len(versions)+1)
		for _, v := range versions {
			if v != "none" {
				pkgs = append(pkgs, fmt.Sprintf("temurin-%s-jdk", v))
			}
		}
		if maven {
			pkgs = append(pkgs, "maven")
		}
		if len(pkgs) == 0 {
			return ""
		}
		// The key goes in a keyring referenced by signed-by rather than through
		// apt-key, which is deprecated and gone from apt 3.
		return fmt.Sprintf(`##
## JAVA (Temurin)
##
RUN install -m 0755 -d /etc/apt/keyrings && \
    wget -qO /etc/apt/keyrings/adoptium.asc https://packages.adoptium.net/artifactory/api/gpg/key/public && \
    echo "deb [signed-by=/etc/apt/keyrings/adoptium.asc] https://packages.adoptium.net/artifactory/deb $(awk -F= '/^VERSION_CODENAME/{print$2}' /etc/os-release) main" > /etc/apt/sources.list.d/adoptium.list && \
    apt-get update && \
    apt-get install -y --no-install-recommends %s && \
    %s
`, strings.Join(pkgs, " "), aptCleanup())
	},
}

func javaSharedVolume(opts map[string]any) *types.SharedVolumeSpec {
	entries := make([]types.SharedVolumeEntry, 0, 2)
	if types.BoolOpt(opts, "maven", true) {
		entries = append(entries, types.SharedVolumeEntry{ID: "m2", Target: ".m2", Kind: types.SharedVolumeDir})
	}
	entries = append(entries, types.SharedVolumeEntry{ID: "gradle", Target: ".gradle", Kind: types.SharedVolumeDir})
	return &types.SharedVolumeSpec{
		ID:       "java",
		Label:    "Java Maven & Gradle caches (~/.m2, ~/.gradle)",
		Category: types.SharedVolumeCache,
		Entries:  entries,
	}
}
