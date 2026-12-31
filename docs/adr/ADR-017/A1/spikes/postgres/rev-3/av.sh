P="docker exec -i tick1877-locktest psql -U postgres -d nava -XqAt"
PG="SET ROLE nava_app; SELECT set_config('app.tenant_id','00000000-0000-4000-8000-0000000000a1',false) \g /dev/null
SELECT pages(md5('p3000')::uuid);"
PRE=$(sed -n '/^PREPARE q/,/^WHERE i.tenant_id/p' locktest/caps.sql)
E="UPDATE external_customer_group_right SET can_reply=NOT can_reply WHERE group_id IN (SELECT group_id FROM external_customer_group_member WHERE principal_id=md5('p3000')::uuid);"
show(){ echo "$PRE $PG" | $P; }
echo "VACUUM ANALYZE external_customer_group_right" | $P; echo "clean: $(show)"
echo "$E" | $P; sleep 75; echo "default settings, 75 s after edit: $(show)"
echo "ALTER TABLE external_customer_group_right SET (autovacuum_vacuum_scale_factor=0, autovacuum_vacuum_threshold=100, autovacuum_vacuum_insert_scale_factor=0, autovacuum_vacuum_insert_threshold=100); $E" | $P; sleep 75; echo "threshold 100, 75 s after edit: $(show)"
