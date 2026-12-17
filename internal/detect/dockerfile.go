package detect

import (
	"bufio"
	"bytes"
	"sort"
	"strings"

	"github.com/ketilaa/stack-atlas/internal/inventory"
)

// ParseDockerfile extracts build stages (FROM instructions, in file
// order - that order is itself meaningful, unlike most evidence lists
// elsewhere, so it is not sorted) and exposed ports (EXPOSE
// instructions, deduplicated and sorted, since their order of
// appearance carries no meaning) from Dockerfile content.
//
// This is a line-based scan, not a full Dockerfile parser: multi-line
// (backslash-continued) FROM/EXPOSE instructions aren't handled, and
// build-arg substitution (e.g. "FROM $BASE_IMAGE") is captured
// literally rather than resolved. Both are known, deliberate
// simplifications - real-world Dockerfiles overwhelmingly write these
// two instructions on a single line.
func ParseDockerfile(content []byte) ([]inventory.DockerfileStage, []string) {
	stages := []inventory.DockerfileStage{}
	portSet := map[string]bool{}

	scanner := bufio.NewScanner(bytes.NewReader(content))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		fields := strings.Fields(line)
		instruction := strings.ToUpper(fields[0])

		switch instruction {
		case "FROM":
			if stage, ok := parseFromInstruction(fields[1:]); ok {
				stages = append(stages, stage)
			}
		case "EXPOSE":
			for _, port := range fields[1:] {
				portSet[port] = true
			}
		}
	}

	ports := make([]string, 0, len(portSet))
	for port := range portSet {
		ports = append(ports, port)
	}
	sort.Strings(ports)

	return stages, ports
}

// parseFromInstruction parses the arguments of a FROM instruction:
// "[--flag ...] <image> [AS <name>]". args is the instruction's fields
// excluding "FROM" itself. Leading flags (e.g. "--platform=...") are
// skipped rather than mistaken for the image - "--platform" in
// particular is a common real-world multi-arch build pattern, not a
// rare edge case.
func parseFromInstruction(args []string) (inventory.DockerfileStage, bool) {
	i := 0
	for i < len(args) && strings.HasPrefix(args[i], "--") {
		i++
	}
	if i >= len(args) {
		return inventory.DockerfileStage{}, false
	}

	stage := inventory.DockerfileStage{BaseImage: args[i]}
	if i+2 < len(args) && strings.EqualFold(args[i+1], "AS") {
		stage.Name = args[i+2]
	}
	return stage, true
}
