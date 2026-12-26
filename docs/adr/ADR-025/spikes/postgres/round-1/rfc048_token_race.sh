run() { docker exec -i rfc048-dm psql -U postgres -X -q -At <<SQL
SET ROLE nava_app; BEGIN; SELECT set_config('app.tenant_id','00000000-0000-0000-0000-000000000001',true) \g /dev/null
$2
SELECT count(*) AS n, count(*)<2 AS ok FROM scoped_token WHERE revoked_at IS NULL AND expires_at>now() \gset
\echo $1 sees :n live, may issue: :ok
SELECT pg_sleep(8) \g /dev/null
\if :ok
INSERT INTO scoped_token(tenant_id,id,token_hash,audience,principal_id,installation_id,scopes,expires_at) SELECT tenant_id,gen_random_uuid(),sha256('$1'),'api',principal_id,id,'{}',now()+interval '1 day' FROM app_installation;
\endif
COMMIT;
SQL
}
L="$1"; run a "$L" & run b "$L" & wait
docker exec rfc048-dm psql -U postgres -qAt -c "select 'live after: '||count(*) from scoped_token" -c "delete from scoped_token where token_hash<>sha256('live1')"
