# Master keys of the secret store: rotate, recover, restore

Customers' credentials for outside systems are stored encrypted. Each has its own data key, and a **wrap** is that data key locked with a master key. There are two master key pairs, and each rotates on its own (ADR-023, RFC-049 §4):

| Pair | Locks | Opened by |
|---|---|---|
| `inbound` | what outside systems use to reach us (`inbound_hmac`) | `nava-inbound` (S34) |
| `outbound` | what we use to reach them (`ai_model_key`) | `nava-worker` (S86) |

The **public** half locks and is on `nava-core`. The **private** half opens. No service has a private file yet: until S34 and S86, only an operator uses one.

Rotate a pair once a year, when someone with access to a private file leaves, and on any suspicion. Nobody has to stop working: every secret can be opened at every moment.

## Rules

- **Two people hold offline copies of both pairs**, in two places. Never keep a copy with a database backup: together they open every secret.
- **No private file on the database host**, nor in its backup. On a single server, keep it on a volume that the backup leaves out.
- A private file is mounted alone, read-only, into the one service that needs it. Never mount its folder and never put a key in an environment variable. CI checks the compose files (`TestPrivateKeyMounts`).
- **Keep the command log for at least a year.** A rotation writes no audit entry, so the log is the only record.
- **If every copy of a private key is lost**, its secrets can't be recovered (see [Lost key](#lost-key)).

## Before you start

You need the repository folder of the running stack, a shell on the machine that runs `docker compose`, and the two offline places. The first keys come from `make dev-secret-keys` in development; elsewhere from step 1, without an old key.

On Windows, use Git Bash, and run `keygen` on Linux or in a folder that only you can open: Windows ignores the file mode 0600.

`NAVA_IMAGE_TAG` must be the tag that the stack runs with. Build the command's image once per release:

```sh
docker compose --profile secrets build nava-secrets
```

Set these. `OFFLINE_1` and `OFFLINE_2` are the two holders' folders:

```sh
PAIR=inbound                      # or outbound: one pair at a time
KEYS=deploy/compose/secret-keys   # the folder with the installation's key files
OFFLINE_1=/media/holder-1          # a full path
OFFLINE_2=/media/holder-2
HOLDER_1='First Person'
HOLDER_2='Second Person'
LOG=$HOME/nava-secrets.log        # keep it for a year
```

Then paste this in the same shell. **For the other pair, set `PAIR` and paste it again:** it also sets `OTHER`, the key of the pair you leave alone. `secrets` runs one command and adds its output to the log. `kek` prints the ids of the keys in a file. `db` runs a PostgreSQL program as the superuser.

<!-- kit: functions -->
```sh
KEYS=$(cd "$KEYS" && pwd)
case $PAIR in inbound) OTHER_PAIR=outbound ;; *) OTHER_PAIR=inbound ;; esac
OTHER=$(sed -n 's/^Kek-Id: //p' "$KEYS/$OTHER_PAIR-public.pem")
kek() { sed -n 's/^Kek-Id: //p' "$1"; }
secrets() {
  code=0
  out=$(MSYS_NO_PATHCONV=1 docker compose run --rm --no-deps -T --user "$(id -u):$(id -g)" "$@") || code=$?
  printf '%s\n' "$out" | tee -a "$LOG"
  return "$code"
}
db() { MSYS_NO_PATHCONV=1 docker compose exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) exec "$@"' sh "$@"; }
```

Every command prints JSON lines and ends with an exit code (`echo $?`):

| Code | Meaning | Do |
|---|---|---|
| 0 | Done | go on |
| 1 | Error, for example no database | fix it and run the same command again; that is always safe |
| 2 | Refused input, nothing changed | read `error` in the output |
| 3 | Finished, but some secrets were skipped | see [Exit code 3](#exit-code-3) |
| 4 | `status` has a finding | see [What status finds](#what-status-finds) |

## Rotate a pair

### Step 0. Check the start

<!-- kit: step0 -->
```sh
OLD=$(kek "$KEYS/$PAIR-public.pem")
for dir in "$OFFLINE_1" "$OFFLINE_2"; do
  [ -f "$dir/$PAIR-${OLD##*:}-private.pem" ] || cp "$KEYS/$PAIR-private.pem" "$dir/$PAIR-${OLD##*:}-private.pem"
  cmp "$KEYS/$PAIR-private.pem" "$dir/$PAIR-${OLD##*:}-private.pem"
done
secrets nava-secrets status --expect "$OLD" --expect "$OTHER"
```

**Check:** `cmp` prints nothing, and `status` ends with 0. If not, stop and clear the finding first.

### Step 1. Make the new pair and its offline copies

<!-- kit: step1 -->
```sh
(umask 077 && mkdir "$KEYS/new")
secrets -v "$KEYS/new:/new" nava-secrets keygen --pair "$PAIR" \
  --public-out "/new/$PAIR-public.pem" --private-out "/new/$PAIR-private.pem" \
  --holder "$HOLDER_1" --holder "$HOLDER_2"
NEW=$(kek "$KEYS/new/$PAIR-public.pem")
for dir in "$OFFLINE_1" "$OFFLINE_2"; do
  for half in public private; do
    cp "$KEYS/new/$PAIR-$half.pem" "$dir/$PAIR-${NEW##*:}-$half.pem"
    cmp "$KEYS/new/$PAIR-$half.pem" "$dir/$PAIR-${NEW##*:}-$half.pem"
  done
done
echo "old $OLD, new $NEW"
```

**Check:** the output has `key pair written` with both holders, and its `kek_id` is `$NEW`. Both holders have both new files. Don't go on without the copies.

### Step 2. Give the service the new private key beside the old one

<!-- kit: step2 -->
```sh
(umask 077 && cat "$KEYS/$PAIR-private.pem" "$KEYS/new/$PAIR-private.pem" >"$KEYS/new/both.pem")
mv "$KEYS/new/both.pem" "$KEYS/$PAIR-private.pem"
kek "$KEYS/$PAIR-private.pem"
```

**Check:** it prints two ids, the old and the new one. Then recreate the service that opens this pair (`docker compose up -d --no-deps --wait --force-recreate <service>`); a plain restart keeps the old file. Today there is none.

### Step 3. Lock with the new key

<!-- kit: step3 -->
```sh
[ ! -f "$KEYS/new/$PAIR-public.pem" ] || mv "$KEYS/new/$PAIR-public.pem" "$KEYS/$PAIR-public.pem"
docker compose up -d --no-deps --no-build --wait --force-recreate nava-core
docker compose exec -T nava-core wget -qO- http://127.0.0.1:9090/metrics | grep '^nava_secrets_sealing_key' | grep -F "$NEW"
```

`nava-core` is away for a few seconds if only one runs.

**Check:** the last command prints one line with the new id. With several `nava-core`, look at each. Go on when all of them show the new id.

### Step 4. Add a wrap under the new key to every secret

<!-- kit: step4 -->
```sh
secrets -e NAVA_SECRETS_PRIVATE_FILE=/run/nava-secrets/private.pem \
  -v "$KEYS/$PAIR-private.pem:/run/nava-secrets/private.pem:ro" \
  -v "$KEYS/$PAIR-public.pem:/run/nava-secrets/public.pem:ro" \
  nava-secrets rekey --pair "$PAIR" --to /run/nava-secrets/public.pem --expect "$NEW"
```

**Check:** it ends with 0, and `skipped` is 0. After 3, see [Exit code 3](#exit-code-3).

From here to the end of step 5, `status` ends with 4 and counts the old key's wraps as `unexpected_key`. That is normal. `no_wrap`, `no_expected_wrap` and `wrong_pair` must be 0.

### Step 5. Delete the wraps under the old key

<!-- kit: step5 -->
```sh
secrets nava-secrets drop --pair "$PAIR" --old "$OLD" --target "$NEW"
```

**Check:** it ends with 0. It never deletes a wrap of a secret that has none under the new key.

### Step 6. Take the old private key off the service

<!-- kit: step6 -->
```sh
secrets nava-secrets status --expect "$NEW" --expect "$OTHER" &&
  mv "$KEYS/new/$PAIR-private.pem" "$KEYS/$PAIR-private.pem" &&
  rmdir "$KEYS/new" &&
  kek "$KEYS/$PAIR-private.pem"
```

The private file changes only if `status` ends with 0. If it finds `unexpected_key`, a `nava-core` still locked with the old key: repeat steps 3 to 6.

**Check:** `status` ends with 0 and the last line is the new id alone. Then recreate the service that opens this pair, as in step 2.

To rotate the other pair now, set `PAIR`, paste the functions again and start at step 0.

### Step 7. A day later: check again, then destroy the old copies

<!-- kit: step7 -->
```sh
secrets nava-secrets status --expect "$NEW" --expect "$OTHER"
```

**Check:** it ends with 0. If it finds `unexpected_key`, nothing is lost: a `nava-core` locked with the old key until late. Repeat step 3, then see [Wraps under an old key](#wraps-under-an-old-key).

Keep the old offline copies until the last database backup made before step 6 has expired, because only the old key opens that backup. Then **both holders destroy theirs** (`$PAIR-<last part of the old id>-private.pem`).

### If you stop half-way

Nothing breaks. Set the variables and functions again. The ids are in the log and in the files:

- `NEW` is the `kek_id` of the last `key pair written` line, and `OLD` the other id in `$KEYS/$PAIR-private.pem`.
- Go on with the step you were at. Steps 3 to 7 can be repeated as they are, step 6 until it has moved the private file.
- To give up before step 3, delete `$KEYS/new` and put the old private file back from an offline copy.

## Exit code 3

Each skipped secret has a `secret skipped` line with a `reason`:

| Reason | Meaning | Do |
|---|---|---|
| `lock_timeout`, `deadlock`, `replaced_or_deleted` | A customer was changing it | run the same command again |
| `no_wrap_this_key_opens` | The private file lacks the key that locked it, or the secret has no wrap at all | run `status`. Under `no_wrap`: [restore the wraps](#deleted-wraps). Otherwise add the missing key to the private file, from an offline copy |
| `corrupt_wrap` | The wrap was changed or damaged | restore it from a backup ([Deleted wraps](#deleted-wraps)), or the customer enters the secret again |
| `no_wrap_under_target` (`drop`) | It has no wrap under the new key | run step 4 first |

Only the first row gets better by running it again.

## Wraps under an old key

After step 6 the service has only the new private key. A secret whose only wrap is under an older key doesn't open then, until you do this. It happens when a `nava-core` locked with the old key until late, or after you [restored wraps](#deleted-wraps) from a backup older than the last rotation. `status` counts these wraps as `unexpected_key`.

Each key that shouldn't be there has a `wraps` line with `"expected":false` in the output of `status`. Its `kek_id` begins with the pair, `inbound:` or `outbound:`. If neither holder has a file named after the last part of that id, someone else added the key: stop and tell security.

For each of these ids, set `PAIR` to its pair, paste the functions again and set `OLD` to the whole id:

```sh
OLD=inbound:local:s1:0123456789abcdef0123456789abcdef
```

Add a wrap under the key in use, with the old private key straight from an offline copy. The files of the services don't change, and nothing is recreated:

<!-- kit: old-rekey -->
```sh
NEW=$(kek "$KEYS/$PAIR-public.pem")
OLD_FILE=$OFFLINE_1/$PAIR-${OLD##*:}-private.pem
[ "$(kek "$OLD_FILE")" = "$OLD" ] &&
  secrets -e NAVA_SECRETS_PRIVATE_FILE=/run/nava-secrets/private.pem \
    -v "$OLD_FILE:/run/nava-secrets/private.pem:ro" \
    -v "$KEYS/$PAIR-public.pem:/run/nava-secrets/public.pem:ro" \
    nava-secrets rekey --pair "$PAIR" --to /run/nava-secrets/public.pem --expect "$NEW"
```

**Check:** it ends with 0, or with 3 and only the reason `no_wrap_this_key_opens`. Those secrets have no wrap, or one under yet another old key. Go on in both cases.

<!-- kit: old-drop -->
```sh
secrets nava-secrets drop --pair "$PAIR" --old "$OLD" --target "$NEW"
```

**Check:** it ends with 0. When all these ids are done, `status` no longer finds `unexpected_key` or `no_expected_wrap`:

<!-- kit: old-status -->
```sh
secrets nava-secrets status --expect "$NEW" --expect "$OTHER"
```

## What status finds

`status` counts wraps, it doesn't open them. **It ends with 0 also when someone swapped wraps for garbage**, and `rekey` skips nothing then. The only sign is that a secret doesn't open: see [Deleted or swapped wraps](#deleted-wraps).

Always give one `--expect` per pair in use, or the other pair's wraps count as `unexpected_key`. `--by-tenant` also lists tenants and kinds.

| Finding | Meaning | Do |
|---|---|---|
| `no_wrap` | Nobody can open the secret | [restore the wraps](#deleted-wraps); if that doesn't help, the customer enters it again |
| `no_expected_wrap` | It isn't locked with its pair's expected key yet | in a rotation, step 4. After step 6: [Wraps under an old key](#wraps-under-an-old-key) |
| `wrong_pair` | It has a wrap of the other pair, which its service can't open | nobody but an attacker or a bug makes one: tell security |
| `unexpected_key` | A wrap under a key you didn't name | between steps 4 and 5, normal. After step 6: [Wraps under an old key](#wraps-under-an-old-key) |

## Leaked private key

Whoever has a private file and a copy of the database, also an old backup, can read that pair's secrets. A rotation doesn't change that for old backups.

1. Rotate the pair now, all steps.
2. List the customers it concerns: `secrets nava-secrets status --expect "$OTHER" --by-tenant`. The `unexpected_key` lines are this pair's secrets.
3. Have **every one of those credentials changed at its provider**, and entered again.
4. Destroy the old offline copies as in step 7.

## Lost key

- **The service's file is gone:** copy it back from an offline copy, mode 0600, and recreate the service.
- **One offline copy is gone:** make a new one from the other. If it may be in someone else's hands, it is a leak.
- **Every copy is gone:** the secrets of that pair can't be opened again. Make a new pair (step 1), switch `nava-core` to it (step 3), and ask each customer to enter their credentials again; `status --by-tenant` lists them under `no_expected_wrap`. Tickets and the audit log aren't affected.

<a id="deleted-wraps"></a>

## Deleted or swapped wraps

The login `nava_rekey` can delete the wraps of every customer, or swap them for garbage under the right key id. It can't read a secret. **No audit entry is written**, because wraps aren't audited.

How you notice it:

- **Deleted:** `status` finds `no_wrap`. Run it once a week for that.
- **Swapped:** `status` ends with 0, but the secret doesn't open: the customer's connector fails with a correct credential. The same restore repairs it.
- Once services open secrets (S34, S86): connectors of many customers stop at once because their secret is "not found", and the metric `nava_secrets_no_wrap_total` rises.

**1. Change the login's password first,** or the wraps are deleted again. The new one is saved in `.env` before it is set, because the next `docker compose up` sets the password it finds there: without that, the stolen one works again. If your installation keeps its passwords elsewhere, save `NAVA_REKEY_DB_PASSWORD` there first and leave out the three `.env` lines. The other database passwords must be set as the stack has them, since `db-roles` sets them all.

<!-- kit: wraps-password -->
```sh
export NAVA_REKEY_DB_PASSWORD=$(od -An -N24 -tx1 /dev/urandom | tr -d ' \n')
(umask 077 && touch .env && awk '!/^NAVA_REKEY_DB_PASSWORD=/' .env >.env.new) &&
  echo "NAVA_REKEY_DB_PASSWORD=$NAVA_REKEY_DB_PASSWORD" >>.env.new &&
  mv .env.new .env &&
  docker compose run --rm --no-deps -T db-roles
db psql -X -v ON_ERROR_STOP=1 -U pgadmin -d nava -c "SELECT count(pg_terminate_backend(pid)) AS ended FROM pg_stat_activity WHERE usename = 'nava_rekey'"
```

**Check:** the output has `db-roles done`, and `grep -c '^NAVA_REKEY_DB_PASSWORD=' .env` prints 1.

**2. Load a backup into a separate database:** after a deletion the latest one from before it, after a swap the latest one you have (step 6 says when to try an older one). `BACKUP` is a `pg_dump` of the database `nava` in plain SQL. It holds customers' data, so only the superuser may connect.

<!-- kit: wraps-load -->
```sh
db createdb -U pgadmin wrap_restore
db psql -X -v ON_ERROR_STOP=1 -U pgadmin -d postgres -c 'REVOKE ALL ON DATABASE wrap_restore FROM PUBLIC'
db psql -X -q -v ON_ERROR_STOP=1 -U pgadmin -d wrap_restore <"$BACKUP" >/dev/null
```

If your backup is a copy of the whole server (`pg_basebackup`), start that copy as a second PostgreSQL 16, away from the running one, and run the `COPY … TO STDOUT` of the next block there, in its database `nava`. Skip this block and `dropdb`.

**3. Check the backup's keys, and save the wraps as they are now.** The next step replaces the wraps of **every** customer whose secret is in the backup, also of those who weren't affected. If the backup is from before a rotation, their secrets stop opening too, until [Wraps under an old key](#wraps-under-an-old-key) is done. That needs the old private keys, so first make sure that a holder still has them:

<!-- kit: wraps-check -->
```sh
SAVED=$HOME/wraps-before-restore-$(date -u +%Y%m%dT%H%M%SZ)
(umask 077 && db psql -X -v ON_ERROR_STOP=1 -U pgadmin -d nava \
  -c 'COPY (SELECT tenant_id, secret_id, kek_id, secret_version, wrapped_dek FROM tenant_secret_key) TO STDOUT' >"$SAVED") &&
  echo "saved $(grep -c . "$SAVED") wraps in $SAVED"
for id in $(db psql -X -At -v ON_ERROR_STOP=1 -U pgadmin -d wrap_restore -c 'SELECT DISTINCT kek_id FROM tenant_secret_key ORDER BY kek_id' | tr -d '\r'); do
  found=no
  for dir in "$OFFLINE_1" "$OFFLINE_2"; do
    file=$dir/${id%%:*}-${id##*:}-private.pem
    if [ -f "$file" ] && [ "$(kek "$file")" = "$id" ]; then found=$dir; fi
  done
  echo "backup key $id: $found"
done
```

**Check:** it prints `saved <number> wraps` (0 if all were deleted), and at least one `backup key` line, each with a holder's folder.

**If a line ends with `no`, no holder has that key.** Either its copies were destroyed, or an attacker invented the id. Put every id with `no` in `MISSING`, separated by spaces:

```sh
MISSING='inbound:local:s1:0123456789abcdef0123456789abcdef'
```

Then count the secrets in the backup that have no other key:

<!-- kit: wraps-count -->
```sh
db psql -X -At -v ON_ERROR_STOP=1 -U pgadmin -d wrap_restore -c "SELECT count(*) FROM (SELECT 1 FROM tenant_secret_key GROUP BY tenant_id, secret_id HAVING bool_and(kek_id = ANY (string_to_array('$MISSING', ' ')))) x"
```

- **0:** use the backup.
- **More:** so many secrets won't open after the restore. If you have another backup, run `db dropdb -U pgadmin wrap_restore` and go on from step 2 with that one. Otherwise these customers enter their secrets again.

If nobody knows the id, tell security.

**4. Copy the wraps back.** For each secret that hasn't changed since the backup, the wraps of the backup replace the ones it has now, which may be garbage. Nothing else in the database changes.

<!-- kit: wraps-copy -->
```sh
put_wraps() {
  {
    cat <<'SQL'
BEGIN;
CREATE TEMP TABLE w (LIKE tenant_secret_key) ON COMMIT DROP;
COPY w (tenant_id, secret_id, kek_id, secret_version, wrapped_dek) FROM STDIN;
SQL
    cat "$1"
    cat <<'SQL'
\.
DELETE FROM tenant_secret_key k USING w
WHERE k.tenant_id = w.tenant_id AND k.secret_id = w.secret_id AND k.secret_version = w.secret_version;
INSERT INTO tenant_secret_key (tenant_id, secret_id, kek_id, secret_version, wrapped_dek)
SELECT w.tenant_id, w.secret_id, w.kek_id, w.secret_version, w.wrapped_dek
FROM w JOIN tenant_secret s ON s.tenant_id = w.tenant_id AND s.id = w.secret_id AND s.version = w.secret_version;
SELECT s.tenant_id, s.kind, count(*) AS not_in_backup FROM tenant_secret s
WHERE NOT EXISTS (SELECT 1 FROM w WHERE w.tenant_id = s.tenant_id AND w.secret_id = s.id AND w.secret_version = s.version)
GROUP BY s.tenant_id, s.kind ORDER BY s.tenant_id, s.kind;
COMMIT;
SQL
  } | db psql -X -v ON_ERROR_STOP=1 -U pgadmin -d nava
}
WRAPS=$(mktemp)
db psql -X -v ON_ERROR_STOP=1 -U pgadmin -d wrap_restore \
  -c 'COPY (SELECT tenant_id, secret_id, kek_id, secret_version, wrapped_dek FROM tenant_secret_key) TO STDOUT' >"$WRAPS" &&
  put_wraps "$WRAPS" &&
  rm -f "$WRAPS" &&
  db dropdb -U pgadmin wrap_restore
```

**Check:** the output has `INSERT 0 <number>`, the number of wraps restored, then a table, and then `COMMIT`. After an error nothing has changed: run the block again. A customer who replaces a secret at that moment can cause one.

**Keep the table.** It counts the secrets stored or replaced after the backup, which no backup can repair. If wraps were deleted, `status` finds them in the next step. If they were swapped, `status` doesn't: ask these customers to enter theirs again, unless you know that they work.

**To undo it,** put the saved wraps back: `put_wraps "$SAVED"`. Secrets that had no wrap then keep the restored one. After several tries, the oldest `wraps-before-restore-*` file has the wraps from before the first one.

**5. See what is still missing.** Set `CURRENT` to the id of this pair's key in use:

<!-- kit: wraps-status -->
```sh
CURRENT=$(kek "$KEYS/$PAIR-public.pem")
secrets nava-secrets status --expect "$CURRENT" --expect "$OTHER" --by-tenant
```

- **0:** every secret has a wrap again. If wraps were swapped, the customers in the table still have to act.
- **`no_wrap`:** secrets stored or replaced after the backup. A backup can't bring them back. Ask the customers in the `finding by tenant` lines to enter them again.
- **`no_expected_wrap` and `unexpected_key`:** the backup is older than the last rotation. Go through [Wraps under an old key](#wraps-under-an-old-key) for each id with `"expected":false`. Both pairs can be affected.

**6. If the wraps were swapped, make sure that the secrets open.** Nobody knows when a swap happened, so the latest backup may already hold the garbage. If a customer's connector still fails with a correct credential, load an older backup and go on from step 2. An older one covers fewer secrets: those replaced since then keep the wraps they have. Stop when the secrets open, or when no older backup is left. Then the customers who are still affected enter theirs again.

**7.** Delete your working copies of the backups and all files `$HOME/wraps-before-restore-*`: each try made one. Find out how the password got out.
