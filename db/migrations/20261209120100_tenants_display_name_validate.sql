-- TICK-1393 (ADR-013-E1 E1-4): validate tenants_display_name_check, added
-- NOT VALID by the previous migration. Every existing row has a NULL name.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE tenants VALIDATE CONSTRAINT tenants_display_name_check;

-- +goose Down

SELECT 1;
