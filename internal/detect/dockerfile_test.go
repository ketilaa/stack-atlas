package detect_test

import (
	"testing"

	"github.com/ketilaa/stack-atlas/internal/detect"
)

func TestParseDockerfile_SingleStageNoExpose(t *testing.T) {
	stages, ports := detect.ParseDockerfile([]byte("FROM golang:1.25\nRUN go build ./...\n"))

	if len(stages) != 1 || stages[0].BaseImage != "golang:1.25" || stages[0].Name != "" {
		t.Fatalf("stages = %+v, want a single unnamed golang:1.25 stage", stages)
	}
	if len(ports) != 0 {
		t.Errorf("ports = %v, want empty", ports)
	}
}

func TestParseDockerfile_NamedStage(t *testing.T) {
	stages, _ := detect.ParseDockerfile([]byte("FROM node:20 AS builder\n"))

	if len(stages) != 1 || stages[0].BaseImage != "node:20" || stages[0].Name != "builder" {
		t.Fatalf("stages = %+v, want a single node:20 stage named builder", stages)
	}
}

func TestParseDockerfile_PlatformFlagSkipped(t *testing.T) {
	stages, _ := detect.ParseDockerfile([]byte("FROM --platform=linux/amd64 golang:1.25 AS builder\n"))
	if len(stages) != 1 || stages[0].BaseImage != "golang:1.25" || stages[0].Name != "builder" {
		t.Fatalf("stages = %+v, want a single golang:1.25 stage named builder (the --platform flag must not be mistaken for the image)", stages)
	}
}

func TestParseDockerfile_PlatformFlagWithoutStageName(t *testing.T) {
	stages, _ := detect.ParseDockerfile([]byte("FROM --platform=$BUILDPLATFORM alpine:3\n"))
	if len(stages) != 1 || stages[0].BaseImage != "alpine:3" || stages[0].Name != "" {
		t.Fatalf("stages = %+v, want a single unnamed alpine:3 stage", stages)
	}
}

func TestParseDockerfile_MultiStageBuild(t *testing.T) {
	content := []byte(`FROM node:20 AS builder
WORKDIR /app
RUN npm install

FROM nginx:1.27 AS final
COPY --from=builder /app/dist /usr/share/nginx/html
`)
	stages, _ := detect.ParseDockerfile(content)

	if len(stages) != 2 {
		t.Fatalf("got %d stages, want 2", len(stages))
	}
	if stages[0].Name != "builder" || stages[0].BaseImage != "node:20" {
		t.Errorf("stages[0] = %+v, want builder/node:20", stages[0])
	}
	if stages[1].Name != "final" || stages[1].BaseImage != "nginx:1.27" {
		t.Errorf("stages[1] = %+v, want final/nginx:1.27", stages[1])
	}
	// Stage order reflects the build sequence - it must not be reordered
	// the way other evidence lists are sorted, since the order is itself
	// meaningful information.
}

func TestParseDockerfile_ExposeSinglePort(t *testing.T) {
	_, ports := detect.ParseDockerfile([]byte("FROM scratch\nEXPOSE 8080\n"))
	if len(ports) != 1 || ports[0] != "8080" {
		t.Fatalf("ports = %v, want [8080]", ports)
	}
}

func TestParseDockerfile_ExposeMultiplePortsOneLine(t *testing.T) {
	_, ports := detect.ParseDockerfile([]byte("FROM scratch\nEXPOSE 8080 9090\n"))
	if len(ports) != 2 {
		t.Fatalf("ports = %v, want 2 entries", ports)
	}
}

func TestParseDockerfile_ExposeMultipleLinesWithProtocolAndDedup(t *testing.T) {
	content := []byte("FROM scratch\nEXPOSE 8080/tcp\nEXPOSE 9090/udp\nEXPOSE 8080/tcp\n")
	_, ports := detect.ParseDockerfile(content)

	want := []string{"8080/tcp", "9090/udp"}
	if len(ports) != len(want) {
		t.Fatalf("ports = %v, want %v (deduplicated, sorted)", ports, want)
	}
	for i := range want {
		if ports[i] != want[i] {
			t.Errorf("ports = %v, want %v", ports, want)
			break
		}
	}
}

func TestParseDockerfile_CaseInsensitiveInstructions(t *testing.T) {
	stages, ports := detect.ParseDockerfile([]byte("from alpine:3\nexpose 80\n"))
	if len(stages) != 1 || stages[0].BaseImage != "alpine:3" {
		t.Fatalf("stages = %+v, want a single alpine:3 stage", stages)
	}
	if len(ports) != 1 || ports[0] != "80" {
		t.Fatalf("ports = %v, want [80]", ports)
	}
}

func TestParseDockerfile_IgnoresCommentsAndBlankLines(t *testing.T) {
	content := []byte(`# syntax=docker/dockerfile:1
# This is a comment mentioning FROM and EXPOSE, not an instruction

FROM golang:1.25

EXPOSE 8080
`)
	stages, ports := detect.ParseDockerfile(content)
	if len(stages) != 1 || stages[0].BaseImage != "golang:1.25" {
		t.Fatalf("stages = %+v, want a single golang:1.25 stage", stages)
	}
	if len(ports) != 1 || ports[0] != "8080" {
		t.Fatalf("ports = %v, want [8080]", ports)
	}
}

func TestParseDockerfile_TolerantOfIndentation(t *testing.T) {
	stages, ports := detect.ParseDockerfile([]byte("   FROM golang:1.25  \n\tEXPOSE 8080\n"))
	if len(stages) != 1 || stages[0].BaseImage != "golang:1.25" {
		t.Fatalf("stages = %+v, want a single golang:1.25 stage", stages)
	}
	if len(ports) != 1 || ports[0] != "8080" {
		t.Fatalf("ports = %v, want [8080]", ports)
	}
}

func TestParseDockerfile_EmptyContentReturnsEmptyNotNil(t *testing.T) {
	stages, ports := detect.ParseDockerfile([]byte(""))
	if stages == nil {
		t.Error("stages = nil, want an empty (non-nil) slice")
	}
	if ports == nil {
		t.Error("ports = nil, want an empty (non-nil) slice")
	}
	if len(stages) != 0 || len(ports) != 0 {
		t.Errorf("stages = %v, ports = %v, want both empty", stages, ports)
	}
}

func TestParseDockerfile_StageReferencingPriorStageIsCapturedLiterally(t *testing.T) {
	// FROM can reference an earlier named stage instead of a registry
	// image. We don't try to resolve that distinction - just capture
	// what's literally written, as evidence.
	content := []byte("FROM golang:1.25 AS builder\nFROM builder AS final\n")
	stages, _ := detect.ParseDockerfile(content)
	if len(stages) != 2 || stages[1].BaseImage != "builder" || stages[1].Name != "final" {
		t.Fatalf("stages = %+v, want the second stage's base image captured literally as %q", stages, "builder")
	}
}
