package domain

import (
	"regexp"
	"strings"
)

// BuilderName is the BuildKit builder (docker-container driver) every image
// build of the CLI runs on, so its layer cache lives in the builder's own
// state volume and can be pruned without touching Docker's default builder.
const BuilderName = "devcontainer-cli"

var heredocStart = regexp.MustCompile(`(?:^|\s)<<-?["']?([A-Za-z_][A-Za-z0-9_]*)["']?`)

// DockerfileImageRefs returns the images a Dockerfile pulls content from, in
// order and without repeats: every FROM base plus the sources of COPY --from=
// and RUN --mount=...,from=. References to an earlier build stage (by name or
// index) and `scratch` are left out, and comments and heredoc bodies (opened by
// RUN, COPY or ADD) are skipped: none is an image the builder has to resolve.
// A FROM split over continuation lines is not recognised; the CLI's generators
// never emit one.
func DockerfileImageRefs(dockerfile string) []string {
	var refs []string
	seen := map[string]bool{}
	stages := map[string]bool{"scratch": true}
	add := func(ref string) {
		if ref == "" || seen[ref] || stages[strings.ToLower(ref)] || isStageIndex(ref) {
			return
		}
		seen[ref] = true
		refs = append(refs, ref)
	}
	var terminators []string
	instruction := ""
	continued := false
	for _, line := range strings.Split(dockerfile, "\n") {
		trimmed := strings.TrimSpace(line)
		if len(terminators) > 0 {
			if trimmed == terminators[0] {
				terminators = terminators[1:]
			}
			continue
		}
		if !continued && (trimmed == "" || strings.HasPrefix(trimmed, "#")) {
			continue
		}
		fields := strings.Fields(line)
		if !continued {
			instruction = strings.ToUpper(fields[0])
			switch instruction {
			case "FROM":
				ref, alias := parseFromFields(fields[1:])
				add(ref)
				if alias != "" {
					stages[strings.ToLower(alias)] = true
				}
			case "COPY", "ADD", "RUN":
				for _, ref := range flagImageRefs(fields[1:]) {
					add(ref)
				}
			}
		}
		if instruction == "RUN" || instruction == "COPY" || instruction == "ADD" {
			for _, m := range heredocStart.FindAllStringSubmatch(line, -1) {
				terminators = append(terminators, m[1])
			}
		}
		continued = strings.HasSuffix(trimmed, "\\")
	}
	return refs
}

func parseFromFields(fields []string) (ref, alias string) {
	for len(fields) > 0 && strings.HasPrefix(fields[0], "--") {
		fields = fields[1:]
	}
	if len(fields) == 0 {
		return "", ""
	}
	ref = fields[0]
	if len(fields) >= 3 && strings.EqualFold(fields[1], "AS") {
		alias = fields[2]
	}
	return ref, alias
}

// flagImageRefs extracts the image sources of an instruction's leading flags:
// COPY --from=<src> and RUN --mount=type=...,from=<src>.
func flagImageRefs(fields []string) []string {
	var refs []string
	for _, field := range fields {
		if !strings.HasPrefix(field, "--") {
			break
		}
		if src, ok := strings.CutPrefix(field, "--from="); ok {
			refs = append(refs, src)
			continue
		}
		mount, ok := strings.CutPrefix(field, "--mount=")
		if !ok {
			continue
		}
		for _, option := range strings.Split(mount, ",") {
			if src, ok := strings.CutPrefix(option, "from="); ok {
				refs = append(refs, src)
			}
		}
	}
	return refs
}

func isStageIndex(ref string) bool {
	return ref != "" && strings.Trim(ref, "0123456789") == ""
}

// IsCLIImageRef reports whether ref names an image the CLI itself tags in the
// local daemon (a project image or a named image definition). Such an image
// lives only in the daemon's store, which a docker-container builder cannot
// read, so a build starting from one must run on the default builder.
func IsCLIImageRef(ref string) bool {
	return IsLocalImage(ref) || IsNamedImage(ref)
}
