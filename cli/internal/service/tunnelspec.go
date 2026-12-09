package service

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/infra/sshdefaults"
)

// ExtractContainerPorts parses Docker `ps` `.Ports` entries (such as
// "22/tcp, 3000/tcp, 127.0.0.1:8080->80/tcp") into unique container-side TCP
// port strings, excluding sshdefaults.Port and invalid/non-TCP entries.
func ExtractContainerPorts(portsField string) []string {
	var ports []string
	seen := make(map[string]bool)
	for _, token := range strings.Split(portsField, ",") {
		entry := strings.TrimSpace(token)
		if entry == "" {
			continue
		}
		if _, afterArrow, hasArrow := strings.Cut(entry, "->"); hasArrow {
			entry = afterArrow
		}
		portProto, found := strings.CutSuffix(entry, "/tcp")
		if !found {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(portProto))
		if err != nil || n <= 0 || n > 65535 {
			continue
		}
		p := strconv.Itoa(n)
		if p == sshdefaults.Port || seen[p] {
			continue
		}
		seen[p] = true
		ports = append(ports, p)
	}
	return ports
}

// HasReversePrefix reports whether spec starts with a reverse direction prefix.
func HasReversePrefix(spec string) bool {
	trimmed := strings.TrimSpace(spec)
	for _, p := range ReversePrefixes {
		if len(trimmed) >= len(p) && strings.EqualFold(trimmed[:len(p)], p) {
			return true
		}
	}
	return false
}

// TunnelSpec is one parsed port-forward spec.
type TunnelSpec struct {
	// BindAddress is where the tunnel listens on this machine; empty keeps the
	// loopback default.
	BindAddress   string
	LocalPort     int
	TargetHost    string
	ContainerPort int
	Reverse       bool
}

// ReversePrefixes mark a single spec as a host→container tunnel, whatever
// --reverse says. Having the direction inside the spec is what lets one
// comma-separated list ('3000,reverse:5432') mix both, and what lets a profile
// or a project's forward_ports declare a reverse tunnel at all — those are
// plain strings with nowhere to put a flag.
var ReversePrefixes = []string{"reverse:", "r:"}

// splitTunnelDirection strips an optional direction prefix, returning the remaining
// mapping and whether the tunnel is reverse. Without a prefix the caller's
// default (the --reverse flag) decides.
func splitTunnelDirection(spec string, defaultReverse bool) (string, bool) {
	trimmed := strings.TrimSpace(spec)
	for _, prefix := range ReversePrefixes {
		if len(trimmed) >= len(prefix) && strings.EqualFold(trimmed[:len(prefix)], prefix) {
			return strings.TrimSpace(trimmed[len(prefix):]), true
		}
	}
	return trimmed, defaultReverse
}

func parseTunnelPort(value, label string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n <= 0 || n > 65535 {
		return 0, fmt.Errorf("invalid %s: %s", label, value)
	}
	return n, nil
}

// ParseTunnelSpec resolves one port-forward tunnel spec (the grammar of
// 'access forward', 'access ssh --ports' and forward_ports). The port fields keep the same
// meaning in both directions — the first is always this machine's port and the
// last always the container's — so only the arrow flips: 'reverse:8080:80'
// makes the container reach this machine's 8080 on its own port 80.
func ParseTunnelSpec(mapping, defaultService string, defaultReverse bool) (TunnelSpec, error) {
	mapping, reverse := splitTunnelDirection(mapping, defaultReverse)
	if reverse && defaultService != "" {
		return TunnelSpec{}, fmt.Errorf("the target service names a compose service inside the container network, which a reverse tunnel never dials; use the 'reverse:LOCAL:HOST:CONTAINER' form to name a host reachable from this machine")
	}
	bind, mapping := splitTunnelBindAddress(mapping)
	if bind != "" && reverse {
		return TunnelSpec{}, fmt.Errorf("a bind address (%s) cannot be used with a reverse tunnel: the container side is bound by its SSH server, which only listens on its own loopback (GatewayPorts=no); drop the address, or forward without 'reverse:'", bind)
	}
	parsed, err := parseTunnelPortFields(mapping, defaultService, reverse)
	if err != nil {
		return TunnelSpec{}, err
	}
	parsed.BindAddress = bind
	return parsed, nil
}

// splitTunnelBindAddress strips a leading listen address from a forward spec, the
// way ssh -L takes one: '0.0.0.0:8000:8000' listens on every interface here,
// '100.64.0.1:8000:8000' on that address only. It is recognised only as an IP
// literal (an IPv6 one in brackets), which is what keeps it from colliding with
// 'LOCAL:HOST:CONTAINER': a local port is never an IP, and a leading host name
// is not accepted here at all.
func splitTunnelBindAddress(mapping string) (string, string) {
	if strings.HasPrefix(mapping, "[") {
		end := strings.Index(mapping, "]:")
		if end < 0 {
			return "", mapping
		}
		if ip := net.ParseIP(mapping[1:end]); ip == nil || ip.To4() != nil {
			return "", mapping
		}
		return mapping[:end+1], mapping[end+2:]
	}
	first, rest, found := strings.Cut(mapping, ":")
	if !found {
		return "", mapping
	}
	first = strings.TrimSpace(first)
	if ip := net.ParseIP(first); ip == nil || ip.To4() == nil {
		return "", mapping
	}
	return first, rest
}

// parseTunnelPortFields resolves the port fields of a spec once its direction prefix
// and bind address are gone.
func parseTunnelPortFields(mapping, defaultService string, reverse bool) (TunnelSpec, error) {
	parts := strings.Split(mapping, ":")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	switch len(parts) {
	case 1:
		port, err := parseTunnelPort(parts[0], "port")
		if err != nil {
			return TunnelSpec{}, err
		}
		host := defaultService
		if host == "" {
			host = "localhost"
		}
		return TunnelSpec{LocalPort: port, TargetHost: host, ContainerPort: port, Reverse: reverse}, nil
	case 2:
		local, err := parseTunnelPort(parts[0], "local port")
		if err != nil {
			return TunnelSpec{}, err
		}
		container, err := parseTunnelPort(parts[1], "container port")
		if err != nil {
			return TunnelSpec{}, err
		}
		host := defaultService
		if host == "" {
			host = "localhost"
		}
		return TunnelSpec{LocalPort: local, TargetHost: host, ContainerPort: container, Reverse: reverse}, nil
	case 3:
		local, err := parseTunnelPort(parts[0], "local port")
		if err != nil {
			return TunnelSpec{}, err
		}
		targetHost := parts[1]
		if targetHost == "" {
			return TunnelSpec{}, fmt.Errorf("invalid target host: empty string")
		}
		container, err := parseTunnelPort(parts[2], "container port")
		if err != nil {
			return TunnelSpec{}, err
		}
		if defaultService != "" && defaultService != targetHost {
			return TunnelSpec{}, fmt.Errorf("conflicting target hosts: mapping specifies '%s' but service target is '%s'", targetHost, defaultService)
		}
		return TunnelSpec{LocalPort: local, TargetHost: targetHost, ContainerPort: container, Reverse: reverse}, nil
	default:
		return TunnelSpec{}, fmt.Errorf("invalid port mapping format: %s", mapping)
	}
}

// ParseTunnelSpecs parses a comma-separated list of tunnel specs.
func ParseTunnelSpecs(value string, defaultReverse bool) ([]TunnelSpec, error) {
	var mappings []TunnelSpec
	for _, item := range strings.Split(value, ",") {
		if t := strings.TrimSpace(item); t != "" {
			m, err := ParseTunnelSpec(t, "", defaultReverse)
			if err != nil {
				return nil, err
			}
			mappings = append(mappings, m)
		}
	}
	if len(mappings) == 0 {
		return nil, fmt.Errorf("no ports specified")
	}
	return mappings, nil
}
