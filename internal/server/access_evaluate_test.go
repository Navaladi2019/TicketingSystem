package server

import (
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

func TestProblemMessageSaysEveryCodeInEnglish(t *testing.T) {
	t.Parallel()
	for code, want := range map[string]string{
		authz.RuleRequired:                        "This member is required.",
		authz.RuleType:                            "This value has the wrong type.",
		authz.RuleUnknownKey:                      "This member is not known here.",
		authz.RuleField:                           "The entity type has no such field.",
		authz.RuleUnknownState:                    "The entity type has no such state.",
		authz.RuleForeignID:                       "The tenant has no such group, user or org unit.",
		authz.RuleUnresolvedRef:                   "No condition has this name.",
		authz.RuleRefCycle:                        "The conditions refer to each other in a circle.",
		authz.RuleMaskSubj:                        "A mask can name groups and users only.",
		authz.RuleMaskWrite:                       "A mask cannot let someone write a field they cannot read.",
		authz.RuleDocumentTooLarge:                "This part is larger than the platform allows.",
		string(problem.MaskConflictsNumberFormat): "A masked field is part of the record number, so the number would show it.",
		authz.RuleDuplicate:                       `This part breaks the rule "duplicate" of access documents.`,
	} {
		if got := problemMessage(code); got != want {
			t.Errorf("problemMessage(%q) = %q, want %q", code, got, want)
		}
	}
}
