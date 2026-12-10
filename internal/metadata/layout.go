package metadata

import "encoding/json"

// Layout arranges an entity type's form (ADR-014 L1).
type Layout struct {
	Format   int             `json:"format"`
	Pinned   []string        `json:"pinned"`
	Sections []LayoutSection `json:"sections"`
	Portal   *LayoutPortal   `json:"portal,omitempty"`
}

// LayoutSection is a named group of fields.
type LayoutSection struct {
	Key    string   `json:"key"`
	Title  string   `json:"title"`
	Fields []string `json:"fields"`
}

// LayoutPortal is the requester's form.
type LayoutPortal struct {
	Fields []string `json:"fields"`
	Steps  []string `json:"steps,omitempty"`
}

// ErrInvalidLayout is a refused layout.
type ErrInvalidLayout struct{ Errors []FieldError }

func (e *ErrInvalidLayout) Error() string { return "metadata: invalid layout" }

// ParseLayout decodes a layout.
func ParseLayout(raw json.RawMessage) (*Layout, error) {
	var l Layout
	err := json.Unmarshal(raw, &l)
	return &l, err
}
