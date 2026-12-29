package dockerfile

import (
	"fmt"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

const phpDefaultVersion = "default"

var phpExtensionPackages = []string{"cli", "common", "fpm", "xml", "zip", "curl", "mbstring", "gd", "mysql", "sqlite3"}

// phpPackages lists the apt packages of a version, one per line. The default
// uses the PPA's unversioned packages, which follow its default branch.
func phpPackages(version string) string {
	prefix := "php"
	if version != phpDefaultVersion {
		prefix += version
	}
	packages := "       " + prefix
	for _, extension := range phpExtensionPackages {
		packages += " \\\n       " + prefix + "-" + extension
	}
	return packages
}

var PhpModule = &ModuleSpec{
	ID:          types.ModulePhp,
	Label:       "PHP (with Composer, Ondřej PPA)",
	Description: "PHP from the Ondřej PPA, its default version or a chosen one, optionally with Composer.",
	Category:    types.CategoryLang,
	UICategory:  types.UICategoryLanguages,
	Options: []types.ModuleOption{
		{
			ID:    "version",
			Label: "PHP version",
			Type:  types.ModuleOptionSelect,
			Choices: []types.ModuleOptionChoice{
				{Value: phpDefaultVersion, Label: "Default of the Ondřej PPA"},
				{Value: "8.6", Label: "PHP 8.6"},
				{Value: "8.5", Label: "PHP 8.5"},
				{Value: "8.4", Label: "PHP 8.4"},
				{Value: "8.3", Label: "PHP 8.3 (security fixes only)"},
			},
			Default: phpDefaultVersion,
		},
		{
			ID:      "composer",
			Label:   "Install Composer (Dependency Manager)",
			Type:    types.ModuleOptionConfirm,
			Default: true,
		},
	},
	Context: func(opts map[string]any) *types.ContextSection {
		release := "The default PHP version of the Ondřej PPA"
		if version := types.StringOpt(opts, "version", phpDefaultVersion); version != phpDefaultVersion {
			release = "PHP " + version + " from the Ondřej PPA"
		}
		lines := []string{
			release + ", with the `xml`, `zip`, `curl`, `mbstring`,",
			"`gd`, `mysql` and `sqlite3` extensions plus `php-fpm`.",
		}
		if types.BoolOpt(opts, "composer", true) {
			lines = append(lines, "", "Composer is installed as `/usr/local/bin/composer`.")
		} else {
			lines = append(lines, "", "Composer is **not** installed in this image.")
		}
		return &types.ContextSection{Title: "PHP", Body: ctxBody(lines...)}
	},
	Render: func(opts map[string]any) string {
		composer := types.BoolOpt(opts, "composer", true)

		composerBlock := ""
		if composer {
			composerBlock = `
# Install Composer
RUN curl -sS https://getcomposer.org/installer | php -- --install-dir=/usr/local/bin --filename=composer
`
		}

		return fmt.Sprintf(`##
## PHP (Ondřej PPA)
##
RUN apt-get update && export DEBIAN_FRONTEND=noninteractive \
    && apt-get install -y --no-install-recommends software-properties-common \
    && add-apt-repository -y ppa:ondrej/php \
    && apt-get update \
    && apt-get install -y --no-install-recommends \
%s \
    && usermod -aG www-data devuser && usermod -aG devuser www-data \
    && %s%s`,
			phpPackages(types.StringOpt(opts, "version", phpDefaultVersion)), aptCleanup(), composerBlock,
		)
	},
}
