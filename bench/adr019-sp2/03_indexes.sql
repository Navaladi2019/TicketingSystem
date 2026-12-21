-- SP-2: annex section 1 migration steps 2 and 3, as nava_migrator, no
-- transaction: the five record_links indexes built online, the three they
-- replace dropped online, then the NOT VALID checks validated. Run after the
-- seed, as a migration would run over existing rows.
\set ON_ERROR_STOP on
SET maintenance_work_mem = '512MB';
CREATE UNIQUE INDEX CONCURRENTLY record_links_source_type
    ON record_links (tenant_id, source_record_id, link_type, target_record_id);
CREATE INDEX CONCURRENTLY record_links_target_type
    ON record_links (tenant_id, target_record_id, link_type, source_record_id);
CREATE UNIQUE INDEX CONCURRENTLY record_links_relates_to_pair
    ON record_links (tenant_id, LEAST(source_record_id, target_record_id), GREATEST(source_record_id, target_record_id))
    WHERE link_type = 'relates_to';
CREATE UNIQUE INDEX CONCURRENTLY record_links_single_source
    ON record_links (tenant_id, link_type, target_record_id) WHERE single_source;
CREATE UNIQUE INDEX CONCURRENTLY record_links_single_target
    ON record_links (tenant_id, link_type, source_record_id) WHERE single_target;
DROP INDEX CONCURRENTLY record_links_source;
DROP INDEX CONCURRENTLY record_links_target;
DROP INDEX CONCURRENTLY record_links_pair;
ALTER TABLE record_links VALIDATE CONSTRAINT record_links_type_flags_check;
ALTER TABLE record_links VALIDATE CONSTRAINT record_links_created_by_system_check;
ALTER TABLE record_links VALIDATE CONSTRAINT record_links_creator_check;
