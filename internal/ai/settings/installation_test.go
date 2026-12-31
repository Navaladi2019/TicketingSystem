package settings_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
)

const valid = `
currency: EUR
regions: [eu-central, us-east]
installation_models:
  - name: standard
    region: eu-central
    address: http://vllm.internal:8000/v1
    model: qwen3-32b
    price_input_micros: 400000
    price_output_micros: 0
  - name: plain
    address: https://models.example.com/v1
    model: other
`

func TestParseInstallation(t *testing.T) {
	t.Parallel()
	in, err := settings.ParseInstallation([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	if in.Currency() != "EUR" || !slices.Equal(in.Regions(), []string{"eu-central", "us-east"}) {
		t.Errorf("currency %q, regions %v", in.Currency(), in.Regions())
	}
	if got := in.Models(); !slices.Equal(got, []settings.InstallationModel{{Name: "standard", Region: "eu-central"}, {Name: "plain"}}) {
		t.Errorf("models = %+v", got)
	}
	ref, err := in.Model("standard", "eu-central")
	if err != nil || ref.Origin != model.OriginInstallation || ref.BaseURL != "http://vllm.internal:8000/v1" || ref.Name != "qwen3-32b" ||
		ref.Price == nil || *ref.Price != (model.Price{Input: 400_000}) {
		t.Errorf("standard = %+v, %v", ref, err)
	}
	if ref, err := in.Model("plain", ""); err != nil || ref.Price != nil {
		t.Errorf("plain = %+v, %v; want no price", ref, err)
	}
	// A model that is gone or runs elsewhere is refused, never replaced.
	for _, c := range [][2]string{{"gone", ""}, {"standard", "us-east"}, {"standard", ""}, {"plain", "eu-central"}} {
		if _, err := in.Model(c[0], c[1]); !errors.Is(err, settings.ErrInstallationModel) {
			t.Errorf("Model(%q, %q) = %v, want ErrInstallationModel", c[0], c[1], err)
		}
	}
}

func TestParseInstallationEmpty(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"", "# nothing yet\n", "regions: []\ninstallation_models: []\n"} {
		in, err := settings.ParseInstallation([]byte(s))
		if err != nil || in.Currency() != "" || len(in.Regions()) != 0 || len(in.Models()) != 0 {
			t.Errorf("%q = %+v, %v", s, in, err)
		}
	}
}

// A price left empty is unknown, as if it were left out.
func TestParseInstallationEmptyPrice(t *testing.T) {
	t.Parallel()
	in, err := settings.ParseInstallation([]byte("installation_models:\n  - name: a\n    address: https://m.example.com:8443/v1\n    model: x\n    price_input_micros:\n    price_output_micros: null\n"))
	if err != nil {
		t.Fatal(err)
	}
	if ref, err := in.Model("a", ""); err != nil || ref.Price != nil {
		t.Errorf("model = %+v, %v; want no price", ref, err)
	}
}

func TestParseInstallationRefuses(t *testing.T) {
	t.Parallel()
	const m = "installation_models:\n  - {name: a, address: 'https://m.example.com/v1', model: x"
	for name, c := range map[string]struct{ yaml, want string }{
		"name twice":         {"installation_models:\n  - {name: a, address: 'https://m.example.com', model: x}\n  - {name: a, address: 'https://n.example.com', model: y}\n", "installation_models[1].name: is used twice"},
		"region not listed":  {"regions: [eu]\n" + m + ", region: us}", "installation_models[0].region: is not in regions"},
		"region twice":       {"regions: [eu, eu]", "regions[1]: is used twice"},
		"region format":      {"regions: [EU West]", "regions[0]: "},
		"name format":        {"installation_models: [{name: 'a b', address: 'https://m.example.com', model: x}]", "installation_models[0].name: "},
		"no name":            {"installation_models: [{address: 'https://m.example.com', model: x}]", "installation_models[0].name: "},
		"no address":         {"installation_models: [{name: a, model: x}]", "installation_models[0].address: "},
		"address scheme":     {"installation_models: [{name: a, address: 'ftp://hidden-host', model: x}]", "installation_models[0].address: "},
		"address with key":   {"installation_models: [{name: a, address: 'https://u:hidden@h', model: x}]", "installation_models[0].address: "},
		"address with query": {"installation_models: [{name: a, address: 'https://h/v1?key=hidden', model: x}]", "installation_models[0].address: "},
		"no model":           {"installation_models: [{name: a, address: 'https://m.example.com'}]", "installation_models[0].model: "},
		"one price":          {"currency: EUR\n" + m + ", price_input_micros: 1}", "installation_models[0]: set both prices or neither"},
		"negative price":     {"currency: EUR\n" + m + ", price_input_micros: -1, price_output_micros: 1}", "installation_models[0].price_input_micros: must be a whole number from 0 to 1000000000"},
		"price too high":     {"currency: EUR\n" + m + ", price_input_micros: 1, price_output_micros: 1000000001}", "installation_models[0].price_output_micros: must be a whole number from 0 to 1000000000"},
		"no currency":        {m + ", price_input_micros: 1, price_output_micros: 1}", "installation_models[0]: a price needs a currency"},
		"currency format":    {"currency: euro", "currency: "},
		"unknown field":      {"installation_models: [{name: a, key: hidden}]", "line 1: unknown field"},
		"price 0.40":         {"currency: EUR\n" + m + ", price_input_micros: 0.40, price_output_micros: 1}", "installation_models[0].price_input_micros: must be a whole number"},
		"price 1.5":          {"currency: EUR\n" + m + ", price_input_micros: 1, price_output_micros: 1.5}", "installation_models[0].price_output_micros: must be a whole number"},
		"price -0.5":         {"currency: EUR\n" + m + ", price_input_micros: -0.5, price_output_micros: 1}", "installation_models[0].price_input_micros: must be a whole number"},
		"price 1.0":          {"currency: EUR\n" + m + ", price_input_micros: 1.0, price_output_micros: 1}", "installation_models[0].price_input_micros: must be a whole number"},
		"price is text":      {"currency: EUR\n" + m + ", price_input_micros: hidden, price_output_micros: 1}", "installation_models[0].price_input_micros: must be a whole number"},
		"price is a list":    {"currency: EUR\n" + m + ", price_input_micros: [hidden], price_output_micros: 1}", "installation_models[0].price_input_micros: must be a whole number"},
		"price is huge":      {"currency: EUR\n" + m + ", price_input_micros: 99999999999999999999, price_output_micros: 1}", "installation_models[0].price_input_micros: must be a whole number"},
		"empty region":       {"regions: [null, eu]", "regions[0]: is empty"},
		"blank region":       {"regions:\n  - eu\n  -\n", "regions[1]: is empty"},
		"empty model":        {"installation_models: [null]", "installation_models[0]: is empty"},
		"port too high":      {"installation_models: [{name: a, model: x, address: 'http://hidden:99999/v1'}]", "installation_models[0].address: "},
		"port 0":             {"installation_models: [{name: a, model: x, address: 'http://hidden:0/v1'}]", "installation_models[0].address: "},
		"wrong type":         {"regions: hidden", "line 1: a value of the wrong type"},
		"value in backticks": {"regions: 'a`hidden`hidden'", "line 1: a value of the wrong type"},
		"field set twice":    {"installation_models: [{name: a, hidden: 1, hidden: 2}]", "line 1: "},
		"unknown alias":      {"installation_models: [{name: a, address: *hidden-host}]", "not valid YAML"},
		"alias with a line":  {"currency: *hidden-line-7", "not valid YAML"},
		"misplaced address":  {"installation_models: [{name: a, 'http://hidden/v1': x}]", "line 1: unknown field"},
		"malformed":          {"regions: [eu\nhidden: {", "not valid YAML"},
		"two documents":      {"regions: [eu]\n---\nhidden: 1\n", "more than one document"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := settings.ParseInstallation([]byte(c.yaml))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error = %v, want containing %q", err, c.want)
			}
			if strings.Contains(err.Error(), "hidden") {
				t.Errorf("error shows a value that may be secret: %v", err)
			}
		})
	}
}

// Every wrong entry is named at once.
func TestParseInstallationReportsAll(t *testing.T) {
	t.Parallel()
	_, err := settings.ParseInstallation([]byte("currency: euro\nregions: [EU]\n"))
	if err == nil || !strings.Contains(err.Error(), "currency") || !strings.Contains(err.Error(), "regions[0]") {
		t.Errorf("error = %v, want both", err)
	}
}

func TestLoadInstallation(t *testing.T) {
	t.Parallel()
	if in, err := settings.LoadInstallation(""); err != nil || len(in.Models()) != 0 {
		t.Errorf("no file = %+v, %v", in, err)
	}
	path := filepath.Join(t.TempDir(), "ai.yaml")
	if _, err := settings.LoadInstallation(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file: %v", err)
	}
	if err := os.WriteFile(path, []byte(valid), 0o600); err != nil {
		t.Fatal(err)
	}
	if in, err := settings.LoadInstallation(path); err != nil || len(in.Models()) != 2 {
		t.Errorf("file = %+v, %v", in, err)
	}
	if err := os.WriteFile(path, []byte("currency: euro"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.LoadInstallation(path); err == nil || !strings.Contains(err.Error(), "NAVA_AI_CONFIG_FILE") {
		t.Errorf("bad file: %v, want the setting named", err)
	}
}
