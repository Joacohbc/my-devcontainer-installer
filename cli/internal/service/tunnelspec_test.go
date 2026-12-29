package service

import (
	"slices"
	"testing"
)

func TestParsePortMapping(t *testing.T) {
	cases := []struct {
		in             string
		service        string
		defaultReverse bool
		local          int
		host           string
		container      int
		reverse        bool
		bind           string
		wantErr        bool
	}{
		{in: "3000", local: 3000, host: "localhost", container: 3000},
		{in: "8080:80", local: 8080, host: "localhost", container: 80},
		{in: "5432:postgres:5432", local: 5432, host: "postgres", container: 5432},
		{in: "5432", service: "postgres", local: 5432, host: "postgres", container: 5432},
		// The ports keep their meaning when the direction flips: the first
		// field is this machine's port in both cases.
		{in: "reverse:5432", local: 5432, host: "localhost", container: 5432, reverse: true},
		{in: "R:8080:80", local: 8080, host: "localhost", container: 80, reverse: true},
		{in: "reverse:5432:192.168.1.20:5432", local: 5432, host: "192.168.1.20", container: 5432, reverse: true},
		{in: "3000", defaultReverse: true, local: 3000, host: "localhost", container: 3000, reverse: true},
		// An explicit prefix wins over the flag, never the other way round.
		{in: "reverse:3000", defaultReverse: true, local: 3000, host: "localhost", container: 3000, reverse: true},
		// --service names something inside the container network, which a
		// reverse tunnel never dials.
		{in: "reverse:5432", service: "postgres", wantErr: true},
		{in: "5432", service: "postgres", defaultReverse: true, wantErr: true},
		{in: "reverse:", wantErr: true},
		{in: "0", wantErr: true},
		{in: "70000", wantErr: true},
		{in: "a:b:c:d", wantErr: true},
		// A leading IP literal is the bind address, not a port or a host.
		{in: "100.102.62.110:8000:8000", bind: "100.102.62.110", local: 8000, host: "localhost", container: 8000},
		{in: "0.0.0.0:8000", bind: "0.0.0.0", local: 8000, host: "localhost", container: 8000},
		{in: "0.0.0.0:5432:postgres:5432", bind: "0.0.0.0", local: 5432, host: "postgres", container: 5432},
		{in: "[::1]:8080:80", bind: "[::1]", local: 8080, host: "localhost", container: 80},
		{in: "0.0.0.0:5432", service: "postgres", bind: "0.0.0.0", local: 5432, host: "postgres", container: 5432},
		// A reverse tunnel listens in the container, where sshd pins it to
		// the loopback: a bind address there would be silently ignored.
		{in: "reverse:0.0.0.0:5432", wantErr: true},
		{in: "0.0.0.0:5432", defaultReverse: true, wantErr: true},
		{in: "0.0.0.0:", wantErr: true},
		{in: "0.0.0.0:1:2:3:4", wantErr: true},
		// A leading host name is not a bind address; it stays a bad port.
		{in: "myhost:8000:8000", wantErr: true},
	}
	for _, c := range cases {
		got, err := ParseTunnelSpec(c.in, c.service, c.defaultReverse)
		if c.wantErr {
			if err == nil {
				t.Errorf("ParseTunnelSpec(%q,%q,%v): expected error", c.in, c.service, c.defaultReverse)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseTunnelSpec(%q,%q,%v): unexpected error %v", c.in, c.service, c.defaultReverse, err)
			continue
		}
		if got.BindAddress != c.bind || got.LocalPort != c.local || got.TargetHost != c.host || got.ContainerPort != c.container || got.Reverse != c.reverse {
			t.Errorf("ParseTunnelSpec(%q,%q,%v) = %+v, want bind=%q local=%d host=%s container=%d reverse=%v", c.in, c.service, c.defaultReverse, got, c.bind, c.local, c.host, c.container, c.reverse)
		}
	}
}

func TestParsePortMapping_ConflictingService(t *testing.T) {
	if _, err := ParseTunnelSpec("5432:postgres:5432", "valkey", false); err == nil {
		t.Error("expected conflicting target host error")
	}
}

func TestParsePortsList(t *testing.T) {
	pairs, err := ParseTunnelSpecs("3000, 8080:80", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(pairs) != 2 {
		t.Fatalf("expected 2 pairs, got %d", len(pairs))
	}
	if pairs[0].LocalPort != 3000 || pairs[0].ContainerPort != 3000 {
		t.Errorf("pair 0 = %+v", pairs[0])
	}
	if pairs[1].LocalPort != 8080 || pairs[1].ContainerPort != 80 {
		t.Errorf("pair 1 = %+v", pairs[1])
	}
	if _, err := ParseTunnelSpecs("", false); err == nil {
		t.Error("expected error for empty ports list")
	}
}

func TestParsePortsList_BindAddressAndTargetHost(t *testing.T) {
	cases := []struct {
		name           string
		in             string
		defaultReverse bool
		bind           string
		local          int
		host           string
		container      int
		reverse        bool
		wantErr        bool
	}{
		{name: "tailscale IP bind", in: "100.75.207.87:9222:9222", bind: "100.75.207.87", local: 9222, host: "localhost", container: 9222},
		{name: "wildcard IPv4 bind", in: "0.0.0.0:8080:80", bind: "0.0.0.0", local: 8080, host: "localhost", container: 80},
		{name: "IPv6 bracketed bind", in: "[::1]:8080:80", bind: "[::1]", local: 8080, host: "localhost", container: 80},
		{name: "target host", in: "5432:postgres:5432", local: 5432, host: "postgres", container: 5432},
		{name: "bind and target host", in: "0.0.0.0:5432:postgres:5432", bind: "0.0.0.0", local: 5432, host: "postgres", container: 5432},
		{name: "reverse with bind address errors", in: "reverse:100.75.207.87:9222:9222", wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseTunnelSpecs(c.in, c.defaultReverse)
			if c.wantErr {
				if err == nil {
					t.Errorf("ParseTunnelSpecs(%q, %v): expected error", c.in, c.defaultReverse)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseTunnelSpecs(%q, %v): unexpected error: %v", c.in, c.defaultReverse, err)
			}
			if len(got) != 1 {
				t.Fatalf("ParseTunnelSpecs(%q, %v): expected 1 mapping, got %d", c.in, c.defaultReverse, len(got))
			}
			m := got[0]
			if m.BindAddress != c.bind || m.LocalPort != c.local || m.TargetHost != c.host || m.ContainerPort != c.container || m.Reverse != c.reverse {
				t.Errorf("got %+v, want bind=%q local=%d host=%q container=%d reverse=%v", m, c.bind, c.local, c.host, c.container, c.reverse)
			}
		})
	}
}

func TestParsePortsList_MixedDirections(t *testing.T) {
	mappings, err := ParseTunnelSpecs("3000, reverse:5432, r:8080:80", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []TunnelSpec{
		{LocalPort: 3000, TargetHost: "localhost", ContainerPort: 3000},
		{LocalPort: 5432, TargetHost: "localhost", ContainerPort: 5432, Reverse: true},
		{LocalPort: 8080, TargetHost: "localhost", ContainerPort: 80, Reverse: true},
	}
	if len(mappings) != len(want) {
		t.Fatalf("expected %d mappings, got %d", len(want), len(mappings))
	}
	for i, w := range want {
		if mappings[i] != w {
			t.Errorf("mapping %d = %+v, want %+v", i, mappings[i], w)
		}
	}

	// The flag flips only the specs that did not say it themselves.
	all, err := ParseTunnelSpecs("3000, 8080:80", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for i, m := range all {
		if !m.Reverse {
			t.Errorf("mapping %d = %+v, want reverse under a reverse default", i, m)
		}
	}
}

func TestExtractContainerPorts(t *testing.T) {
	cases := []struct {
		name  string
		ports string
		want  []string
	}{
		{
			name:  "exposed tcp excluding ssh",
			ports: "22/tcp, 3000/tcp",
			want:  []string{"3000"},
		},
		{
			name:  "published port mappings use container side",
			ports: "127.0.0.1:8080->80/tcp, 0.0.0.0:5432->5432/tcp",
			want:  []string{"80", "5432"},
		},
		{
			name:  "deduplicates ipv4 and ipv6, ignores udp, invalid, and ssh",
			ports: "0.0.0.0:2222->22/tcp, 53/udp, 0/tcp, 70000/tcp, 8000-8002/tcp, 0.0.0.0:8080->8080/tcp, [::]:8080->8080/tcp",
			want:  []string{"8080"},
		},
		{
			name:  "empty",
			ports: "",
			want:  nil,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ExtractContainerPorts(c.ports)
			if !slices.Equal(got, c.want) {
				t.Errorf("ExtractContainerPorts(%q) = %v, want %v", c.ports, got, c.want)
			}
		})
	}
}
