package domain

import (
	"errors"
	"fmt"
	"strings"
)

// VolumeKind says what backs an extra devcontainer volume.
type VolumeKind string

const (
	VolumeNamed     VolumeKind = "volume"
	VolumeBind      VolumeKind = "bind"
	VolumeAnonymous VolumeKind = "anonymous"
)

// VolumeMount is a compose short-syntax volume spelled out.
type VolumeMount struct {
	Kind   VolumeKind
	Source string
	Target string
	Mode   string
}

var volumeModes = map[string]bool{
	"ro": true, "rw": true, "z": true, "Z": true,
	"cached": true, "delegated": true, "consistent": true, "nocopy": true,
}

// ValidateVolumeSpecs checks the compose short syntax of extra devcontainer
// volumes — SOURCE:TARGET[:MODE] or a bare absolute TARGET (anonymous volume) —
// so the wizard can refuse a typo while it is typed instead of leaving it for
// compose to reject when the stack comes up. Only the wizard runs it: values
// from flags and config files keep reaching compose unchecked, as before.
func ValidateVolumeSpecs(specs []string) error {
	for _, spec := range specs {
		if _, err := ParseVolumeSpec(spec); err != nil {
			return err
		}
	}
	return nil
}

// ParseVolumeSpec validates one volume spec and spells it out.
func ParseVolumeSpec(spec string) (VolumeMount, error) {
	fields := strings.Split(spec, ":")
	switch {
	case strings.TrimSpace(spec) == "":
		return VolumeMount{}, errors.New("empty volume spec")
	case len(fields) == 1:
		if !strings.HasPrefix(spec, "/") {
			return VolumeMount{}, fmt.Errorf("invalid volume %q: expected SOURCE:TARGET (e.g. myvol:/data)", spec)
		}
		return VolumeMount{Kind: VolumeAnonymous, Target: spec}, nil
	case len(fields) > 3:
		return VolumeMount{}, fmt.Errorf("invalid volume %q: expected SOURCE:TARGET[:MODE]", spec)
	}
	mount := VolumeMount{Source: fields[0], Target: fields[1]}
	kind, ok := volumeSourceKind(mount.Source)
	if !ok {
		return VolumeMount{}, fmt.Errorf("invalid volume %q: source must be a volume name or a path starting with ., /, ~ or $", spec)
	}
	mount.Kind = kind
	if !strings.HasPrefix(mount.Target, "/") {
		return VolumeMount{}, fmt.Errorf("invalid volume %q: target %q must be an absolute path in the container", spec, mount.Target)
	}
	if len(fields) == 3 {
		if !volumeModes[fields[2]] {
			return VolumeMount{}, fmt.Errorf("invalid volume %q: unknown mode %q (ro, rw, z, Z, cached, delegated, consistent or nocopy)", spec, fields[2])
		}
		mount.Mode = fields[2]
	}
	return mount, nil
}

// volumeSourceKind tells a host path (relative, absolute, home or one built
// from a variable compose interpolates) from a named volume.
func volumeSourceKind(source string) (VolumeKind, bool) {
	for _, prefix := range []string{".", "/", "~", "$"} {
		if strings.HasPrefix(source, prefix) {
			return VolumeBind, true
		}
	}
	return VolumeNamed, IsValidDockerName(source)
}
