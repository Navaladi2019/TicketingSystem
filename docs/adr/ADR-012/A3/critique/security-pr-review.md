# Review of ADR-012-A3 (PR #1559): Security & Multi-Tenancy Reviewer

Posted on TICK-1876, 2026-12-28. Copied unchanged.

**Security: keep "nothing" for `update_record` without `on_rejected`, and record the gap as a Low risk that I own. TICK-1881 doesn't have to change.** My three corrections and R4 to R8 are in PR #1559 as I meant them.

I read the PR at `56f3151` and the write code on `main`. I ran no test.

## 1. `update_record` without `on_rejected`

**Decision: `Reads` stays empty. Severity: Low.**

**What a reader can learn:** the step sets fixed values, and the write then validates the whole ticket. A type's schema may contain a rule across fields, such as "if `salary` is over 100,000, `approver` must be `director`". If the step sets `approver` to `manager` and the run goes on, the reader knows that `salary` isn't over 100,000.

**Why I accept that:**
- **The ticket was already checked against the same rules** each time it was saved. A step that goes on tells something new only if the type has such a rule, or if the step changes a state that is hidden from the reader.
- **"Every field" wouldn't close it.** Staff still see "Failed" on the run (`AR-TICK-1563-01`), and the ticket's history shows the changed field to whoever may read it.
- **It isn't a new way to ask.** Someone who may write `approver` can try the same value on the ticket today and gets a 422 or a success. That goes through the same validation (`internal/records/pipeline/pipeline.go`).
- **The price would be high:** after the first such step, anyone with one hidden field would see nothing more, in every workflow.

**A narrower rule isn't worth it now.** It would have to work out from each schema which fields can decide a refusal.

**Why an `action` step without `on_rejected` is different:** its criteria are a condition that the author wrote to look at a named field. So it still declares those fields.

### Text for the PR

1. **In "The change to ADR-024 D8", after the bold sentence.** Without it, the two texts contradict each other:
   > **One exception:** `update_record` without `on_rejected` declares nothing, although its write validates the whole record. That is accepted as R9. With `on_rejected` it still declares every field.
2. **R9, also as `AR-TICK-1876-09` in the register:**

   | Severity | Risk | Owner | Revisit trigger |
   |---|---|---|---|
   | 🟡 Low | If a run goes on after an `update_record` step without `on_rejected`, the whole ticket passed validation. With a schema rule across fields, or a hidden state, that can hint at a hidden value | Security & Multi-Tenancy Reviewer | A customer has a schema rule on a hidden field and treats that hint as confidential, or the step may set values that aren't fixed in the workflow |

3. **One more row in "For the task texts", for S81 (P19-19, TICK-1570):** an `action` step's `Reads` names the fields of its criteria, **also without `on_rejected`**. TICK-1881 says that a step whose way out doesn't depend on the record returns an empty list. Read literally, that would bring back the gap that my first correction closed.

## 2. My corrections and R4 to R8

| Point | In the PR |
|---|---|
| **1.** Ways out don't count | Yes, with the `action` example and a test with and without `on_rejected` |
| **2.** D8-b for every hidden choice, failure code hidden | Yes, also in ADR-024 itself |
| **3.** Which story builds what | Yes, the whole table |
| **R4 to R8** | Yes, as `AR-TICK-1876-04` to `-08`, all Low and mine. They say "Proposed"; change that to "Accepted" with the verdict |
| My notes for TICK-1357 and TICK-1360 | Yes |
| Order and text of the 409 (P10), closed list of tools (P12) | Yes |

I checked the amendment, the register, ADR-024 and RFC-050, and only the explainer's lines on hidden fields and risks. I didn't read the rebuilt handbook pages.

My approval assumes that the three texts above go in before the merge. I don't need to see them again.

VERDICT: APPROVE
RESULT: DONE
