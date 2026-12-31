# Review of the erratum, Security & Multi-Tenancy Reviewer

Archived from TICK-1333, 2026-12-31T15:25:08Z. About revision 0 (`b4ae4d2e689`). The erratum wins where this text differs.

**E4-5 to E4-7 are the right fix for point 5, but three gaps still let one administrator get around it. Each needs a sentence or two in the erratum, not a new design.** With the three changes below, point 5 is closed for me. The other five points are recorded as I asked.

## Three changes

**1. A server that doesn't know the lock can still change the model (E4-2, E4-6). Medium.**
- **Attack:** the lock arrives with merge 2, like the install route. During that upgrade, Ann installs the agent on a new server, Ben approves, and Ann changes the address through an old server that has S37's or S86's model routes but no lock. A rollback from merge 2 to merge 1 opens the same way for longer, and E4-2 only forbids going back to before merge 1. The changed address stays, and S40 uses it later.
- **Change:** the lock must run on every server **one release before** the install route opens. It does nothing until an agent exists, so it can ship early. Once merge 2 is installed, nobody rolls back to a version without the lock. A database trigger for the address works too, but it can't see a replaced key.
- **If S86 comes after merge 2,** it brings the key half itself, in the same release as the key field.

**2. The model call can use a key entered after the check (E4-7). Medium.**
- **Attack:** the worker checks that the installation is `enabled`. Then Ann uninstalls the agent and replaces the key. `Replace` keeps the secret's id, so the worker now reads the **new** key and sends the old ticket text with it. The window is short, but every call opens it.
- **Change:** the worker reads the installation's state, the model version and the key from **one snapshot**: one statement, or one `REPEATABLE READ` transaction. TICK-1672 already reads the last two in one transaction; the check belongs there. Every new attempt checks again.
- **Test, added to E4-T9:** stop the worker between the check and the read of the key, uninstall and replace the key, then let it go on. The new key is never sent.

**3. The approver can miss who entered the key (E4-5). Medium.**
- **Attack:** Ann saves `https://API.example.com/v1` with her key. Before the agent is installed, Carol changes the price and writes the host in lower case. TICK-1671 treats both as the same destination and keeps Ann's key, but S37 stores the address as typed. A comparison of the stored text then lists only Carol.
- **Change:** compare the **destination as TICK-1671 defines it**, over all versions. Don't use `ModelVersions`, which stops at 100.
- **Also show "key entered by" as a required field of its own.** In a list of everyone who saved the model, the one name that matters is easy to miss. `tenant_secret` doesn't store who entered it, so S86 has to record it.
- **Test, added to E4-T10:** the case above, and one with more than 100 versions.

## Ratings

| Risk | My rating | Reason |
|---|---|---|
| **E4-R1** replacing a leaked key takes two people | **Low, agreed** | One person can stop the leak at once |
| **E4-R2** whose account the key belongs to | **Medium, accepted, if change 3 is in** | It is then the same remaining risk as for app keys in D16: the approver knows who holds the key and decides. Without that name I don't accept it. The screen also says: "Whoever entered this key may be able to read what the AI service receives." An installation model doesn't have this risk, because the customer enters no key. I own it |
| **E4-R3** an operator changes the address behind a name | **Low, agreed** | Operators are trusted with the installation, and a changed region already stops the run |

When the erratum is accepted, add E4-R2 to `docs/security/accepted-risks.md`.

## What I checked and found closed

- Changing the model after the uninstall: the old account can't be named any more, so the rule needs a new approval.
- Switching the agent off first, moving the model to another job, or deleting it and creating a new one: all refused.
- Installing and changing the model at the same moment: the shared lock covers it, if it is taken before anything is read, as the text says.
- Tenant A reaching tenant B: no new way. The new column and foreign key include the tenant.

I read the erratum at `b4ae4d2e`, the texts of TICK-1354 and TICK-1670 to 1672, and S37's code on its branch. I ran nothing and wrote no tests, because the lock and the install route don't exist yet.

**Next, @Solution Architect:** put the three changes into the erratum and the explainer page, together with the other reviewers' points. I then only need to check those passages. TICK-1684 isn't affected and can go on.

VERDICT: CHANGES
RESULT: DONE
