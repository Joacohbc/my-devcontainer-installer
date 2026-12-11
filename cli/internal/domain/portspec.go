package domain

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

// maxPort is the highest valid TCP/UDP port number.
const maxPort = 65535

// ValidatePortSpecs checks *published* port specs — the compose grammar — so a
// typo surfaces when the config is written or generated rather than as a
// compose error when the stack comes up.
//
// Both shapes a profile may use are accepted: a bare container port ("3000"),
// which leaves the host port to Docker, and an explicit mapping ("3000:3000" or
// "0.0.0.0:3000:3000"). A "/tcp" or "/udp" suffix is allowed on the last field.
//
// Every published spec passes through here — profiles at generate time, the
// project config before SaveConfig writes it and again before GenerateCompose
// renders it — because an invalid one yields a compose file docker refuses to
// parse, which blocks every later compose command on the project.
//
// The tunnels of `port-forward` are a different grammar — their middle field is
// a compose service name, not a host IP, and they may carry a "reverse:"
// direction prefix — and are checked by the parser that opens them,
// service.ParseTunnelSpec.
func ValidatePortSpecs(specs []string) error {
	for _, spec := range specs {
		if err := validatePortSpec(spec); err != nil {
			return err
		}
	}
	return nil
}

func validatePortSpec(spec string) error {
	if strings.TrimSpace(spec) == "" {
		return fmt.Errorf("empty port spec")
	}
	fields := strings.Split(spec, ":")
	if len(fields) > 3 {
		return fmt.Errorf("invalid port spec %q: expected PORT, HOST:CONTAINER or IP:HOST:CONTAINER", spec)
	}
	if len(fields) == 2 && net.ParseIP(fields[0]) != nil {
		return fmt.Errorf("invalid port spec %q: %q is a host IP, not a port; to publish on that IP use IP:HOST:CONTAINER (e.g. %q)", spec, fields[0], fmt.Sprintf("%s:%s:%s", fields[0], fields[1], fields[1]))
	}
	// Only the last field carries the protocol suffix, and in the three-field
	// form the first is a host IP rather than a port.
	portFields := fields
	if len(fields) == 3 {
		if net.ParseIP(fields[0]) == nil {
			return fmt.Errorf("invalid port spec %q: %q is not an IP address", spec, fields[0])
		}
		portFields = fields[1:]
	}
	for i, field := range portFields {
		isLast := i == len(portFields)-1
		if err := validatePortField(field, isLast, spec); err != nil {
			return err
		}
	}
	return nil
}

func validatePortField(field string, allowProtocol bool, spec string) error {
	// An empty host port is how compose says "any free one", so it is only
	// invalid when it is the container port.
	if field == "" && !allowProtocol {
		return nil
	}
	if allowProtocol {
		field, _, _ = strings.Cut(field, "/")
	}
	port, err := strconv.Atoi(field)
	if err != nil || port < 1 || port > maxPort {
		return fmt.Errorf("invalid port spec %q: %q is not a port between 1 and %d", spec, field, maxPort)
	}
	return nil
}

// PortBinding is a published port spec spelled out: where it listens on the
// host and which container port it reaches. An empty HostPort means docker
// picks a free one; Protocol is empty when the spec names none.
type PortBinding struct {
	HostIP        string
	HostPort      string
	ContainerPort string
	Protocol      string
}

// IsLoopback reports whether the port is reachable only from this machine.
func (b PortBinding) IsLoopback() bool {
	ip := net.ParseIP(b.HostIP)
	return ip != nil && ip.IsLoopback()
}

// ParsePortSpec validates spec and spells it out as it will be published,
// including the 127.0.0.1 binding the generator gives a spec without an IP.
func ParsePortSpec(spec string) (PortBinding, error) {
	if err := validatePortSpec(spec); err != nil {
		return PortBinding{}, err
	}
	fields := strings.Split(BindLoopback(spec), ":")
	container, protocol, _ := strings.Cut(fields[2], "/")
	return PortBinding{HostIP: fields[0], HostPort: fields[1], ContainerPort: container, Protocol: protocol}, nil
}
