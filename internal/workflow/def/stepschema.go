package def

import (
	"encoding/json"
	"fmt"
	"strings"
)

// defsPrefix starts a reference inside schema.json.
const defsPrefix = "#/$defs/"

// StepSchema is the JSON Schema of one step of type t: $defs/<t>_step of
// schema.json, which stays the only copy, together with the $defs entries it
// refers to, so it stands alone.
func StepSchema(t StepType) (json.RawMessage, error) {
	var root struct {
		Schema string         `json:"$schema"`
		Defs   map[string]any `json:"$defs"`
	}
	if err := json.Unmarshal(schemaJSON, &root); err != nil {
		return nil, fmt.Errorf("workflow definition: embedded schema: %w", err)
	}
	step, ok := root.Defs[string(t)+"_step"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("workflow definition: no schema for step type %q", t)
	}
	used := map[string]any{}
	if err := collectDefs(step, root.Defs, used); err != nil {
		return nil, err
	}
	step["$schema"] = root.Schema
	step["$defs"] = used
	return json.Marshal(step)
}

// collectDefs adds to used every entry of defs that node refers to, directly
// or through another entry.
func collectDefs(node any, defs, used map[string]any) error {
	switch n := node.(type) {
	case []any:
		for _, v := range n {
			if err := collectDefs(v, defs, used); err != nil {
				return err
			}
		}
	case map[string]any:
		for k, v := range n {
			ref, isText := v.(string)
			if k != "$ref" || !isText {
				if err := collectDefs(v, defs, used); err != nil {
					return err
				}
				continue
			}
			name, local := strings.CutPrefix(ref, defsPrefix)
			target, known := defs[name]
			if !local || !known {
				return fmt.Errorf("workflow definition: embedded schema refers to %q", ref)
			}
			if _, seen := used[name]; seen {
				continue
			}
			used[name] = target
			if err := collectDefs(target, defs, used); err != nil {
				return err
			}
		}
	}
	return nil
}
