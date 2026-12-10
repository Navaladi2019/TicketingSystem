package tenantsettings

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/tenantsettings/theme"
)

// settingTheme keys the theme's audit document and ETag, so a theme ETag never
// matches another setting's.
const settingTheme = "tenant_theme"

func themeDoc(t theme.Theme) ([]byte, error) {
	body, err := t.Canonical()
	if err != nil {
		return nil, fmt.Errorf("tenantsettings: encode theme: %w", err)
	}
	return json.Marshal(map[string]json.RawMessage{settingTheme: body})
}

// ThemeETag is the ETag of a theme: the quoted hex SHA-256 of
// {"tenant_theme": <canonical body>}. An unset theme and a stored empty one
// are one state with one ETag.
func ThemeETag(t theme.Theme) (string, error) {
	doc, err := themeDoc(t)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(doc)
	return quoted(hex.EncodeToString(sum[:])), nil
}

// Theme returns the tenant's theme; a tenant that set none has {light: {}}.
func (Store) Theme(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) (theme.Theme, error) {
	return readTheme(ctx, tx, tenantID, "")
}

func readTheme(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, lock string) (theme.Theme, error) {
	var body []byte
	err := tx.QueryRow(ctx, `SELECT body FROM tenant_theme WHERE tenant_id = $1`+lock, tenantID).Scan(&body)
	if errors.Is(err, pgx.ErrNoRows) {
		return theme.Theme{Light: map[string]string{}}, nil
	}
	if err != nil {
		return theme.Theme{}, fmt.Errorf("tenantsettings: read theme: %w", err)
	}
	return theme.ParseStored(body)
}

// SetTheme stores t, which the caller has already passed through theme.Parse
// and theme.Contrast. It serialises writers on the tenant's row, compares the
// ETag (a stale one is a *ConflictError and writes nothing), writes the row
// and one tenant_setting audit entry. The value it already has writes nothing
// and no entry. It returns the theme now stored.
func (Store) SetTheme(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, t theme.Theme, by uuid.UUID, ifMatch []string) (theme.Theme, error) {
	if by == uuid.Nil {
		return theme.Theme{}, ErrNoActor
	}
	// A missing theme row cannot be locked, so writers take the tenant's row,
	// as the other settings do.
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM tenants WHERE id = $1 FOR UPDATE`, tenantID).Scan(&id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return theme.Theme{}, ErrNotFound
		}
		return theme.Theme{}, fmt.Errorf("tenantsettings: lock theme: %w", err)
	}
	before, err := readTheme(ctx, tx, tenantID, "")
	if err != nil {
		return theme.Theme{}, err
	}
	cur, err := ThemeETag(before)
	if err != nil {
		return theme.Theme{}, err
	}
	if !slices.Contains(ifMatch, cur[1:len(cur)-1]) {
		return theme.Theme{}, &ConflictError{CurrentETag: cur}
	}
	bDoc, err := themeDoc(before)
	if err != nil {
		return theme.Theme{}, err
	}
	aDoc, err := themeDoc(t)
	if err != nil {
		return theme.Theme{}, err
	}
	if string(bDoc) == string(aDoc) {
		return before, nil
	}
	body, err := t.Canonical()
	if err != nil {
		return theme.Theme{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO tenant_theme (tenant_id, body) VALUES ($1, $2::jsonb)
		ON CONFLICT (tenant_id) DO UPDATE SET body = EXCLUDED.body, version = tenant_theme.version + 1, updated_at = now()`,
		tenantID, string(body)); err != nil {
		return theme.Theme{}, fmt.Errorf("tenantsettings: set theme: %w", wrapNoDetail(err))
	}
	if err := auditDocs(ctx, tx, tenantID, settingTheme, bDoc, aDoc, by); err != nil {
		return theme.Theme{}, err
	}
	return readTheme(ctx, tx, tenantID, "")
}
