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
	"unicode/utf8"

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
	PriceInput  *int64 `yaml:"price_input_micros"`
	PriceOutput *int64 `yaml:"price_output_micros"`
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
// wrong entry, and never an address or a provider's model name.
func ParseInstallation(data []byte) (*Installation, error) {
	var f struct {
		Currency string              `yaml:"currency"`
		Regions  []string            `yaml:"regions"`
		Models   []installationModel `yaml:"installation_models"`
	}
	if err := strictyaml.Decode(data, &f); err != nil && !errors.Is(err, io.EOF) {
		// The library quotes a value of the wrong type in backticks.
		return nil, errors.New(regexp.MustCompile("(?s)`.*?`").ReplaceAllString(err.Error(), "value"))
	}
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	if f.Currency != "" && !regexp.MustCompile(`^[A-Z]{3}$`).MatchString(f.Currency) {
		bad("currency: must be an ISO 4217 code, such as EUR")
	}
	region := regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`) // as ai_model_config allows
	for i, r := range f.Regions {
		switch {
		case !region.MatchString(r):
			bad("regions[%d]: must be 1 to 63 of a-z, 0-9 and -, and not start with -", i)
		case slices.Contains(f.Regions[:i], r):
			bad("regions[%d]: %q is used twice", i, r)
		}
	}
	name := regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)
	for i, m := range f.Models {
		at := fmt.Sprintf("installation_models[%d]", i)
		switch {
		case !name.MatchString(m.Name):
			bad("%s.name: must be 1 to 63 of a-z, 0-9, '.', '_' and -, and start with a letter or digit", at)
		case slices.ContainsFunc(f.Models[:i], func(o installationModel) bool { return o.Name == m.Name }):
			bad("%s.name: %q is used twice", at, m.Name)
		}
		if m.Region != "" && !slices.Contains(f.Regions, m.Region) {
			bad("%s.region: is not in regions", at)
		}
		if _, ok := parseBaseURL(m.Address); !ok {
			bad("%s.address: must be an http or https URL without credentials, query or fragment", at)
		}
		if n := utf8.RuneCountInString(m.Model); n == 0 || n > maxModelName {
			bad("%s.model: must be 1 to %d characters", at, maxModelName)
		}
		for _, p := range []struct {
			field string
			value *int64
		}{{"price_input_micros", m.PriceInput}, {"price_output_micros", m.PriceOutput}} {
			if p.value != nil && !priceInRange(*p.value) {
				bad("%s.%s: must be 0 to %d", at, p.field, int64(model.MaxPrice))
			}
		}
		if (m.PriceInput == nil) != (m.PriceOutput == nil) {
			bad("%s: set both prices or neither", at)
		}
		if (m.PriceInput != nil || m.PriceOutput != nil) && f.Currency == "" {
			bad("%s: a price needs a currency", at)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return &Installation{currency: f.Currency, regions: f.Regions, models: f.Models}, nil
}

func priceInRange(p int64) bool { return p >= 0 && p <= model.MaxPrice }

// parseBaseURL refuses what the model adapter would refuse, whatever the host.
func parseBaseURL(s string) (*url.URL, bool) {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || utf8.RuneCountInString(s) > maxURL {
		return nil, false
	}
	return u, true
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
	if m.PriceInput != nil {
		ref.Price = &model.Price{Input: *m.PriceInput, Output: *m.PriceOutput}
	}
	return ref, nil
}
