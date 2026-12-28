\set t '''00000000-0000-4000-8000-0000000000a1'''
TRUNCATE external_customer_group_right, external_customer_group_member;
SET session_replication_role=replica;
INSERT INTO external_unshare(tenant_id,customer_id,principal_id) VALUES (:t,md5('c1')::uuid,md5('p3000')::uuid);
SET session_replication_role=origin;
SET ROLE nava_erasure; SELECT set_config('app.tenant_id',:t,false) \g /dev/null
\echo erase while the pause row exists:
DELETE FROM external_identity WHERE tenant_id=:t AND principal_id=md5('p3000')::uuid;
\echo :ERROR :LAST_ERROR_SQLSTATE :LAST_ERROR_MESSAGE
RESET ROLE; DELETE FROM external_unshare; SET ROLE nava_erasure;
\echo after cleanup:
DELETE FROM external_identity WHERE tenant_id=:t AND principal_id=md5('p3000')::uuid;
\echo :ERROR rows :ROW_COUNT
