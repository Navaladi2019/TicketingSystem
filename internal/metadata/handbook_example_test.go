package metadata_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// TestHandbookIncidentExamplePublishesOverTemplate: the handbook tour and S28.9
// publish docs/handbook/examples/incident.json as version 2 of the seeded
// incident type, so a template change the example misses breaks both (TICK-1518).
func TestHandbookIncidentExamplePublishesOverTemplate(t *testing.T) {
	raw, err := os.ReadFile("../../docs/handbook/examples/incident.json")
	if err != nil {
		t.Fatal(err)
	}
	var example struct {
		Key          string              `json:"key"`
		NumberPrefix string              `json:"number_prefix"`
		Definition   metadata.Definition `json:"definition"`
	}
	if err := json.Unmarshal(raw, &example); err != nil {
		t.Fatal(err)
	}
	example.Definition.Key, example.Definition.NumberPrefix = example.Key, example.NumberPrefix
	template, err := metadata.Template(example.Key)
	if err != nil {
		t.Fatal(err)
	}
	compat, paths, err := metadata.Classify(mustCompile(t, template), mustCompile(t, example.Definition))
	if err != nil {
		t.Fatal(err)
	}
	if compat == metadata.Breaking {
		t.Errorf("the example is a breaking change over the template, at %v", paths)
	}
}
