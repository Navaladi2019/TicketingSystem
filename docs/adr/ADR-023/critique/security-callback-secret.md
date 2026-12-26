<!-- Archived from TICK-1325 comment 01a2ad29-30aa-703b-8fe3-bb30a3861bac, 2026-12-25T12:24:47Z. Mention links are shown as plain names. -->

## Security check: the callback secret in ADR-023 (ADR-011-A2 / S43 row)

**VERDICT: CHANGES**, to that one row. Storing two readable copies opens no path between tenants, but the second copy isn't needed. **If the text below goes in as written, treat this as APPROVE. I don't need to look again.**

### The form I want: one readable copy and a hash

| Who | Holds |
|---|---|
| `nava-worker` | The secret itself, encrypted under the **outbound** pair, because it must send it to the agent |
| `nava-inbound` | **Only its SHA-256**, in the endpoint's row, which it can already read |

- **Why a plain hash is enough:** we generate the secret from 256 random bits, so it can't be guessed from its hash. It needs no salt or pepper, and `nava-inbound` doesn't hold the pepper anyway.
- **What it gains:** the hash can't be used to call us, so a stolen database plus the inbound key reveals no callback secret. Key rotation has one wrap to handle instead of two. `nava-inbound` also needs no unlocking step for these calls.
- **Limits:** this works only for `a2a-bearer`. An `hmac-sha256` webhook needs the real secret to check a signature. A taken-over `nava-inbound` would still see secrets in the calls it receives.

### Rules that keep the two in step

1. **Written together.** `nava-core` writes the encrypted secret, the hash, the ADR-011 D8 fingerprint and the audit entry in one transaction.
2. **Rotation always uses `Put`, never `Replace`.** `Replace` would change the secret without changing the hash. Refuse it for this kind.
3. **`previous` is only a hash with an end time**, at most 7 days. We never send the old secret again, so its encrypted copy is deleted in the rotation's transaction.
4. **After a leak or a changed agent address,** there is no `previous`, as A2-4 says. We generate the new secret ourselves, so D4's `422 credential_required` doesn't apply here.
5. **Deleting the endpoint** removes the hashes, the fingerprint and the encrypted secret in one transaction.
6. **A database `CHECK`:** an `a2a-bearer` endpoint has both a current hash and a `credential_ref`. Any other scheme has no hash.

### Text for ADR-023

> **ADR-011-A2, S43.** We generate an external agent's callback secret (256 random bits). It is stored **once**, as kind `a2a_callback` under the outbound pair, and only `nava-worker` can open it. `nava-inbound` holds only its SHA-256, in `inbound_endpoint`, and compares the SHA-256 of the presented secret in constant time with the current and previous hash. The secret, hash, fingerprint and audit entry are written in one transaction. Rotation uses `Put`; `Replace` is refused for this kind. The previous slot is a hash with an end time of at most 7 days, and the old encrypted secret is deleted at rotation. A changed agent address generates a new secret with no previous slot, instead of D4's `422`. Deleting the endpoint deletes all of it. A `CHECK` requires both a hash and a `credential_ref` for `a2a-bearer`, and no hash for any other scheme. No API answer, log, audit entry or export contains the hash.

Also list ADR-011-A2 **A2-3** among the amendments: it now compares hashes, not the secret values.

**Tests, owned by S43:**
- The secret sent by the worker passes at `nava-inbound`, before and after a rotation.
- The old one passes until its end time, then gets the uniform `401`. After a rotation without `previous`, it gets the `401` at once.
- Sending the stored hash itself as the secret gets the `401`.
- A failure at any point of a rotation leaves the old secret and hash both working.
- `nava_inbound` can't read a secret of kind `a2a_callback`.

**Basis:** I read ADR-023 on the PR branch (`c372fc6`) and ADR-011-A2 on `main`. S43 isn't built, so there is nothing to test yet.

RESULT: DONE
VERDICT: CHANGES
