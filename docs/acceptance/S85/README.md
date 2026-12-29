# S85 acceptance kit: the secret store and the connector registry

Story TICK-1661 · task TICK-1668 (P23-06) · ADR-023, RFC-049 §4.

**Result: PASS**, 123 checks on a fresh stack in GitHub Actions on 2026-12-29, at `5e33d76b1` (run 52496087811): [transcript](fresh-stack-run.txt).

## What you can now do

A customer's administrator sees which built-in connectors exist and switches one on or off for their own organisation. Our side can store a customer's credentials for outside systems so that a stolen database or backup doesn't reveal them, and can change the master keys while customers work. There is no screen, and no connector uses a stored secret yet: the kit uses API requests and a small program that stands in for those services.

## Try it

From the repository root:

```sh
make acceptance-s85
```

This deletes the stack's volumes, brings up a fresh stack and runs `scripts/acceptance/s85.sh` on it, about 30 minutes with the image build. You should see `PASS` on every line and a closing `s85-kit: PASS`. The GitHub workflow `acceptance-s85` runs the same target and uploads the transcript as the artifact `s85-acceptance-transcript`.

The kit signs in as `admin@tenant-a.test`, `alice@tenant-a.test` (not an admin) and `admin@tenant-b.test`. Until TICK-1898 it also signed in as an app, `kit-backend`. Such an account can't be registered any more (ADR-007-A3), so that part is gone from the kit; the transcript above still shows it.

## The checks

| # | Check | What you see |
|---|---|---|
| 1 | A's admin finds `webhook.generic`, off, and switches version 1 on. B's list still shows it off. Alice can neither list nor change | `[true,1,1]` for A, `[false,1,0]` for B, `403 forbidden` twice |
| 2 | An unknown connector, a version this release lacks, a configuration that doesn't fit and an outdated `If-Match` are refused and write nothing | `404 not_found`, `422 adapter_version_unsupported`, `422 adapter_config_invalid`, `412 version_conflict`, and the same rows and audit entries as before |
| 3 | An operator follows the seven steps of `docs/operator/secret-keys.md` for the inbound pair while every secret is read ten times a second and one in three is replaced twice a second. Then the same for the outbound pair | `loop: … 0 failed`, at least 4 wraps added and 4 deleted per pair, `status` ends with 0, and after the first rotation the outbound pair has its old key |
| 4 | A database dump from before the rotation opens with the old private keys and not with the new ones. The stored values are nowhere in the dump, the logs of all services, the command log or the audit exports of A and B | `12 opened`, then `0 opened, 12 refused`; `marker found in 0 of 5 forms` for each file. A file that does have a marker is found first |
| 5 | The CI check refuses a private key on a service that may not have it, `nava-core` included | `--- PASS` for `TestPrivateKeyMounts` and each wrong case in `TestPrivateKeyMountsFixtures` |
| extra 1 | Someone with the login `nava_rekey` deletes every wrap, and the only backup is older than both rotations. The runbook changes the login's password, restores the wraps and brings them under the keys in use with the old offline copies, for both pairs. The stolen password stays refused after `docker compose up -d` in a shell that doesn't know the new one | `password authentication failed`, 4 wraps added and 4 deleted per pair, `8 opened`, `4 without a wrap` (replaced after the backup) |
| extra 2 | The login swaps every wrap for garbage. The same old backup repairs it | `8 with a damaged one`, then `8 opened` |
| extra 3 | Every wrap is deleted, and the backup is recent. It also holds a wrap that the attacker added under an invented key. The runbook's check says `no` for that key, and counts 0 secrets that depend on it, so the backup is used. Without the holders' folders it says `no` for every key and counts all 12 secrets. The 7 secrets stored or replaced after the backup need the customer | `12`, then `0`; `9 opened`, `7 without a wrap`, and all after those are entered again |
| extra 4 | Every wrap is swapped, and the backup is recent. Then the runbook's undo, `put_wraps "$SAVED"`, puts the saved wraps back | `status` ends with 0 although no secret opens; after the restore all 16 do; after the undo the wraps are exactly the saved ones |
| each restore | Before it, `wraps-check` saves the wraps as they are and looks for the private key of each key in the backup with the holders | `saved <number> wraps`, and a folder on each `backup key` line, except for the invented key in extra 3 |
| last | The kit's own database login is gone, also after a run that fails half-way | `0\|0\|0\|0`: logins, policies, table rights, databases |

Step 3 runs the runbook itself: `s85.sh` takes each block after a `<!-- kit: … -->` comment from the page and runs it as written. If the page is wrong, the kit fails. It does step 7 at once instead of a day later, and takes the image that `fresh-stack.sh` built instead of building it again.

## Follow the runbook by hand

With a fresh stack up (`make dev-ca`, `sh scripts/acceptance/fresh-stack.sh`) and `NAVA_IMAGE_TAG` set as it says:

1. `sh scripts/acceptance/s85.sh prepare` stores 12 secrets.
2. Optional, in a second terminal: `sh scripts/acceptance/s85.sh loop /tmp/stop` works on them until `/tmp/stop` exists. No other single command runs meanwhile.
3. Follow [`docs/operator/secret-keys.md`](../../operator/secret-keys.md) for one pair, then the other. `sh scripts/acceptance/s85.sh open` shows that every secret opens.
4. For deleted wraps: make a backup (`db pg_dump -U pgadmin nava >backup.sql` with the runbook's `db`), run `sh scripts/acceptance/s85.sh attack`, follow "Deleted or swapped wraps", then `open` again. `swap` instead of `attack` puts garbage in their place. A backup made before step 3 also takes you through "Wraps under an old key". The runbook writes the new password to `.env`, and the kit's commands read it there.

## The kit's program and login

`docs/acceptance/S85/seed/` is run by its file names, because `docs/` isn't part of the Go module. It isn't in `cmd/` or in an image. The kit runs its tests.

- **Values:** `s85-marker-value.<tenant>.<kind>.<random>`, three of each kind (`inbound_hmac`, `ai_model_key`) for tenants A and B. The search looks for the first part as text, in hex and in base64.
- **Writes** run as `nava_app`, in the name of a user of that tenant.
- **Reads** run as `s85_kit_reader`, a login with a random password that may only `SELECT` from `tenant_secret` and `tenant_secret_key`, one tenant at a time. `s85.sh` makes it at the start and removes it at the end, however the run ends. It isn't in a migration or in `db/grants.yaml`. After a killed run: `sh scripts/acceptance/s85.sh clean`.
- PostgreSQL publishes no port, so the kit forwards one to `127.0.0.1:25432` (`S85_PG_PORT`) while it runs.

## Isolation check

Each `open` also asks for every secret as the other tenant, and every one is "not found". Tenant B's connector list doesn't change when A switches one on.

## Not included

- A screen for connectors, and connectors that use a stored secret: `nava-inbound` gets the inbound private key in S34, `nava-worker` the outbound one in S86.
- The names of the two people who hold the offline copies: TICK-1675, the first line of `docs/operator/go-live.md`.

## Known limits

- Services that open secrets don't exist yet, so step 2 and 6 of a rotation have no service to recreate. The kit's program reads its key files again for each call instead.
- The restore is tried with a `pg_dump`. For a copy of the whole server the runbook says how, but the kit doesn't do it.
- The rotation changes the development keys in `deploy/compose/secret-keys/`. The kit puts your `.env` and the password of `nava_rekey` back when it ends.
