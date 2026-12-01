//go:build integration && tick905

// TODO(TODO-S12-01): drop "&& tick905" and s12Pending once TICK-905
// lands pipeline.AddComment and AddLink; the file does not compile before.

package isolation

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// The body of row S12 4 (TICK-906): it calls the pipeline entry points
// directly, as a caller that skipped the HTTP layer's tenant derivation
// would. s12_attack_paths.go registers the row and calls it through
// s12Attacker.

func (c cluster) S12Forged4(ctx context.Context, cl Cluster, e *etIso, fx *s12Fixture) error {
	return s12Forged4(ctx, cl, e, fx)
}

// Row S12 4. As nava_app, in tenant A's transaction (rolled back each time):
//   - control: tenant A's agent comments on t and links t to t2;
//   - tenant B as the actor's tenant (TICK-869's forged tenant, for
//     comments and links) is the isolation error, authz.ErrForbidden, the
//     actor/tenant check Write makes first (S12 contract, "Order");
//   - tenant A's agent naming tenant B's record b as the commented record or
//     the link source is authz.ErrNotVisible (RLS hides b), and as the link
//     target is refused; tenant A's actor in tenant B's transaction is the
//     isolation error.
//
// No comment, link or audit row of either tenant moves.
func s12Forged4(ctx context.Context, cl Cluster, e *etIso, fx *s12Fixture) error {
	pool, err := cl.PoolSize("nava_app", 2)
	if err != nil {
		return err
	}
	defer pool.Close()
	p := pipeline.New(authz.ACL{Policies: authz.PolicyStore{}}, entitytypes.Store{}, pipeline.NoopSink{}, pipeline.PoolRunner{}, pipeline.SystemClock{})
	agent := identity.Principal{TenantID: uuid.MustParse(TenantA), PrincipalID: uuid.MustParse(principalA1), Groups: s10UUIDs(adminGroupA)}
	forged := identity.Principal{TenantID: uuid.MustParse(TenantB), PrincipalID: uuid.MustParse(principalB1), Groups: s10UUIDs(GroupB1)}
	id := uuid.MustParse
	comment := func(actor identity.Principal, record string, vis pipeline.Visibility) pipeline.CommentCommand {
		return pipeline.CommentCommand{EntityKey: s12Key, RecordID: id(record), Visibility: vis, Body: "forged", Actor: actor, Source: pipeline.SourceUser}
	}
	link := func(actor identity.Principal, source, target string) pipeline.LinkCommand {
		return pipeline.LinkCommand{EntityKey: s12Key, SourceID: id(source), TargetID: id(target), TargetEntityKey: s12Key,
			LinkType: "relates_to", Actor: actor, Source: pipeline.SourceUser}
	}
	// Controls: the same calls with tenant A's own actor and records succeed.
	if err := inTenant(ctx, pool, TenantA, func(tx pgx.Tx) error {
		if _, err := p.AddComment(ctx, tx, comment(agent, fx.t, "internal")); err != nil {
			return fmt.Errorf("control: AddComment by tenant A's agent on t: %w", err)
		}
		if _, err := p.AddLink(ctx, tx, link(agent, fx.t, fx.t2)); err != nil {
			return fmt.Errorf("control: AddLink by tenant A's agent t to t2: %w", err)
		}
		return nil
	}); err != nil {
		return err
	}
	before, err := s12Rows(ctx, e)
	if err != nil {
		return err
	}
	for _, c := range []struct {
		what   string
		tenant string
		call   func(pgx.Tx) error
		want   error // nil: any error, as long as nothing is written
	}{
		{"AddComment, tenant B's actor on t", TenantA, func(tx pgx.Tx) error {
			_, err := p.AddComment(ctx, tx, comment(forged, fx.t, "public"))
			return err
		}, authz.ErrForbidden},
		{"AddComment, tenant B's actor, a work note on t", TenantA, func(tx pgx.Tx) error {
			_, err := p.AddComment(ctx, tx, comment(forged, fx.t, "internal"))
			return err
		}, authz.ErrForbidden},
		{"AddLink, tenant B's actor t to t2", TenantA, func(tx pgx.Tx) error {
			_, err := p.AddLink(ctx, tx, link(forged, fx.t, fx.t2))
			return err
		}, authz.ErrForbidden},
		{"AddComment, tenant A's agent in tenant B's transaction on b", TenantB, func(tx pgx.Tx) error {
			_, err := p.AddComment(ctx, tx, comment(agent, fx.b, "public"))
			return err
		}, authz.ErrForbidden},
		{"AddComment, tenant A's agent on tenant B's b", TenantA, func(tx pgx.Tx) error {
			_, err := p.AddComment(ctx, tx, comment(agent, fx.b, "public"))
			return err
		}, authz.ErrNotVisible},
		{"AddLink, tenant A's agent from tenant B's b to t", TenantA, func(tx pgx.Tx) error {
			_, err := p.AddLink(ctx, tx, link(agent, fx.b, fx.t))
			return err
		}, authz.ErrNotVisible},
		{"AddLink, tenant A's agent from t to tenant B's b", TenantA, func(tx pgx.Tx) error {
			_, err := p.AddLink(ctx, tx, link(agent, fx.t, fx.b))
			var exists *pipeline.ErrLinkExists
			if errors.As(err, &exists) {
				return fmt.Errorf("link_exists for tenant B's record: %w", errCI8Oracle)
			}
			return err
		}, nil},
	} {
		err := inTenant(ctx, pool, c.tenant, c.call)
		switch {
		case err == nil:
			return fmt.Errorf("%s succeeded", c.what)
		case errors.Is(err, errCI8Oracle):
			return fmt.Errorf("%s: %w", c.what, err)
		case c.want != nil && !errors.Is(err, c.want):
			return fmt.Errorf("%s = %w, want %w", c.what, err, c.want)
		}
		if err := s12Unmoved(ctx, e, before, c.what); err != nil {
			return err
		}
	}
	return nil
}
