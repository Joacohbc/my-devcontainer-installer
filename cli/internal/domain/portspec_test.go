package domain_test

import (
	"strings"
	"testing"

	"github.com/joacohbc/my-devcontainer-installer/cli/internal/domain"
)

// A profile's ports are not typed at a prompt, so a typo has to surface at
// generate time rather than as a compose error when the stack comes up.
func TestValidatePortSpecs(t *testing.T) {
	cases := []struct {
		name    string
		spec    string
		wantErr bool
	}{
		{"bare container port", "3000", false},
		{"explicit mapping", "3000:3000", false},
		{"different host port", "8080:80", false},
		{"with host ip", "0.0.0.0:8080:80", false},
		{"loopback ip", "127.0.0.1:8080:80", false},
		{"protocol suffix", "5353:53/udp", false},
		{"ephemeral host port", ":80", false},
		{"highest port", "65535", false},
		{"empty", "", true},
		{"blank", "   ", true},
		{"not a number", "web", true},
		{"zero", "0", true},
		{"above range", "65536", true},
		{"negative", "-1", true},
		{"too many fields", "1:2:3:4", true},
		{"empty container port", "8080:", true},
		{"ephemeral host port on ip", "127.0.0.1::80", false},
		{"ip without container port", "100.102.62.110:2222", true},
		{"hostname instead of ip", "localhost:8080:80", true},
		{"empty host ip", ":8080:80", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := domain.ValidatePortSpecs([]string{c.spec})
			if (err != nil) != c.wantErr {
				t.Errorf("ValidatePortSpecs([%q]) error = %v, wantErr %v", c.spec, err, c.wantErr)
			}
		})
	}

	if err := domain.ValidatePortSpecs(nil); err != nil {
		t.Errorf("no ports is not an error, got %v", err)
	}
	if err := domain.ValidatePortSpecs([]string{"3000", "bad"}); err == nil {
		t.Error("expected one bad entry to fail the whole list")
	}
}

// Both accepted shapes must survive into a compose spec, since the profile is
// what chooses between a free host port and a fixed one.
func TestBindLoopbackKeepsBothProfileShapes(t *testing.T) {
	if got := domain.BindLoopback("3000"); got != "127.0.0.1::3000" {
		t.Errorf("a bare port must leave the host port to Docker, got %q", got)
	}
	if got := domain.BindLoopback("3000:3000"); got != "127.0.0.1:3000:3000" {
		t.Errorf("an explicit mapping must be pinned, got %q", got)
	}
	if got := domain.BindLoopback("0.0.0.0:3000:3000"); got != "0.0.0.0:3000:3000" {
		t.Errorf("an explicit host IP must be respected, got %q", got)
	}
}

// "IP:PORT" is the shape a person reaches for when publishing on one interface
// (e.g. a Tailscale IP); compose reads it as HOST:CONTAINER and fails with
// "invalid hostPort", so the error must point at the IP:HOST:CONTAINER form.
func TestValidatePortSpecs_ipWithoutContainerPortHintsThreeFieldForm(t *testing.T) {
	err := domain.ValidatePortSpecs([]string{"100.102.62.110:2222"})
	if err == nil {
		t.Fatal("expected an error for IP:PORT")
	}
	if !strings.Contains(err.Error(), "100.102.62.110:2222:2222") {
		t.Errorf("error should suggest the IP:HOST:CONTAINER form, got %q", err)
	}
}

func TestParsePortSpec(t *testing.T) {
	cases := []struct {
		spec    string
		want    domain.PortBinding
		wantErr bool
	}{
		{"8080:80", domain.PortBinding{HostIP: "127.0.0.1", HostPort: "8080", ContainerPort: "80"}, false},
		{"3000", domain.PortBinding{HostIP: "127.0.0.1", ContainerPort: "3000"}, false},
		{"100.100.20.93:8080:80", domain.PortBinding{HostIP: "100.100.20.93", HostPort: "8080", ContainerPort: "80"}, false},
		{"5353:53/udp", domain.PortBinding{HostIP: "127.0.0.1", HostPort: "5353", ContainerPort: "53", Protocol: "udp"}, false},
		{"bad", domain.PortBinding{}, true},
		{"8080:", domain.PortBinding{}, true},
	}
	for _, tc := range cases {
		got, err := domain.ParsePortSpec(tc.spec)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("domain.ParsePortSpec(%q) = %+v, %v; want %+v, wantErr %v", tc.spec, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestPortBindingIsLoopback(t *testing.T) {
	if !(domain.PortBinding{HostIP: "127.0.0.1"}).IsLoopback() {
		t.Error("127.0.0.1 is loopback")
	}
	if (domain.PortBinding{HostIP: "0.0.0.0"}).IsLoopback() {
		t.Error("0.0.0.0 is not loopback")
	}
}
