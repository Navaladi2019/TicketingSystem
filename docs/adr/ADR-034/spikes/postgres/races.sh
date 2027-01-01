S="SET ROLE nava_app; SET app.tenant_id='a0000000-0000-4000-8000-000000000001';"
D="'a0000000-0000-4000-8000-000000000001','d0000000-0000-4000-8000-000000000001'"
q(){ docker exec -i rfc070-pg psql -U postgres -d nava -qAt -v VERBOSITY=terse 2>&1; }
# $1 title, $2 rule before, $3 publish sql, $4 save sets proof?, $5 target, $6 record nr
race(){ echo "== $1"; echo "DELETE FROM move_guard WHERE entity_definition_id='d0000000-0000-4000-8000-000000000001'; $2" | q
 ( echo "$S BEGIN; SELECT 'save read: '||coalesce((SELECT closed::text||group_ids::text FROM move_guard WHERE from_state='not_approved' AND to_state='$5' AND entity_definition_id='d0000000-0000-4000-8000-000000000001'),'no rule'); SELECT pg_sleep(2); UPDATE records SET state='$5',version=version+1$4 WHERE id='b0000000-0000-4000-8000-0000000000$6' RETURNING 'moved'; COMMIT;" | q ) &
 sleep 1; echo "$S BEGIN; $3 COMMIT; SELECT 'publish committed';" | q; wait; }
P=",move_checked_version=version+1"
G1="'{c0000000-0000-4000-8000-000000000001}'"; G2="'{c0000000-0000-4000-8000-000000000002}'"
DEL="DELETE FROM move_guard WHERE entity_definition_id='d0000000-0000-4000-8000-000000000001';"
race "1 first rule published mid-save" "" "INSERT INTO move_guard VALUES($D,'not_approved','checked',false,$G1);" "" checked 11
race "2 rule team1 -> team2 mid-save" "INSERT INTO move_guard VALUES($D,'not_approved','checked',false,$G1);" "$DEL INSERT INTO move_guard VALUES($D,'not_approved','checked',false,$G2);" "$P" checked 12
race "3 rule -> closed mid-save" "INSERT INTO move_guard VALUES($D,'not_approved','checked',false,$G1);" "$DEL INSERT INTO move_guard VALUES($D,'not_approved','checked',true,'{}');" "$P" checked 13
race "4 first rule mid-save, save always writes proof" "" "INSERT INTO move_guard VALUES($D,'not_approved','checked',false,$G1);" "$P" checked 14
echo "== 5 worker role, limited arrow without proof"; echo "SET ROLE nava_worker; SET app.tenant_id='a0000000-0000-4000-8000-000000000001'; UPDATE records SET state='checked',version=version+1 WHERE id='b0000000-0000-4000-8000-000000000015';" | q
echo "== 6 column dropped while the function still reads it"; echo "BEGIN; DROP TRIGGER records_audit_commit_check ON records; ALTER TABLE records DROP COLUMN move_checked_version; $S UPDATE records SET state='checked',version=version+1 WHERE id='b0000000-0000-4000-8000-000000000016'; ROLLBACK;" | q
