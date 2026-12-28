package compose

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The outage alerts' settings (ADR-027 D7, TICK-1804). What the rules do is
// tested with promtool and amtool in internal/audit/lineage.

const (
	prometheusYML   = "prometheus/prometheus.yml"
	relayRules      = "prometheus/rules/relay.yml"
	relayPod2Rules  = "prometheus/tests/relay_pod2_rules.yml"
	alertmanagerYML = "alertmanager/alertmanager.yml"
)

type podName struct{ environment, pod string }

type alertRule struct {
	Alert       string            `yaml:"alert"`
	Expr        string            `yaml:"expr"`
	For         string            `yaml:"for"`
	Labels      map[string]string `yaml:"labels"`
	Annotations map[string]string `yaml:"annotations"`
}

func readYAML(t *testing.T, file string, into any) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, into); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
}

func alertRules(t *testing.T, file string) []alertRule {
	t.Helper()
	var doc struct {
		Groups []struct {
			Rules []alertRule `yaml:"rules"`
		} `yaml:"groups"`
	}
	readYAML(t, file, &doc)
	var rules []alertRule
	for _, g := range doc.Groups {
		rules = append(rules, g.Rules...)
	}
	return rules
}

func checkDownRules(t *testing.T, file string) []alertRule {
	t.Helper()
	return slices.DeleteFunc(alertRules(t, file), func(r alertRule) bool { return r.Alert != "RelayCheckDown" })
}

// scrapedPods is every environment and pod prometheus.yml puts on a target. A
// target without both labels fails: its alerts could not name where they are.
func scrapedPods(t *testing.T) []podName {
	t.Helper()
	var cfg struct {
		ScrapeConfigs []struct {
			StaticConfigs []struct {
				Targets []string          `yaml:"targets"`
				Labels  map[string]string `yaml:"labels"`
			} `yaml:"static_configs"`
		} `yaml:"scrape_configs"`
	}
	readYAML(t, prometheusYML, &cfg)
	var pods []podName
	for _, s := range cfg.ScrapeConfigs {
		for _, c := range s.StaticConfigs {
			p := podName{c.Labels["environment"], c.Labels["pod"]}
			if p.environment == "" || p.pod == "" {
				t.Errorf("%s: targets %v have labels %v, want environment and pod", prometheusYML, c.Targets, c.Labels)
				continue
			}
			if !slices.Contains(pods, p) {
				pods = append(pods, p)
			}
			for _, target := range c.Targets {
				isRelay := strings.HasPrefix(target, "nava-relay")
				if isRelay != (c.Labels["service"] == "nava-relay") {
					t.Errorf("%s: target %s has service %q; the relay's targets, and no others, are nava-relay", prometheusYML, target, c.Labels["service"])
				}
			}
		}
	}
	if len(pods) == 0 {
		t.Fatalf("%s names no pod", prometheusYML)
	}
	return pods
}

// watches reports whether r fires when any of the three gauges is missing in p.
func watches(r alertRule, p podName) bool {
	for _, gauge := range []string{
		"outbox_relay_last_poll_timestamp_seconds",
		"outbox_relay_oldest_due_seconds",
		"outbox_relay_oldest_retrying_seconds",
	} {
		want := `absent(` + gauge + `{environment="` + p.environment + `",pod="` + p.pod + `"})`
		if !strings.Contains(strings.ReplaceAll(r.Expr, " ", ""), want) {
			return false
		}
	}
	return true
}

// D-27-6: RelayCheckDown is written by hand for each pod, because a removed
// relay leaves no series to compare. A pod without its rule would go unwatched.
func TestEveryPodHasARelayCheckDownRule(t *testing.T) {
	t.Parallel()
	rules := checkDownRules(t, relayRules)
	watched := func(p podName) bool {
		return slices.ContainsFunc(rules, func(r alertRule) bool { return watches(r, p) })
	}
	for _, p := range scrapedPods(t) {
		if !watched(p) {
			t.Errorf("%s has environment %q, pod %q, but %s has no RelayCheckDown rule for it", prometheusYML, p.environment, p.pod, relayRules)
		}
	}
	if watched(podName{"dev", "pod-without-a-rule"}) {
		t.Error("a pod nobody wrote a rule for passes this check")
	}
}

// The promtool test needs a RelayCheckDown for a second pod. The copy must stay
// the real rule with only the pod changed, or the test proves nothing about it.
func TestRelayCheckDownPod2Copy(t *testing.T) {
	t.Parallel()
	first, second := checkDownRules(t, relayRules), checkDownRules(t, relayPod2Rules)
	if len(first) != 1 || len(second) != 1 {
		t.Fatalf("RelayCheckDown rules: %d in %s, %d in %s; want 1 and 1", len(first), relayRules, len(second), relayPod2Rules)
	}
	text := func(r alertRule) string {
		b, err := yaml.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got, want := text(second[0]), strings.ReplaceAll(text(first[0]), "pod1", "pod2"); got != want {
		t.Errorf("%s:\n%s\nwant %s's rule for pod2:\n%s", relayPod2Rules, got, relayRules, want)
	}
}

// Every alert names the page that says what to do, and the page has a part for it.
func TestOutageAlertsNameTheirRunbook(t *testing.T) {
	t.Parallel()
	const page = "docs/operator/temporal-outage.md"
	raw, err := os.ReadFile("../../" + page)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range alertRules(t, relayRules) {
		if r.Annotations["runbook"] != page || r.Annotations["summary"] == "" || r.Annotations["description"] == "" {
			t.Errorf("%s: annotations %v, want a summary, a description and runbook %s", r.Alert, r.Annotations, page)
		}
		if !regexp.MustCompile("(?m)^### `" + r.Alert + "`\r?$").Match(raw) {
			t.Errorf("%s has no part for %s", page, r.Alert)
		}
	}
}

// D7 and D-27-5: one receiver, two people, the end of an alert is emailed too,
// and critical alerts repeat every 4 h, warnings and the monthly test every 24 h.
func TestAlertmanagerTellsTwoPeople(t *testing.T) {
	t.Parallel()
	type route struct {
		Receiver       string   `yaml:"receiver"`
		Matchers       []string `yaml:"matchers"`
		GroupBy        []string `yaml:"group_by"`
		GroupWait      string   `yaml:"group_wait"`
		RepeatInterval string   `yaml:"repeat_interval"`
		Routes         []route  `yaml:"routes"`
	}
	var cfg struct {
		Global    map[string]any `yaml:"global"`
		Route     route          `yaml:"route"`
		Receivers []struct {
			Name         string `yaml:"name"`
			EmailConfigs []struct {
				To           string `yaml:"to"`
				SendResolved bool   `yaml:"send_resolved"`
			} `yaml:"email_configs"`
		} `yaml:"receivers"`
	}
	readYAML(t, alertmanagerYML, &cfg)
	if len(cfg.Receivers) != 1 || cfg.Receivers[0].Name != cfg.Route.Receiver {
		t.Fatalf("receivers %+v, want one, the route's %q", cfg.Receivers, cfg.Route.Receiver)
	}
	var to []string
	for _, e := range cfg.Receivers[0].EmailConfigs {
		to = append(to, e.To)
		if !e.SendResolved {
			t.Errorf("%s is not told when an alert ends", e.To)
		}
	}
	if want := []string{"alerts-1@nava.test", "alerts-2@nava.test"}; !slices.Equal(to, want) {
		t.Errorf("emails go to %v, want %v", to, want)
	}
	if want := []string{"alertname", "environment", "pod"}; !slices.Equal(cfg.Route.GroupBy, want) || cfg.Route.GroupWait != "30s" {
		t.Errorf("grouped by %v after %s, want %v after 30s", cfg.Route.GroupBy, cfg.Route.GroupWait, want)
	}
	repeat := map[string]string{}
	for _, r := range cfg.Route.Routes {
		repeat[strings.Join(r.Matchers, ",")] = r.RepeatInterval
	}
	for matcher, want := range map[string]string{`severity="critical"`: "4h", `severity="warning"`: "24h", `severity="test"`: "24h"} {
		if repeat[matcher] != want {
			t.Errorf("%s repeats every %q, want %s", matcher, repeat[matcher], want)
		}
	}
	for k := range cfg.Global {
		if strings.Contains(k, "password") || strings.Contains(k, "secret") {
			t.Errorf("%s sets %s; the repository holds no mail password", alertmanagerYML, k)
		}
	}
}
