package domain

import (
	"fmt"
	"net/netip"
	"regexp"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain/types"
)

var (
	imageNameRe  = regexp.MustCompile(`^[a-z0-9]+(?:(?:[._]|__|[-]+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:[._]|__|[-]+)[a-z0-9]+)*)*(?::[\w][\w.\-]{0,127})?$`)
	dockerNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.\-]{0,62}$`)
	invalidRune  = regexp.MustCompile(`[^a-z0-9_.\-]+`)
	leadingBad   = regexp.MustCompile(`^[^a-z0-9]+`)
	trailingBad  = regexp.MustCompile(`[^a-z0-9]+$`)
)

func IsValidDockerName(name string) bool {
	return dockerNameRe.MatchString(name)
}

func SanitizeDockerName(raw string, fallback string) string {
	if fallback == "" {
		fallback = "devcontainer"
	}
	cleaned := strings.ToLower(raw)
	cleaned = invalidRune.ReplaceAllString(cleaned, "-")
	cleaned = leadingBad.ReplaceAllString(cleaned, "")
	cleaned = trailingBad.ReplaceAllString(cleaned, "")
	if len(cleaned) > 63 {
		cleaned = cleaned[:63]
	}
	if cleaned == "" {
		return fallback
	}
	return cleaned
}

func IsValidImageName(name string) bool {
	return imageNameRe.MatchString(name)
}

func IsValidCidr(cidr string) bool {
	p, err := netip.ParsePrefix(cidr)
	return err == nil && p.Addr().Is4()
}

// ValidateConfigFields checks the fields of a project config that need no
// Docker or filesystem lookup: workspace name, image name and subnet when set,
// and published port specs. Every path that accepts a config from outside the
// wizard (generation without prompts, 'workspace import') runs it, so they
// cannot accept different configs.
func ValidateConfigFields(cfg *types.DevcontainerConfig) error {
	if !IsValidDockerName(cfg.Workspace) {
		return fmt.Errorf("invalid workspace name: %s", cfg.Workspace)
	}
	if cfg.Image != "" && !IsValidImageName(cfg.Image) {
		return fmt.Errorf("invalid image name: %s", cfg.Image)
	}
	if cfg.Compose.Subnet != "" && !IsValidCidr(cfg.Compose.Subnet) {
		return fmt.Errorf("invalid CIDR: %s", cfg.Compose.Subnet)
	}
	if err := ValidatePortSpecs(cfg.Compose.Ports); err != nil {
		return fmt.Errorf("compose ports: %w", err)
	}
	return nil
}
