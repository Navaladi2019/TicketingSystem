package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TICK-1472: a Dockerfile names an image with an Image sources row by its first
// source, tag and digest, so no build asks Docker Hub or takes other bytes.

const srcTable = `# Pins

## Images

| Component | Version |
| --- | --- |
| ` + "`golang`" + ` | 1.2.3-a @x, 1.2.3-b @y |

## Image sources

| Image | Digest | Sources |
| --- | --- | --- |
| ` + "`golang:1.2.3-a` | `sha256:" + hexA + "` | `mirror.example.test/golang`, `docker.io/library/golang`" + ` |
| ` + "`golang:1.2.3-b` | `sha256:" + hexB + "` | `mirror.example.test/golang`" + ` |

## Go modules

| Module | Version |
| --- | --- |
| ` + "`example.test/m`" + ` | v1.0.0 |

## Forbidden

| Module |
| --- |
| ` + "`example.test/bad`" + ` | no |
`

const (
	hexA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hexB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func checkWith(t *testing.T, table, from string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	pinsFile := filepath.Join(dir, "pins.md")
	if err := os.WriteFile(pinsFile, []byte(table), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "x", "Dockerfile"), []byte("FROM "+from+" AS build\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := check(dir, pinsFile)
	return strings.Join(got, "\n"), err
}

func TestDockerfileImageComesFromItsSource(t *testing.T) {
	const want = "must be mirror.example.test/golang:1.2.3-a@sha256:" + hexA
	for from, problem := range map[string]string{
		"mirror.example.test/golang:1.2.3-a@sha256:" + hexA:    "",
		"mirror.example.test/golang:1.2.3-a@sha256:" + hexB:    want,
		"mirror.example.test/golang:1.2.3-a":                   want,
		"golang:1.2.3-a":                                       want,
		"docker.io/library/golang:1.2.3-a@sha256:" + hexA:      want,
		"mirror.example.test/golang:9.9.9@sha256:" + hexA:      "no row for golang:9.9.9",
		"elsewhere.example.test/golang:1.2.3-a@sha256:" + hexA: "has no row in docs/pins.md",
		"mirror.example.test/golang:1.2.3-b@sha256:" + hexB:    "docs/pins.md pins", // right copy, wrong directory
	} {
		got, err := checkWith(t, srcTable, from)
		if err != nil {
			t.Fatal(err)
		}
		if (problem == "") != (got == "") || !strings.Contains(got, problem) {
			t.Errorf("FROM %s: got %q, want %q", from, got, problem)
		}
	}
}

// TICK-1854: ECR Public refuses downloads per IP address, so an image from it
// has a second source, held to the row's one digest.
func TestECRPublicImageHasASecondSource(t *testing.T) {
	ecr := strings.ReplaceAll(srcTable, "mirror.example.test", "public.ecr.aws/docker/library")
	const from, want = "public.ecr.aws/docker/library/golang:1.2.3-a@sha256:" + hexA, "image sources row golang:1.2.3-b: public.ecr.aws needs a second source"
	if got, err := checkWith(t, ecr, from); err != nil || !strings.Contains(got, want) {
		t.Errorf("one source: got %q, %v, want %q", got, err, want)
	}
	both := strings.Replace(ecr, "`public.ecr.aws/docker/library/golang` |\n\n", "`public.ecr.aws/docker/library/golang`, `docker.io/library/golang` |\n\n", 1)
	if got, err := checkWith(t, both, from); err != nil || got != "" {
		t.Errorf("two sources: got %q, %v, want no problem", got, err)
	}
	twice := strings.Replace(both, "docker.io/library/golang` |\n\n", "public.ecr.aws/other/golang` |\n\n", 1)
	if got, err := checkWith(t, twice, from); err != nil || !strings.Contains(got, want) {
		t.Errorf("ECR Public twice: got %q, %v, want %q", got, err, want)
	}
	noRow := strings.Replace(both, "| 1.2.3-a @x, 1.2.3-b @y |", "| 1.2.3-a @x, 1.2.3-b @y |\n| `public.ecr.aws/z/tool` | 1.0.0 |", 1)
	if got, err := checkWith(t, noRow, "public.ecr.aws/z/tool:1.0.0@sha256:"+hexA); err != nil || !strings.Contains(got, "has no Image sources row") {
		t.Errorf("no row: got %q, %v", got, err)
	}
	for name, src := range map[string]string{"a digest": "docker.io/library/golang@sha256:" + hexB, "a tag": "docker.io/library/golang:1"} {
		table := strings.Replace(both, "docker.io/library/golang` |\n\n", src+"` |\n\n", 1)
		if _, err := checkWith(t, table, from); err == nil || !strings.Contains(err.Error(), "is not a repository") {
			t.Errorf("a source with %s of its own: got %v, want an error", name, err)
		}
	}
}

func TestImageSourcesRowMatchesImages(t *testing.T) {
	ok := "mirror.example.test/golang:1.2.3-a@sha256:" + hexA
	bumped := strings.Replace(srcTable, "1.2.3-b @y", "1.2.4-b @y", 1)
	if got, err := checkWith(t, bumped, ok); err != nil || !strings.Contains(got, "image sources row golang:1.2.3-b") {
		t.Errorf("a bump of Images alone: got %q, %v", got, err)
	}
	for name, table := range map[string]string{
		"short digest": strings.Replace(srcTable, hexA, "abc", 1),
		"no source":    strings.Replace(srcTable, "| `mirror.example.test/golang` |", "| none |", 1),
		"no tag":       strings.Replace(srcTable, "`golang:1.2.3-b`", "`golang`", 1),
	} {
		if _, err := checkWith(t, table, ok); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
