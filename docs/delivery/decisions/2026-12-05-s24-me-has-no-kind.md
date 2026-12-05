## 2026-12-05: S24, `/me` does not show the principal's kind; AC1 is checked in the database (spec drift, owner Solution Architect)

- **Decided by:** the Technical Lead, on TICK-804 (QA's finding on TICK-824, kit README "Known limits"). Recorded on TICK-825.
- **Drift:** S24 criterion 1 says `GET /api/v1/me` "answers with a principal of kind `integration`". The `Me` schema has no `kind` member, so the API cannot show it. The behaviour is right: the principal is recorded with `principals.kind = 'integration'`.
- **Decision:** S24 is not blocked. The kit shows the `/me` `user_id` and reads `principals.kind` for that id in the database (`docs/acceptance/S24/evidence/principal.txt`). No code task is created now.
- **Owner:** the Solution Architect decides whether `Me` should expose `kind` (an OpenAPI change, an SDK regen per D-8-5, and a Bruno check). If yes, it is a `backend-dev` task.
- **Trigger:** whichever comes first: the Solution Architect rules that `Me` exposes `kind`; a UI or SDK feature needs to tell people from integrations; or the human asks for it at S24 acceptance.
- **Dissent:** none.
