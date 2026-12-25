package entityactions

import (
	"github.com/Navaladi2019/TicketingSystem/internal/condition"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// Bodies for the red step only; the next commit replaces this file.

func Parse([]byte) (*Document, []Problem) { return &Document{}, nil }

func (d *Document) References(*metadata.Compiled) References { return References{} }

func (d *Document) Check(*metadata.Compiled, Known) []Problem { return nil }

func (a *Action) ValidateInputs(map[string]any) (Inputs, []Problem) { return Inputs{}, nil }

func (a *Action) InputReferences(Inputs) []InputReference { return nil }

func (a *Action) CriteriaFields() []string { return nil }

func (a *Action) HiddenFields([]string) []string { return nil }

func (a *Action) Pairs(Inputs) []condition.Pair { return nil }

func (a *Action) Evaluate(Inputs, Facts) bool { return true }

func (a *Action) Patch(Inputs) map[string]any { return nil }

func (a *Action) EditedFields() []string { return nil }

func (a *Action) InputFields() map[string][]string { return nil }
