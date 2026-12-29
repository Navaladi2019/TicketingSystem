#!/bin/sh
# Development keys of the secret store (ADR-023 D3), called by `make dev-secret-keys`:
# the inbound and the outbound key pair and the fingerprint pepper, in KEY_DIR
# (default deploy/compose/secret-keys, git-ignored). It keeps what exists and never
# overwrites a key: secrets stored under a lost key can't be opened again. For new
# keys, delete the stack's volumes and this folder together.
set -eu
cd "$(dirname "$0")/../.."
dir=${KEY_DIR:-deploy/compose/secret-keys}
die() { echo "dev-secret-keys: $*" >&2; exit 1; }
for f in inbound-public.pem inbound-private.pem outbound-public.pem outbound-private.pem fingerprint-pepper; do
	[ ! -d "$dir/$f" ] || die "$dir/$f is a folder: docker makes one when the stack starts without the keys. Stop the stack, delete it and run this again"
done
mkdir -p "$dir"
chmod 700 "$dir"
for pair in inbound outbound; do
	public=$dir/$pair-public.pem private=$dir/$pair-private.pem
	if [ -f "$public" ] && [ -f "$private" ]; then
		echo "dev-secret-keys: the $pair pair exists already"
		continue
	fi
	[ ! -e "$public" ] && [ ! -e "$private" ] || die "only one half of the $pair pair is in $dir: restore the other one, or delete the stack's volumes and $dir"
	NAVA_ENV=dev go run ./cmd/nava-secrets keygen --pair "$pair" --public-out "$public" --private-out "$private"
done
pepper=$dir/fingerprint-pepper
if [ ! -f "$pepper" ]; then
	# Readable by all, like the public keys, because nava-core runs as another user
	# in its container. The folder is closed to other users of this machine.
	od -An -N32 -tx1 /dev/urandom | tr -d ' \n' >"$pepper.part"
	chmod 644 "$pepper.part"
	mv "$pepper.part" "$pepper"
	echo "dev-secret-keys: pepper written"
fi
