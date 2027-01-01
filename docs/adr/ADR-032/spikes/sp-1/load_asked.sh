#!/bin/sh
# The repeat run's two databases, nava_half and nava_worst: sh load_asked.sh <container> <n>
set -eu
cd "$(dirname "$0")"
export MSYS_NO_PATHCONV=1
sh load.sh "$1" "$2"
q() { docker exec -i "$1" psql -X -q -v ON_ERROR_STOP=1 -U pgadmin -d "$2" ${3:+-v worst="$3"}; }
for c in "half 0" "worst 1"; do
    echo "--- ${c% *}"
    echo "DROP DATABASE IF EXISTS nava_${c% *} WITH (FORCE);" | q "$1" postgres
    echo "CREATE DATABASE nava_${c% *} TEMPLATE nava STRATEGY file_copy;" | q "$1" postgres
    q "$1" "nava_${c% *}" "${c#* }" < 04_asked.sql
done
