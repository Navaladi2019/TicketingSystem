-- TICK-1536 (S70 P17-10; ADR-017 D5, P17-08's Security review): no session of
-- an outside user is longer than 168 hours. created_at is the database's
-- clock: db/grants.yaml lets no role name it in an INSERT, so a fault in
-- nava-portal cannot make a session that never ends and is never purged.
-- '168 hours', not '7 days', which can be an hour longer in a zone with
-- summer time.
--
-- Locks: ACCESS EXCLUSIVE on external_session for one scan of it, bounded by
-- lock_timeout. Nothing wrote the table before this migration's release.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE external_session
    ADD CONSTRAINT external_session_length_check CHECK (expires_at <= created_at + interval '168 hours');

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE external_session DROP CONSTRAINT external_session_length_check;
