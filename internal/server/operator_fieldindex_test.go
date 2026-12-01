package server

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/api"
)

// A handler that runs without operatorAuth's context (a wiring mistake)
// refuses with errNoPrincipal rather than acting for nobody.
func TestFieldIndexHandlersNeedAnOperator(t *testing.T) {
	t.Parallel()
	h := &handlers{}
	ctx := context.Background()
	tenant := uuid.New()
	body := &api.FieldIndexChangeRequest{Reason: "x"}
	if _, err := h.PromoteField(ctx, api.PromoteFieldRequestObject{Tenant: tenant, Type: "asset", Field: "n1", Body: body}); !errors.Is(err, errNoPrincipal) {
		t.Errorf("PromoteField err = %v, want errNoPrincipal", err)
	}
	if _, err := h.DemoteField(ctx, api.DemoteFieldRequestObject{Tenant: tenant, Type: "asset", Field: "n1", Body: body}); !errors.Is(err, errNoPrincipal) {
		t.Errorf("DemoteField err = %v, want errNoPrincipal", err)
	}
	if _, err := h.GetFieldIndex(ctx, api.GetFieldIndexRequestObject{Tenant: tenant, Type: "asset", Field: "n1"}); !errors.Is(err, errNoPrincipal) {
		t.Errorf("GetFieldIndex err = %v, want errNoPrincipal", err)
	}
}
