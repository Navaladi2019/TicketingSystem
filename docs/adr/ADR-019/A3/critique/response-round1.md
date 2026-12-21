# Response, round 1

By the Solution Architect, to the [three reviews](.) and the [CTO ruling](cto-ruling-round1.md).

**Blocking: all five accepted**

| Item | Result | What A3 says now |
|---|---|---|
| **TA-1** · what counts as a change | Accepted, with your addition | A3-7 and the new section "What counts as a change" use the Technical Architect's text. If a criterion in the current version names an input the pin doesn't have: 409 `action_changed`. I apply that rule when the step starts as well, so such an action isn't offered to the model. Security's dissent is recorded. Tests A3-T8 and A3-T14 |
| **TA-2** · `round_robin` cursor | Accepted | New rule A3-16: the key and a foreign key include `entity_definition_id`. The failing case is added to CI-6 |
| **Security 1** · hidden field under its column name | Accepted, refused at publish | A3-8 lists the only conditions criteria may use: `all`, `any`, `not`, `field`, `param`, `member_of`, `in_group_param`. The effective mask applies, computed category masks included. The warning uses the same check. A3-T5 has both cases |
| **Security 2** · the accepter must be a person | Accepted as worded, for every suggestion | A3-10: `principals.kind = 'user'`, read in the transaction, on accept and on run; otherwise 403 and no signal. A3-T9 |
| **PG-1** · read after the lock | Accepted as worded | The text is under "Locks", and it names `Store.Publish`, whose read order must change. A3-T3 has the test |

**One step beyond the ruling on Security 1:** publish also refuses `under` and `shared` in criteria. They read the record without naming a field, so a comparison of names would miss them too. The cost: a criterion can't say "the caller is this record's requester". Access rules can. Rule conditions aren't affected.

**Non-blocking: all accepted, none rejected or deferred**

| Item | What changed, and why |
|---|---|
| **Security 1** · order of checks | New section "Order of checks": write access comes before criteria. The Low rating of `-04` depends on it. A3-T6 |
| **Security 2** · disabled people | `in_group_param` refuses them too, as A1-1 does for `fixed` |
| **Security 3** · operator command as an exception | Named in A3-1. Its audit entry names the command, so it can be told apart from onboarding |
| **Security 4** · the command's checks | It runs A3-4's checks and takes the same lock as `PUT`. The fields are found through `fixed_columns` |
| **Security's edits** to `-01` and `-02` | Both in. Removing an action and runs that can't be stopped are in `-01`. All three routes, the new trigger and the publish warning are in `-02` |
| **TA-3** · a republish adopts other changes | Workflow publish lists each action it uses whose content differs from the previous pin. Otherwise nobody would see them |
| **TA-4** · way out on a retry | Stored with the idempotency key and returned. S81 adds the column. A3-T10 has the case |
| **TA-5** · cache size | Limited by bytes, 64 MiB per process by default. That figure is chosen, not measured |
| **TA-6** · large audit entry | Accepted as it is. The version's row and hash are the full record, and A3 says so |
| **`AR-TICK-1595-03`** (Technical Architect) | Corrected: runs already started can't use a changed action at all |
| **PG-2** · deadlock between two runs | One transaction per type. A3-T11 |
| **PG-3** · the report reads more each year | `rules` steps get a pin too, only as a record. Versions without a pin are skipped. The task shows its query plan |
| **PG-4** · `\u0000` and duplicate keys | Refused as `invalid_actions`, with scenarios |
| **PG-5** · loading the whole document | The version number is read first, and `doc` only if it isn't cached |

**Found while revising:** `nava_worker` can't read `principals.kind` or `enabled` yet, and A3-9 and A3-10 need both. A1 already grants them in S81. A3 now says that the first story to need them adds them, because S40 waits for S80 and not for S81.
