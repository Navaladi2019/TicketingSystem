package settings

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The reasons Resolve refuses to start a run, besides ErrInstallationModel.
var (
	ErrNotOptedIn  = errors.New("ai settings: the tenant has AI switched off")
	ErrUnknownRole = errors.New("ai settings: unknown job")
	ErrNoModel     = errors.New("ai settings: the job has no model")
	ErrResidency   = errors.New("ai settings: the model does not run in the tenant's region")
)

// Version names the version of a model that a run is pinned to.
type Version struct {
	ID     uuid.UUID
	Number int64
}

// Resolve returns the model that does the job for tx's tenant, when a run
// starts. It never chooses another model for one that it refuses.
func (in *Installation) Resolve(ctx context.Context, tx pgx.Tx, role string) (model.ModelRef, Version, error) {
	refuse := func(err error) (model.ModelRef, Version, error) { return model.ModelRef{}, Version{}, err }
	if !slices.Contains(Roles(), role) {
		return refuse(ErrUnknownRole)
	}
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return refuse(err)
	}
	var (
		optIn                             bool
		residency                         *string
		id                                *uuid.UUID
		number, priceIn, priceOut         *int64
		baseURL, name, installation, area *string
	)
	// One statement, so that the settings and the model are of one moment.
	err = tx.QueryRow(ctx, `
SELECT COALESCE(s.opt_in, false), s.residency, m.id, m.version, m.base_url, m.model, m.installation_model, m.region, m.price_input_micros, m.price_output_micros
FROM (SELECT $1::uuid AS tenant_id) t
LEFT JOIN tenant_ai_settings s ON s.tenant_id = t.tenant_id
LEFT JOIN ai_model_config m ON m.tenant_id = t.tenant_id AND m.role = $2 AND m.state = 'active'`, tenant, role).
		Scan(&optIn, &residency, &id, &number, &baseURL, &name, &installation, &area, &priceIn, &priceOut)
	switch {
	case err != nil:
		return refuse(fmt.Errorf("ai settings: resolve %s: %w", role, err))
	case !optIn:
		return refuse(ErrNotOptedIn)
	case id == nil:
		return refuse(ErrNoModel)
	case residency != nil && value(area) != *residency:
		return refuse(ErrResidency)
	}
	v := Version{ID: *id, Number: *number}
	if installation != nil {
		ref, err := in.Model(*installation, value(area))
		if err != nil {
			return refuse(err)
		}
		return ref, v, nil
	}
	ref := model.ModelRef{Origin: model.OriginTenant, BaseURL: value(baseURL), Name: value(name)}
	if priceIn != nil && priceOut != nil {
		ref.Price = &model.Price{Input: *priceIn, Output: *priceOut}
	}
	return ref, v, nil
}
