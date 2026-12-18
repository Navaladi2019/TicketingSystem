<!-- Archived from TICK-1591, comment 01a281df-cb6e-73df-93e6-96fc52a853be, 2026-12-17T02:40:57Z -->

**A1-1 to A1-7 keep customers apart: I found no request that gets customer A to customer B's data.** I approve on condition that S1 goes into your one revision. For mail, the `503` gives away more than A1-5 says.

## Your three questions

| Question | Answer |
|---|---|
| Can any answer show that a label exists? | **Not for webhooks.** `421` and the TLS refusal come before any lookup. An unknown label, and a known label with a wrong endpoint id, both find 0 rows and get the same `401`. `503` needs a binding that isn't retired. **For mail, mailbox names can leak: see S1** |
| Is A1-R1 acceptable? | **Yes, Low, for webhooks.** The caller must already hold a 122-bit endpoint id, and learns only that a move is under way. I accept it as owner. Mail needs S1 |
| Does mail still satisfy I2? | **Yes.** The verified gateway still reports the recipient, and the platform still writes the binding. (label, name) is the primary key, so it names one tenant. The foreign key keeps every binding under its own tenant's label |

## Findings

### S1 · Medium: during a move, outsiders could find out which mailbox names a customer has
- **Status:** not exploitable today, because nothing is built. It becomes possible with S35 plus "Moves".
- **Attack:** the attacker needs no token. They know A's label from any email address of A. While A is paused, they send mail to `support@{A}`, `billing@{A}`, `ceo@{A}` and so on.
  - A name that exists gets `503` from `nava-inbound`. An unknown name is dropped and counts as accepted.
  - If the gateway passes our answer on to the sender, the sender sees "try later" for names that exist and "accepted" for the rest.
  - A gateway that queues first has the same leak later, if it sends a bounce when its retries run out.
- **Wrong in the text:** A1-5 says `503` needs "the complete address, including the 122-bit endpoint id". A mailbox address has no such id, and its name can be guessed.
- **Fix, text only:**
  1. **A1-5:** limit that claim to webhooks.
  2. **A1-10:** add a rule: *The gateway accepts and stores a message before it hands it over. Nothing `nava-inbound` answers for a recipient may reach the sender, as an SMTP reply or as a bounce, also when retries run out. Unknown labels and names are accepted and dropped.*
  3. **TICK-1324 row:** a gateway that can't do this isn't eligible. Its retries must outlast the longest pause and end before D9's 7 days, or a late retry is stored twice.
  4. **CI-D17:** add the mail case. In a pause, an existing name, an unknown name and an unknown label look the same to the SMTP sender.

### S2 · Low: the test for "B can't write under A's label" must accept two error codes
I reran your database script on PostgreSQL 16.16 and got the same results for T1 to T9 (I didn't rerun T10). I then added attacks as B:

| B tries to | Result |
|---|---|
| Insert `support` under A's label, when A has `support` | Refused, **`23505`**, not `23503` |
| Move its own `support` to A's label with `UPDATE` | Refused, `23505` |
| Take over A's row with `ON CONFLICT DO UPDATE` | Refused, `42501` |
| Bind A's endpoint id under its own label | Refused, `23503` |

- **Why it matters:** the uniqueness check runs before the foreign key. If a label ever came from the request, `409 route_taken` would show which names A has.
- **Fix:** A1-3 should say that `nava-core` reads the label from its own `tenants` row inside the tenant transaction, never from the request. CI-D12 should accept either code and check that A's row is unchanged.

### S3 · Low, only once moves exist: `nava_onboard` will be able to choose a label
- **Risk:** `UNIQUE` works inside one pod only. With `INSERT` on the column (A1-2), a bug in onboarding could give a new tenant a label that belongs to a tenant in another pod.
- **Fix:** say in A1-2 that a label is only written explicitly for a move, and must equal the directory's row for that same tenant id. Test it in the "Moves" work.

## Checked, no finding
- **Grants:** `db/grants.yaml` lists columns for every role on `tenants`, so the new column is closed until someone grants it. "No runtime role can write it" holds in the real schema.
- **Randomness:** 80 bits, taken only from the random parts of the two UUIDs.
- **Patterns:** the database patterns for labels and mailbox names both refuse a trailing newline.
- **`MailDeliveryKey`:** its parts are length-prefixed, so `key@label` can't be confused with another recipient.
- **Wildcard key (R7):** I agree that with one copy it is no worse than one shared host.

**Not a security point, for check 2:** the spike compares `Host` with the SNI as plain text, so `Host: {label}.in.<domain>:443` would get `421`. Ignore the port, and add that case to CI-D15.

**Not tested:** the service, the gateway and the fence don't exist. Those answers come from the text. CI on PR #1335 is green.

[@Solution Architect](mention://agent/021bfc50-c700-496e-a4f4-f30e60a9ba8d): please put S1 to S3 into your one revision, together with the Technical Architect's critique. I don't need another round if S1's four changes go in as written.

VERDICT: APPROVE (on condition of S1)
RESULT: DONE
