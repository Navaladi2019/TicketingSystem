#!/bin/sh
# Candidate A's worst case: a connection plans the session check while every
# table it reads but tenants is empty, then all of them grow before any vacuum.
# Needs ./run.sh up, setup and case 6 first. Works on a copy, nava_fresh.
# It also tries the lookup of the stamp's trigger, which case 4 lets keep its plan.
# Usage: ./plan-on-empty.sh; prints pages and time of each check.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
golden=${GOLDEN:-$here/harness/sql/golden}
psql() { MSYS_NO_PATHCONV=1 docker exec -i tick1919-pg psql -X -q -v ON_ERROR_STOP=1 -U pgadmin "$@"; }
tables="external_session external_identity principals portal_address external_customer external_customer_domain external_connection external_access_settings external_customer_group external_customer_group_member external_customer_group_right external_unshare"
psql -d postgres -c 'DROP DATABASE IF EXISTS nava_fresh' -c 'CREATE DATABASE nava_fresh TEMPLATE nava'
{
	echo '\pset pager off'
	echo '\pset tuples_only on'
	echo 'SET session_replication_role = replica; CREATE SCHEMA keep; GRANT USAGE ON SCHEMA public TO nava_app;'
	for t in $tables; do
		echo "CREATE TABLE keep.$t AS SELECT * FROM $t; ALTER TABLE $t SET (autovacuum_enabled = false);"
	done
	echo "TRUNCATE $(echo $tables | sed 's/ /, /g') CASCADE;"
	for t in $tables; do echo "VACUUM (ANALYZE) $t;"; done
	echo "SELECT set_config('app.tenant_id', spike_id('tenant0')::text, false) \\g /dev/null"
	echo "SELECT 'EXECUTE %s(' || quote_literal(spike_id('tenant0')) || ', ' || quote_literal(sha256(('session' || spike_id('identity25/0'))::bytea)) || ', ''big.portal.example'')' AS call \\gset"
	echo "SELECT 'EXECUTE %s(' || quote_literal(spike_id('tenant0')) || ', ' || quote_literal(spike_id('person25/0')) || ')' AS lookup \\gset"
	echo 'SET ROLE nava_app; SET plan_cache_mode = force_generic_plan;'
	for how in guarded unguarded; do
		[ $how = guarded ] && echo 'SET enable_seqscan = off;' || echo 'SET enable_seqscan = on;'
		for q in today with-rights A AC AD; do
			n=$(echo "${how}_$q" | tr -d -)
			echo "PREPARE $n(uuid, bytea, text) AS"; cat "$golden/case6-session-$q.sql"; echo
			echo "SELECT format(:'call', '$n') AS c \\gset"
			echo ':c \g /dev/null'
		done
		echo "PREPARE ${how}_lookup(uuid, uuid) AS"; cat "$golden/case4-create-company.sql"; echo
		echo "SELECT format(:'lookup', '${how}_lookup') AS c \\gset"
		echo ':c \g /dev/null'
	done
	echo 'RESET ROLE;'
	for t in $tables; do echo "INSERT INTO $t SELECT * FROM keep.$t;"; done
	for when in 'grown from empty' 'after VACUUM without ANALYZE'; do
		[ "$when" = 'grown from empty' ] || { for t in $tables; do echo "VACUUM $t;"; done; }
		echo 'SET ROLE nava_app;'
		for n in guarded_today guarded_withrights guarded_A guarded_AC guarded_AD unguarded_today unguarded_withrights guarded_lookup unguarded_lookup; do
			case $n in guarded*) echo 'SET enable_seqscan = off;' ;; *) echo 'SET enable_seqscan = on;' ;; esac
			case $n in *lookup) call=lookup ;; *) call=call ;; esac
			echo "SELECT format(:'$call', '$n') AS c \\gset"
			echo "\\echo == $when: $n"
			echo 'EXPLAIN :c;'
			# 5 s is the end: a cancelled check prints an error and no time.
			echo '\set ON_ERROR_STOP off' ; echo "SET statement_timeout = '5s';"
			echo 'EXPLAIN (ANALYZE, BUFFERS) :c;'
			echo 'RESET statement_timeout;' ; echo '\set ON_ERROR_STOP on'
		done
		echo 'RESET ROLE;'
	done
} | psql -d nava_fresh
psql -d postgres -c 'DROP DATABASE nava_fresh'
