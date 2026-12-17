package pullimages

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.yaml.in/yaml/v3"
)

// packages: write stays with jobs that run on main only.
func TestOnlyMainPublishes(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(repo, ".github", "workflows", "*.yml"))
	if err != nil || len(files) == 0 {
		t.Fatal("no workflows:", err)
	}
	var writers []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var wf struct {
			Jobs map[string]struct {
				If          string `yaml:"if"`
				Permissions any    `yaml:"permissions"`
			} `yaml:"jobs"`
		}
		if err := yaml.Unmarshal(b, &wf); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, name := range slices.Sorted(maps.Keys(wf.Jobs)) {
			p, _ := wf.Jobs[name].Permissions.(map[string]any)
			if p["packages"] != "write" {
				continue
			}
			writers = append(writers, filepath.Base(f)+":"+name)
			if wf.Jobs[name].If != "github.ref == 'refs/heads/main'" {
				t.Errorf("%s: job %s has packages: write and if: %q", f, name, wf.Jobs[name].If)
			}
		}
	}
	if want := []string{"prebuilt-images.yml:publish"}; !slices.Equal(writers, want) {
		t.Errorf("jobs with packages: write: %v, want %v", writers, want)
	}
}
