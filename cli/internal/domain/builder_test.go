package domain

import (
	"slices"
	"testing"
)

func TestDockerfileImageRefs(t *testing.T) {
	cases := []struct {
		name       string
		dockerfile string
		want       []string
	}{
		{"empty", "", nil},
		{"plain base", "FROM ubuntu:24.04\nRUN true\n", []string{"ubuntu:24.04"}},
		{"derived build", "##\n## BASE IMAGE (derived build)\n##\nFROM devcontainer-cli-img/android:latest\nUSER root\n", []string{"devcontainer-cli-img/android:latest"}},
		{"platform flag and alias", "FROM --platform=linux/amd64 golang:1.26 AS builder\n", []string{"golang:1.26"}},
		{"lowercase instruction", "from alpine:3\n", []string{"alpine:3"}},
		{"stage reference skipped", "FROM golang:1.26 AS build\nFROM build\n", []string{"golang:1.26"}},
		{"stage reference is case-insensitive", "FROM golang:1.26 AS Build\nFROM build\n", []string{"golang:1.26"}},
		{"indented", "  FROM debian:12\n", []string{"debian:12"}},
		{"word containing FROM ignored", "RUN echo FROM nope\nFROMAGE x\n", nil},
		{"scratch skipped", "FROM scratch\n", nil},
		{"arg-substituted ref kept verbatim", "ARG BASE=ubuntu:24.04\nFROM ${BASE}\n", []string{"${BASE}"}},
		{"copy from image", "FROM ubuntu:24.04\nCOPY --from=devcontainer-cli-img/tools:latest /opt /opt\n", []string{"ubuntu:24.04", "devcontainer-cli-img/tools:latest"}},
		{"copy from stage name and index skipped", "FROM golang:1.26 AS build\nFROM ubuntu:24.04\nCOPY --from=build /a /a\nCOPY --from=0 /b /b\n", []string{"golang:1.26", "ubuntu:24.04"}},
		{"run mount from image", "FROM ubuntu:24.04\nRUN --mount=type=bind,from=myimg:dev,target=/src true\n", []string{"ubuntu:24.04", "myimg:dev"}},
		{"heredoc body skipped", "FROM ubuntu:24.04\nRUN <<EOF\nFROM not-an-image\nEOF\nCOPY --from=alpine:3 /x /x\n", []string{"ubuntu:24.04", "alpine:3"}},
		{"comment with heredoc marker ignored", "# see <<X for details\nFROM ubuntu:24.04\n", []string{"ubuntu:24.04"}},
		{"heredoc marker inside a word ignored", "FROM ubuntu:24.04\nRUN echo \"a<<b\"\nFROM devcontainer-cli-img/x:latest\n", []string{"ubuntu:24.04", "devcontainer-cli-img/x:latest"}},
		{"heredoc marker outside RUN/COPY/ADD ignored", "FROM ubuntu:24.04\nLABEL note=\"x <<Y\"\nFROM alpine:3\n", []string{"ubuntu:24.04", "alpine:3"}},
		{"two heredocs on one line", "FROM ubuntu:24.04\nCOPY <<A <<B /dst/\nFROM fake-a\nA\nFROM fake-b\nB\nFROM alpine:3\n", []string{"ubuntu:24.04", "alpine:3"}},
		{"repeated ref listed once", "FROM ubuntu:24.04 AS a\nFROM ubuntu:24.04\nCOPY --from=ubuntu:24.04 /x /x\n", []string{"ubuntu:24.04"}},
		{"continuation line keeps the RUN instruction", "FROM ubuntu:24.04\nRUN apt-get update && \\\n    cat > /f <<EOF\nFROM nope\nEOF\nFROM alpine:3\n", []string{"ubuntu:24.04", "alpine:3"}},
		{"quoted heredoc in shell skipped", "FROM ubuntu:24.04\nRUN cat > /f <<'EOS'\nFROM nope\nEOS\n", []string{"ubuntu:24.04"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DockerfileImageRefs(tc.dockerfile)
			if !slices.Equal(got, tc.want) {
				t.Errorf("DockerfileImageRefs() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestIsCLIImageRef(t *testing.T) {
	cases := map[string]bool{
		"devcontainer-cli-img/android:latest":      true,
		"devcontainer-cli/nodejs-abc123:latest":    true,
		"docker.io/devcontainer-cli/nodejs:latest": false,
		"ubuntu:24.04": false,
		"ghcr.io/joacohbc/devcontainer-utils:base":  false,
		"devcontainer-cli-imgx/android:latest":      false,
		"devcontainer-cli:latest":                   false,
		"ghcr.io/devcontainer-cli-img/android:v1.0": false,
	}
	for ref, want := range cases {
		if got := IsCLIImageRef(ref); got != want {
			t.Errorf("IsCLIImageRef(%q) = %v, want %v", ref, got, want)
		}
	}
}
