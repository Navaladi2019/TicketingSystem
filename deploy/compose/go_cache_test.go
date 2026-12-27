package compose

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TICK-1890: main saves each job's Go cache at most once a day per go.sum and
// go.mod (a new Go version can leave go.sum as it was, and the old build cache
// is useless to it).
// With a key per commit every push wrote a new set of about 6.7 GB, and
// GitHub, which keeps 10 GB, evicted entries still in use.
func TestGoCachesAreSavedOnceADay(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct {
			Needs any `yaml:"needs"`
			Steps []struct {
				ID   string            `yaml:"id"`
				Uses string            `yaml:"uses"`
				If   string            `yaml:"if"`
				With map[string]string `yaml:"with"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	const mods = "-${{ hashFiles('**/go.sum', '**/go.mod') }}-"
	const day = mods + "${{ needs.runner.outputs.cache_day }}"
	saves := 0
	for name, job := range wf.Jobs {
		// story-branches also runs without the runner job (every 6 hours), and
		// its cache is 12 MB.
		if name == "story-branches" {
			continue
		}
		restored := "" // the key of the job's step with id go-cache
		for _, s := range job.Steps {
			key := s.With["key"]
			if !strings.HasPrefix(s.Uses, "actions/cache") {
				continue
			}
			save := strings.HasPrefix(s.Uses, "actions/cache/save@")
			switch {
			case save && key == "${{ steps.go-cache.outputs.cache-primary-key }}":
				saves++
				if restored == "" {
					t.Errorf("%s saves a Go cache without a restore step go-cache before it", name)
				}
				if !strings.Contains(s.If, "steps.go-cache.outputs.cache-hit != 'true'") {
					t.Errorf("%s saves its Go cache again when today's exists: if: %s", name, s.If)
				}
			case strings.HasPrefix(key, "go-"):
				if save {
					t.Errorf("%s saves a Go cache under a key of its own: %s", name, key)
				}
				// An empty day would be one key for ever.
				needs, _ := job.Needs.([]any)
				if !strings.HasSuffix(key, day) || job.Needs != "runner" && !slices.Contains(needs, any("runner")) {
					t.Errorf("%s: Go cache key %s, want it to end in the modules' hash and the runner job's day", name, key)
				}
				if first, _, _ := strings.Cut(s.With["restore-keys"], "\n"); first != strings.TrimSuffix(key, day)+mods {
					t.Errorf("%s: first restore key %q, want the newest day's for the same modules", name, first)
				}
				if s.ID == "go-cache" {
					restored = key
				}
			}
		}
	}
	// changes, lint, unit, temporal-server, integration, commit-check-budget, stack.
	if saves != 7 {
		t.Errorf("%d jobs save a Go cache, want 7", saves)
	}
}
