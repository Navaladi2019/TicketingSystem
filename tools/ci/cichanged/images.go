package main

import (
	"encoding/json"
	"fmt"
	"path"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Image build modes for the stack job (TICK-628), printed by -images.
const (
	// imagesReal: make image-ci builds the real Dockerfiles, as main does.
	imagesReal = "real"
	// imagesThin: make ci-binaries, then make image-ci IMAGE_THIN=1
	// (deploy/compose/Dockerfile.ci over the host-built binaries).
	imagesThin = "thin"
)

// fileReader reads a file at one side of the change; a nil slice and no
// error is a file that does not exist there.
type fileReader func(file string) ([]byte, error)

// imageBuildFiles are the recipe and scripts of make image-ci. A thin run skips
// part of what they do, such as fetching the Go and Node base images.
var imageBuildFiles = []string{
	"make/stack.mk",
	"scripts/ci/base-sources.sh",
	"scripts/ci/fetch-base-images.sh",
	"scripts/ci/retry-registry.sh",
}

// classifyImages returns real when a change touches what the real image
// build depends on and the thin CI images skip: a Dockerfile under deploy/,
// Dockerfile.ci itself, imageBuildFiles, .dockerignore, go.mod or go.sum, the
// npm workspaces' package files, or the build: block of a compose file service. Anything else
// keeps the thin images: the Go sources the binaries come from are built
// either way. AR-TICK-628-01 is the
// risk this rule bounds.
func classifyImages(files []string, base, head fileReader) (string, []string) {
	mode := imagesThin
	var reasons []string
	for _, f := range files {
		real, why := fileNeedsRealImages(f, base, head)
		if real {
			mode = imagesReal
			reasons = append(reasons, fmt.Sprintf("%s: images real (%s)", f, why))
		}
	}
	if mode == imagesThin {
		reasons = append(reasons, "images thin: no change to a Dockerfile, make image-ci, .dockerignore, go.mod, go.sum, npm workspace package file or compose build: block")
	}
	return mode, reasons
}

func fileNeedsRealImages(f string, base, head fileReader) (bool, string) {
	switch {
	case f == "go.mod" || f == "go.sum":
		return true, "the module the real build stage downloads"
	case f == "package.json" || f == "package-lock.json":
		return true, "the npm workspaces the nava-core image builds"
	case path.Base(f) == "package.json":
		ws, err := isWorkspace(path.Dir(f), base, head)
		if err != nil {
			return true, "root package.json not readable (" + err.Error() + "), so assume it lists this workspace"
		}
		if ws {
			return true, "an npm workspace the nava-core image may build"
		}
	case f == ".dockerignore":
		return true, "the build context of every image"
	case slices.Contains(imageBuildFiles, f):
		return true, "how make image-ci builds the images"
	case f == "deploy/compose/Dockerfile.ci":
		return true, "the thin CI images' own Dockerfile"
	case strings.HasPrefix(f, "deploy/") && path.Base(f) == "Dockerfile":
		return true, "a real Dockerfile"
	case isComposeFile(f):
		changed, err := buildBlocksDiffer(f, base, head)
		if err != nil {
			return true, "compose file not readable as YAML (" + err.Error() + "), so assume its build: blocks changed"
		}
		if changed {
			return true, "a compose build: block changed"
		}
	}
	return false, ""
}

// isWorkspace reports whether the root package.json of either side lists dir
// as an npm workspace. The nava-core Dockerfile copies the workspaces one by
// one; the thin images build from the runner's checkout, which has them all.
func isWorkspace(dir string, base, head fileReader) (bool, error) {
	for _, read := range []fileReader{base, head} {
		data, err := read("package.json")
		if err != nil {
			return false, err
		}
		if data == nil {
			continue
		}
		var root struct {
			Workspaces []string `json:"workspaces"`
		}
		if err := json.Unmarshal(data, &root); err != nil {
			return false, err
		}
		for _, w := range root.Workspaces {
			ok, err := path.Match(path.Clean(w), dir)
			if err != nil {
				return false, err
			}
			if ok {
				return true, nil
			}
		}
	}
	return false, nil
}

// isComposeFile is compose.yaml or a deploy/compose/*.yaml overlay.
func isComposeFile(f string) bool {
	return f == "compose.yaml" || (path.Dir(f) == "deploy/compose" && path.Ext(f) == ".yaml")
}

// buildBlocksDiffer compares services.<name>.build between the two sides. A
// file missing on one side counts as having no build blocks there.
func buildBlocksDiffer(f string, base, head fileReader) (bool, error) {
	a, err := buildBlocks(f, base)
	if err != nil {
		return false, err
	}
	b, err := buildBlocks(f, head)
	if err != nil {
		return false, err
	}
	return !reflect.DeepEqual(a, b), nil
}

func buildBlocks(f string, read fileReader) (map[string]any, error) {
	data, err := read(f)
	if err != nil || data == nil {
		return map[string]any{}, err
	}
	var doc struct {
		Services map[string]map[string]any `yaml:"services"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	out := map[string]any{}
	for name, svc := range doc.Services {
		if b, ok := svc["build"]; ok {
			out[name] = b
		}
	}
	return out, nil
}
