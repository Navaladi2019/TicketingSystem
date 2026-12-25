package authz

import "testing"

// TestUnusedConditionPublishesWithoutApproval records why an approver must see
// the named conditions a rule refers to, changed or not (TICK-1429): adding an
// unused condition needs no approval, so the later request that uses it does
// not change the condition.
func TestUnusedConditionPublishesWithoutApproval(t *testing.T) {
	body := func(conditions, policies string) string {
		return `{"rules":{"format":2,"conditions":` + conditions + `,"policies":` + policies + `},"masks":[]}`
	}
	cond := `[{"name":"hr_only","expr":` + clG(cg2) + `}]`
	base := clPol("p", `["read"]`, clG(cg1))
	runChangeCases(t, []changeCase{
		{name: "the condition alone", old: body(`[]`, clList(base)), new: body(cond, clList(base)), want: ChangeNarrowing},
		{name: "the rule that uses it", old: body(cond, clList(base)), new: body(cond, clList(base, clPol("q", `["read"]`, `{"ref":"hr_only"}`))), want: ChangeWidening, code: "policy_added"},
	})
}
