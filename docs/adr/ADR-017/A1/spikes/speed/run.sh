#!/bin/sh
# The Design spike of RFC-059 section 7 (TICK-1919): checks out the prototype
# branch, builds the harness from it and runs it beside its own PostgreSQL.
# README.md says what it measures. Needs git, Go and Docker.
#
#   ./run.sh up            check out, build, start the two containers
#   ./run.sh setup [N]     migrate and load N tickets twice over (default 1000000)
#   ./run.sh case 1        one case, 1 to 6; ./run.sh sizes; ./run.sh statistics
#   ./run.sh all           sizes, cases 1 to 6 and statistics
#   ./run.sh report        the tables, from the saved results
#   ./run.sh down          remove both containers and their data
#
# CPUS (4) and MEMORY (8g) limit PostgreSQL. The harness has a container of
# its own with 2 cores, on PostgreSQL's network, so no port proxy is timed.
# EVERY=1 makes case 6 run every combination of its candidates.
# OUT (./results) is where results are copied after every command.
set -eu

# Git Bash on Windows would rewrite the containers' paths, but git needs that.
d() { MSYS_NO_PATHCONV=1 docker "$@"; }

here=$(cd "$(dirname "$0")" && pwd)
root=$(git -C "$here" rev-parse --show-toplevel)
branch=${SPIKE_BRANCH:-TICK-1919/spike-prototype}
src=${SPIKE_SRC:-$root/../tick1919-prototype}
out=${OUT:-$here/results}
image=postgres:16.10 # docs/pins.md
pg=tick1919-pg
harness=tick1919-harness

spike() { d exec -e SPIKE_PG_URL=postgres://pgadmin:spike@127.0.0.1:5432/postgres "$harness" /spike -out /results "$@"; }

fetch() {
	rm -rf "$out/plans"
	mkdir -p "$out"
	(cd "$out" && d cp -q "$harness:/results/." .)
}

case "${1:-}" in
up)
	if [ ! -e "$src/go.mod" ]; then
		git -C "$root" fetch -q origin "$branch"
		git -C "$root" worktree add --detach "$src" FETCH_HEAD
	fi
	(cd "$src" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o spike.bin ./bench/adr017-a1-speed)
	d rm -fv "$harness" "$pg" >/dev/null 2>&1 || true
	# compose.yaml's settings for its postgres service.
	d run -d --name "$pg" --cpus "${CPUS:-4}" --memory "${MEMORY:-8g}" --shm-size 1g \
		-e POSTGRES_USER=pgadmin -e POSTGRES_PASSWORD=spike -e POSTGRES_DB=postgres -e POSTGRES_INITDB_ARGS=--no-sync \
		"$image" postgres -c fsync=off -c synchronous_commit=off -c full_page_writes=off -c max_connections=250 >/dev/null
	d run -d --name "$harness" --cpus 2 --memory 1g --network "container:$pg" --entrypoint sleep "$image" infinity >/dev/null
	(cd "$src" && d cp -q spike.bin "$harness:/spike")
	d exec "$harness" sh -c 'chmod +x /spike && mkdir -p /results'
	[ ! -e "$out/setup.json" ] || (cd "$out" && d cp -q . "$harness:/results")
	until d exec "$harness" pg_isready -q -h 127.0.0.1 -U pgadmin; do sleep 1; done
	git -C "$src" rev-parse HEAD
	;;
setup)
	spike -tickets "${2:-1000000}" setup
	fetch
	;;
case | sizes | statistics | all)
	spike -runs "${RUNS:-200}" ${EVERY:+-every} "$@"
	fetch
	;;
report) spike report ;;
down) d rm -fv "$harness" "$pg" ;;
*)
	sed -n '2,18p' "$0"
	exit 2
	;;
esac
