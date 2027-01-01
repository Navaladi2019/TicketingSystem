// Package settings holds which model does each AI job of a tenant, whether the
// tenant uses AI at all, and the models the installation itself offers
// (ADR-012 D7, D-13-21, D-13-22).
package settings

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/strictyaml"
)

// RoleTriage is the job of the triage agent.
const RoleTriage = "triage"

// Roles returns the jobs a model can be set for.
func Roles() []string { return []string{RoleTriage} }

const (
	maxModelName = 256  // characters, as ai_model_config allows
	maxURL       = 2048 // characters, as ai_model_config allows
)

// ErrInstallationModel means the installation no longer offers the model, or
// now runs it in another region.
var ErrInstallationModel = errors.New("ai settings: the installation does not offer this model in this region")

// Installation is what the operator configured for every tenant: the regions
// that exist, the models anyone may use and the billing currency. nava-core and
// nava-worker read the same file.
type Installation struct {
	currency string
	regions  []string
	models   []installationModel
}

// InstallationModel is what a tenant may know of a model of the installation.
type InstallationModel struct {
	Name string
	// Region is empty when the operator stated none.
	Region string
}

type installationModel struct {
	Name        string `yaml:"name"`
	Region      string `yaml:"region"`
	Address     string `yaml:"address"`
	Model       string `yaml:"model"`
	PriceInput  price  `yaml:"price_input_micros"`
	PriceOutput price  `yaml:"price_output_micros"`
}

// price is a price in the file. The library would cut 0.40 off to 0, which is
// free, when it fills an int64.
type price struct {
	micros *int64 // nil when none is stated
	bad    bool   // stated, but not a whole number
}

// UnmarshalYAML never fails: ParseInstallation names the entry of a bad price.
func (p *price) UnmarshalYAML(n *yaml.Node) error {
	v, err := strconv.ParseInt(n.Value, 10, 64)
	*p = price{micros: &v, bad: err != nil || n.ShortTag() != "!!int"}
	return nil
}

// LoadInstallation reads the file of NAVA_AI_CONFIG_FILE. No path is an
// installation that offers nothing.
func LoadInstallation(path string) (*Installation, error) {
	if path == "" {
		return &Installation{}, nil
	}
	data, err := os.ReadFile(path) //nolint:gosec // G304: the operator configures the path
	if err != nil {
		return nil, fmt.Errorf("config: NAVA_AI_CONFIG_FILE: %w", err)
	}
	in, err := ParseInstallation(data)
	if err != nil {
		return nil, fmt.Errorf("config: NAVA_AI_CONFIG_FILE: %s: %w", path, err)
	}
	return in, nil
}

// ParseInstallation reads and checks the configuration. Its error names every
// wrong entry, and never shows a value or an unknown field's name from the file.
func ParseInstallation(data []byte) (*Installation, error) {
	var f struct {
		Currency string `yaml:"currency"`
		// Pointers, because the library leaves an empty entry out otherwise.
		Regions []*string            `yaml:"regions"`
		Models  []*installationModel `yaml:"installation_models"`
	}
	if err := strictyaml.Decode(data, &f); err != nil && !errors.Is(err, io.EOF) {
		return nil, withoutValues(err)
	}
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	if f.Currency != "" && !regexp.MustCompile(`^[A-Z]{3}$`).MatchString(f.Currency) {
		bad("currency: must be an ISO 4217 code, such as EUR")
	}
	region := regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`) // as ai_model_config allows
	in := &Installation{currency: f.Currency}
	for i, entry := range f.Regions {
		if entry == nil {
			bad("regions[%d]: is empty", i)
			continue
		}
		r := *entry
		switch {
		case !region.MatchString(r):
			bad("regions[%d]: must be 1 to 63 of a-z, 0-9 and -, and not start with -", i)
		case slices.Contains(in.regions, r):
			bad("regions[%d]: is used twice", i)
		}
		in.regions = append(in.regions, r)
	}
	name := regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)
	for i, entry := range f.Models {
		at := fmt.Sprintf("installation_models[%d]", i)
		if entry == nil {
			bad("%s: is empty", at)
			continue
		}
		m := *entry
		_, twice := in.find(m.Name)
		switch {
		case !name.MatchString(m.Name):
			bad("%s.name: must be 1 to 63 of a-z, 0-9, '.', '_' and -, and start with a letter or digit", at)
		case twice:
			bad("%s.name: is used twice", at)
		}
		in.models = append(in.models, m)
		if m.Region != "" && !slices.Contains(in.regions, m.Region) {
			bad("%s.region: is not in regions", at)
		}
		if _, ok := parseBaseURL(m.Address); !ok {
			bad("%s.address: must be an http or https URL with a valid port, if any, and without credentials, query or fragment", at)
		}
		if n := utf8.RuneCountInString(m.Model); n == 0 || n > maxModelName {
			bad("%s.model: must be 1 to %d characters", at, maxModelName)
		}
		for _, p := range []struct {
			field string
			price price
		}{{"price_input_micros", m.PriceInput}, {"price_output_micros", m.PriceOutput}} {
			if p.price.bad || p.price.micros != nil && !priceInRange(*p.price.micros) {
				bad("%s.%s: must be a whole number from 0 to %d", at, p.field, int64(model.MaxPrice))
			}
		}
		if (m.PriceInput.micros == nil) != (m.PriceOutput.micros == nil) {
			bad("%s: set both prices or neither", at)
		}
		if (m.PriceInput.micros != nil || m.PriceOutput.micros != nil) && f.Currency == "" {
			bad("%s: a price needs a currency", at)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return in, nil
}

// withoutValues says what the YAML library found and on which line. Its own
// text can quote anything from the file, such as an address.
func withoutValues(err error) error {
	const twoDocuments = "decode yaml: more than one document"
	if err.Error() == twoDocuments {
		return err
	}
	line := func(s string) string { return regexp.MustCompile(`^line \d+: `).FindString(s) }
	types, ok := errors.AsType[*yaml.TypeError](err)
	if !ok {
		s := strings.TrimPrefix(strings.TrimPrefix(err.Error(), "decode yaml: "), "yaml: ")
		return errors.New(line(s) + "not valid YAML")
	}
	var errs []error
	for _, s := range types.Errors {
		what := "a value of the wrong type"
		switch at := line(s); {
		case strings.HasPrefix(s, at+"field "):
			what = "unknown field"
		case strings.HasPrefix(s, at+"mapping key "):
			what = "a field is set twice"
		}
		errs = append(errs, errors.New(line(s)+what))
	}
	return errors.Join(errs...)
}

func priceInRange(p int64) bool { return p >= 0 && p <= model.MaxPrice }

// parseBaseURL refuses what the model adapter would refuse, whatever the host,
// and a port that cannot exist.
func parseBaseURL(s string) (*url.URL, bool) {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
		!validPort(u.Port()) || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || utf8.RuneCountInString(s) > maxURL {
		return nil, false
	}
	return u, true
}

// validPort accepts no port, which is the scheme's own.
func validPort(s string) bool {
	n, err := strconv.ParseUint(s, 10, 16)
	return s == "" || err == nil && n > 0
}

// Currency is the installation's ISO 4217 currency, or empty.
func (in *Installation) Currency() string { return in.currency }

// Regions returns the regions a tenant may name.
func (in *Installation) Regions() []string { return slices.Clone(in.regions) }

// Models returns the installation's models, without what a tenant must not see.
func (in *Installation) Models() []InstallationModel {
	var out []InstallationModel
	for _, m := range in.models {
		out = append(out, InstallationModel{Name: m.Name, Region: m.Region})
	}
	return out
}

func (in *Installation) find(name string) (installationModel, bool) {
	i := slices.IndexFunc(in.models, func(m installationModel) bool { return m.Name == name })
	if i < 0 {
		return installationModel{}, false
	}
	return in.models[i], true
}

// Model returns the installation model with the name, or ErrInstallationModel
// when it is gone or its region is not the one a model version stored. A run
// calls it before every model call, so that an operator's change of the
// configuration never moves a running agent to another place.
func (in *Installation) Model(name, region string) (model.ModelRef, error) {
	m, ok := in.find(name)
	if !ok || m.Region != region {
		return model.ModelRef{}, ErrInstallationModel
	}
	ref := model.ModelRef{Origin: model.OriginInstallation, BaseURL: m.Address, Name: m.Model}
	if m.PriceInput.micros != nil {
		ref.Price = &model.Price{Input: *m.PriceInput.micros, Output: *m.PriceOutput.micros}
	}
	return ref, nil
}
