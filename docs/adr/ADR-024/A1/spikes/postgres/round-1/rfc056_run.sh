C=rfc056-pg; docker run -d --rm --name $C --cpus 1 --memory 1g --network none -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16.10 >/dev/null || exit 1
trap 'docker rm -f $C >/dev/null' EXIT
until docker exec $C psql -h 127.0.0.1 -U postgres -qc 'select 1' >/dev/null 2>&1; do sleep 1; done
P="docker exec -i $C psql -h 127.0.0.1 -U postgres"
$P -qc 'select version()' -At; $P -q -v QUIET=off < rfc056_setup.sql; $P < rfc056_check.sql; docker exec -i $C bash < rfc056_race.sh
