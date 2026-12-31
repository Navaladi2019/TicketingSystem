# Retire the old integration accounts

[ADR-007-A3](../adr/ADR-007-A3-operators-create-no-ticket-sign-in.md). Until this release our staff could register an **integration account**: a sign-in with which a customer's own program reads and writes tickets. Whoever registered one saw its password. This upgrade switches all of them off, and an app that the customer installs takes their place. Do this once per installation. The ADR wins over this page.

**The installation counts as upgraded only when step 6 has passed.** Until then the risk AR-TICK-1733-01 stays open there.

| Who | Does |
|---|---|
| **The operator who runs the upgrade** | Steps 1 to 4 and 6, and writes to the customers |
| **Someone with Keycloak's own administrator sign-in** | Step 5. The checks in step 6 need that password too |
| **The CTO** | Decides when step 1 finds an account that a real customer uses |

The commands are for the compose stack, from the repository directory. Elsewhere, do the same with your own tools.

## 1. List the accounts

Open the database as its superuser, `pgadmin`. **No other account will do:** some are refused, and others see the accounts but not that a customer has enabled them, so the list looks harmless.

```sh
docker compose exec postgres sh -c \
  'export PGPASSWORD="$(cat /run/pg_superuser_password)"; \
   exec psql -h /var/run/postgresql -U pgadmin -d nava "$@"' \
  sh -v ON_ERROR_STOP=1
```

```sql
SELECT r.client_id, r.display_name, r.created_by, r.created_at, c.tenant_id, c.state
FROM embedding_client_registry r LEFT JOIN embedding_client c USING (client_id)
WHERE r.kind = 'integration';
```

`state` is the customer's own switch: `enabled`, `disabled`, or empty if its administrator never touched the account. An account that was never enabled has no `tenant_id` here. This query finds it in the platform log, and shows which accounts are still `active`:

```sql
SELECT r.client_id, r.state, d.entry ->> 'value' AS tenant_id
FROM embedding_client_registry r
LEFT JOIN platform_audit_log l
  ON l.subject_type = 'embedding_client_registry' AND l.subject_key = r.client_id AND l.action = 'create'
LEFT JOIN LATERAL json_array_elements(l.detail) AS d(entry) ON d.entry ->> 'path' = '/tenant_id'
WHERE r.kind = 'integration'
ORDER BY r.client_id;
```

**Attach both results to the upgrade's issue.** Step 4 compares with them.

| The first list shows | Do |
|---|---|
| No row, or no row with `state = enabled` | Go on with step 2 |
| An enabled account of a test or demo tenant | Tell whoever uses it, then go on with step 2 |
| **An account that a real customer has enabled** | **Stop. Don't upgrade. Tell the CTO**, who looks again at whether these accounts are removed. If they are, send the [notice](#notice-to-a-customer) and wait for its date |

## 2. Stop the old `nava-onboard`

```sh
docker compose stop nava-onboard
```

**Success:** `docker compose ps nava-onboard` lists nothing running. If it kept running, it could still create an account in Keycloak before the database refuses it.

## 3. Migrate, then start the new release

**Get the new release and build its images first.** The migration is inside the image `nava/nava-db`, and `docker compose run` doesn't rebuild an image that exists. With an old one, everything below would exit 0 and retire nothing.

```sh
git fetch --tags origin && git checkout <the new release>
docker compose build
```

Then migrate, and start **every** service of the new release:

```sh
docker compose run --rm migrate
docker compose up -d
```

If your installation starts with extra `-f` files, a `--profile` or `NAVA_IMAGE_TAG`, use the same ones in every command of this page. If you pull images instead of building them, pull all of them before the migration.

The migration retires every account in one transaction: all of it happens, or nothing. **Success:** all four commands exit 0. **If one fails, don't run the next.** If the migration stops with `lock timeout`, nothing was changed: run it again. For any other error, leave `nava-onboard` stopped and tell the Technical Lead.

## 4. Check that they are retired

As `pgadmin`, as in step 1:

```sql
SELECT r.client_id, r.state, l.occurred_at AS retired_at, l.actor_system, l.action
FROM embedding_client_registry r
LEFT JOIN platform_audit_log l
  ON l.subject_type = 'embedding_client_registry' AND l.subject_key = r.client_id
 AND l.actor_system = 'migration:adr-007-a3' AND l.action = 'state_change'
WHERE r.kind = 'integration'
ORDER BY r.client_id;
```

**Success:**

- the same accounts as in step 1, every one with `state = retired`;
- exactly one log entry (`migration:adr-007-a3`, `state_change`) for each account that was `active` in step 1. An account that was already `retired` has none.

An old password stops working at the next request: the program gets 403 `client_not_enabled`. The next group sync, at most 5 minutes later, also closes the account, and then the answer is 401. This lists the accounts that are still open; after that sync it must return no row:

```sql
SELECT tenant_id, id FROM principals WHERE kind = 'integration' AND deleted_at IS NULL;
```

If a real customer had an account enabled, send the [message after the upgrade](#after-the-upgrade) now, before step 5.

## 5. Delete the accounts in Keycloak

Only after step 4. List what is left:

```sh
read -rs KEYCLOAK_ADMIN_PASSWORD; export KEYCLOAK_ADMIN_PASSWORD   # never inline: it would land in shell history
KEYCLOAK_URL=<keycloak admin URL> node tools/realm-upgrade/realm-upgrade.mjs --check-integration-clients
```

Use `https://` for any remote `KEYCLOAK_URL`. On the compose stack it is `http://127.0.0.1:18081`: with `localhost` the check can stop with `FAILED: fetch failed`, because Keycloak listens on 127.0.0.1 only. The check only reads. It prints one line for each account, `integration client "<id>"`, enabled or not, then `FAILED: … client(s) left, named above`, and exits 1. It leaves out host applications and Keycloak's own accounts.

Then, for each one, in Keycloak's admin console, realm `nava`, signed in as Keycloak's own administrator: **Clients** > the client > **Action** > **Delete**. Its service account goes with it.

A name that wasn't in step 1's list comes from a registration that stopped halfway. Delete it too, and say so on the upgrade's issue.

**Never delete a row of `embedding_client_registry`,** not even a retired one. The row is how group sync knows that an account belongs to a program. Without it, group sync would treat an account that is still in Keycloak as a person.

## 6. Run the check until it passes

Run the command of step 5 again. **Success:** it prints `realm-upgrade: no integration clients left` and exits 0. Attach the output to the upgrade's issue.

| Output | Meaning |
|---|---|
| `integration client "<id>"`, then `client(s) left`, exit 1 | Still there: repeat step 5 for it |
| `FAILED:` and any other reason, exit 1 | Something couldn't be read, for example because of a wrong password. **That is never a pass.** Correct it and run the check again |

## Notice to a customer

Only after the CTO has decided. The operator who runs the upgrade sends it to the customer's administrators, **at least 30 days before** the date, and again **5 working days before**.

> Subject: The account "\<client id\>" stops working on \<date\>
>
> Hello \<name\>,
>
> On \<date\> we switch off the account "\<client id\>", with which a program of yours signs in to our ticket system. From then on that program can't read or change tickets.
>
> An app replaces it. You install the app yourself, and only you see its key. \<Choose one: "Apps can work with tickets now, so you can change over before that date." / "Apps can't work with tickets yet. We'll write to you as soon as they can. Until then your program has no access."\>
>
> Why: our staff registered this account and could see its password at that moment. We no longer want anyone but you to hold such a password.
>
> Please tell us who looks after this program, and whether the date causes you a problem.

Apps can work with tickets once S91 is installed. Until then, choose the second sentence.

### After the upgrade

> Subject: The account "\<client id\>" is switched off
>
> Hello \<name\>,
>
> The account "\<client id\>" has been switched off since \<date and time\>. Its password no longer works.
>
> We can't show you whether anyone else ever used that password: changes made with the account are in your audit log, but reading tickets wasn't logged. If you see a change there that your program didn't make, please tell us.

## Rolling back

Going back to the older release leaves the accounts retired, but **an older `nava-onboard` can register new ones again.** So roll back only with a date for going forward again, written on the upgrade's issue. After going forward, do this page again from step 1.
