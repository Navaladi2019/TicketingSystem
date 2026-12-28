package onboard

import "testing"

// The handover check proves who set a tenant up by computing its id again
// (docs/operator/customer-handover.md, "Who set the customer up"). The id
// below comes from the command on that page. If this test fails, the page's
// command is wrong, and so is the proof for every tenant that exists.
func TestTenantIDMatchesTheHandoverCommand(t *testing.T) {
	const operator, key = "00000000-0000-4000-8000-00000000f101", "handover-example"
	if got := TenantID(operator, key).String(); got != "9d995389-6404-5643-abb5-8534fb02020a" {
		t.Errorf("tenant id = %s, not the one the page's command prints", got)
	}
	if TenantID("00000000-0000-4000-8000-00000000f102", key) == TenantID(operator, key) {
		t.Error("another operator with the same key gave the same tenant id")
	}
}
