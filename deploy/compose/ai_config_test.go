package compose

import (
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
)

// TICK-1351: nava-core decides which AI model can be saved and nava-worker which
// can run, so both must read the same valid file. The acceptance kit of S37
// needs two regions, a model in each, and one model without a price.
func TestAIConfigOfTheStack(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("..", "..", "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Services map[string]struct {
			Environment map[string]string `yaml:"environment"`
			Volumes     []string          `yaml:"volumes"`
			Ports       []string          `yaml:"ports"`
			Networks    any               `yaml:"networks"` // a list or a map
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"nava-core", "nava-worker"} {
		s := c.Services[name]
		path := s.Environment["NAVA_AI_CONFIG_FILE"]
		if path == "" || !slices.Contains(s.Volumes, "./deploy/compose/ai/ai.yaml:"+path+":ro") {
			t.Errorf("%s: NAVA_AI_CONFIG_FILE is %q, want the read-only mount of ai/ai.yaml", name, path)
		}
	}

	in, err := settings.LoadInstallation(filepath.Join("ai", "ai.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var regions []string
	priced := 0
	for _, m := range in.Models() {
		regions = append(regions, m.Region)
		ref, err := in.Model(m.Name, m.Region)
		if err != nil {
			t.Fatal(err)
		}
		if ref.Price != nil {
			priced++
		}
		u, err := url.Parse(ref.BaseURL)
		if err != nil {
			t.Fatal(err)
		}
		fake, ok := c.Services[u.Hostname()]
		if !ok || !strings.HasPrefix(u.Hostname(), "fake-") || len(fake.Ports) != 0 {
			t.Errorf("model %s is at %s, want a fake model service that publishes no port", m.Name, u.Host)
		}
		if !reflect.DeepEqual(fake.Networks, []any{"internal"}) {
			t.Errorf("%s is on the networks %v, want exactly [internal]", u.Hostname(), fake.Networks)
		}
	}
	if in.Currency() == "" || len(regions) != 2 || !slices.Equal(regions, in.Regions()) || priced != 1 {
		t.Errorf("currency %q, regions %q, models in %q, %d with a price; want a currency, a model in each of two regions, one with a price",
			in.Currency(), in.Regions(), regions, priced)
	}
}
