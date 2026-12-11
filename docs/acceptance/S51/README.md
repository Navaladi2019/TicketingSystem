# S51 acceptance kit: requester widget v2

Story TICK-1400 · task TICK-1409 (P8A2-08, `<nava-request>`) · ADR-007-A2 (A2-2, A2-3, A2-6, A2-8) · PLAN-008-A2.

**Status:** draft kit. The `<nava-request>` lines (3 and the request half of 1) are covered by `widget/test/v2-request.test.ts` and the four framework hosts in `widget/e2e/tests/s1-hosts.spec.ts`. The fresh-stack run, lines 1 and 2 on the real stack and line 4, is recorded here by the story's acceptance run, not by this task.

## Try it

From the repository root on the story branch, with Docker and Node.js:

```sh
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh
sh docs/acceptance/guide/tools/seed.sh        # tenants acme and globex, the seeded requester auditor@tenant-a.test
npm --prefix widget run s1:build
npm --prefix widget run s1                    # the four framework hosts, including <nava-request>
```

The sample hosts are `widget/e2e/hosts/src/` (React, Angular, Vue, Svelte). Each renders `<nava-my-requests>`, `<nava-raise>` and `<nava-request>` with `getToken` as a property, under `script-src 'self'; style-src 'self'`.

## The five acceptance lines (TICK-1400)

| # | Line | How to see it | Expected |
|---|---|---|---|
| 1 | List shows only your incidents; click fires `nava-open`; the page shows it in `<nava-request>` | Sign in as the requester; click a row | Own incidents only; `nava-open {entity, record_id}`; `<nava-request record-id=…>` shows that incident |
| 2 | Raise appears in the list without a reload | Submit `<nava-raise>` | `nava-created`; the new row shows after the list reloads |
| 3 | One request: comment, reopen, cancel; no work note | In `<nava-request>`: type a comment and send; on the resolved incident press **Reopen**; on the open one press **Cancel request** | Comment in the timeline and `nava-commented {entity, record_id, comment_id}`; status changes and `nava-transitioned {entity, record_id, state}`; only the actions `GET …/transitions` lists are shown; the internal work note never appears |
| 4 | Styling by tokens and `::part()` | Set `--nava-color-accent`; add `::part(primary)` | Main buttons recolour (S51 theme task) |
| 5 | Four frameworks, SSR import does not throw | `npm --prefix widget run s1` | Hosts render all elements; SSR import passes |

## Notes for reviewers

`<nava-request>` calls `GET …/transitions` with `Accept-Language` from the browser locale and takes an action with `POST …/transitions` (`If-Match` from the record read, a fresh `Idempotency-Key` per submission, kept on a retry). After a comment or action it re-reads the record, comments, history and transitions together. Signing out (`getToken = undefined`) clears everything the element holds, including an unsent comment, and a request already in flight is never sent again as the next user.
