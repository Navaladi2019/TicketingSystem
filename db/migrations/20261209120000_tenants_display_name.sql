-- TICK-1393 (S46, PLAN-014-E1, ADR-013-E1 E1-1, E1-3, E1-4): an optional
-- display name for a tenant, shown by the console beside the tenant's id.
-- NULL means "no name"; readers send null with no fallback. It is NOT a
-- key: no UNIQUE constraint or index, ever (two tenants may share a name).
--
-- The CHECK is the backstop for the Go validator in internal/tenantsettings
-- (the agreement test runs both over one corpus). NULL, or: 1 to 128 code
-- points; NFC; no "@" in the NFKC form (an e-mail look-alike would pass for
-- a login name); none of Cc, Cf, Co, Zl, Zp; no trim-set character at either
-- end. The two bracket classes are generated from Go's unicode tables at the
-- pinned toolchain (TestDisplayNameClassesMatchMigration fails on drift) and
-- written as ARE escapes, so this file holds no invisible characters. Cs has
-- no range: PostgreSQL text cannot hold a surrogate, and a Go unit test
-- covers it. Only explicit classes are used: [[:cntrl:]], \s and every
-- other locale-dependent class are banned (Postgres C1).
--
-- The @ check uses normalize(display_name, NFKC) (not the fallback list of
-- look-alike characters); CI proves the server accepts it in a CHECK.
--
-- The UPDATE policy added for time_zone (TICK-795) is renamed, not
-- duplicated: it restricts rows, and the column grants restrict columns.
--
-- Locks: ADD COLUMN of a nullable column with no default is a catalogue
-- change under a short ACCESS EXCLUSIVE lock. The CHECK is added NOT VALID
-- and validated in the next migration. No backfill, no index.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE tenants ADD COLUMN display_name text NULL;
ALTER TABLE tenants ADD CONSTRAINT tenants_display_name_check CHECK (
    display_name IS NULL OR (
        char_length(display_name) BETWEEN 1 AND 128
        AND display_name IS NFC NORMALIZED
        AND position('@' in normalize(display_name, NFKC)) = 0
        AND display_name !~ '[\u0001-\u001F\u007F-\u009F\u00AD\u0600\u0601-\u0605\u061C\u06DD\u070F\u0890\u0891\u08E2\u180E\u200B\u200C-\u200F\u202A-\u202E\u2060-\u2064\u2066-\u206F\uFEFF\uFFF9\uFFFA-\uFFFB\U000110BD\U000110CD\U00013430-\U0001343F\U0001BCA0-\U0001BCA3\U0001D173-\U0001D17A\U000E0001\U000E0020\U000E0021-\U000E007F\uE000-\uF8FF\U000F0000-\U000FFFFD\U00100000-\U0010FFFD\u2028\u2029]'
        AND display_name !~ '^[\u0009-\u000D\u0020\u0085\u00A0\u1680\u2000-\u200B\u2028-\u2029\u202F\u205F\u3000\uFEFF]|[\u0009-\u000D\u0020\u0085\u00A0\u1680\u2000-\u200B\u2028-\u2029\u202F\u205F\u3000\uFEFF]$'
    )
) NOT VALID;

ALTER POLICY tenants_time_zone_update ON tenants RENAME TO tenants_own_row_update;
COMMENT ON POLICY tenants_own_row_update ON tenants IS
    'Restricts rows: nava_app updates its own tenant''s row only. The column grants (db/grants.yaml) restrict columns: time_zone and display_name.';

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER POLICY tenants_own_row_update ON tenants RENAME TO tenants_time_zone_update;
COMMENT ON POLICY tenants_time_zone_update ON tenants IS NULL;
ALTER TABLE tenants DROP COLUMN display_name;
