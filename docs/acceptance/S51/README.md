# S51 acceptance kit: requester widget v2

Story TICK-1400 · tasks TICK-1408 (`<nava-my-requests>`, `<nava-raise>`) and TICK-1409 (`<nava-request>`, this kit) · ADR-007-A2 · PLAN-008-A2.

**Status:** ready for the story's fresh-stack run. The unit tests (`widget/test/v2-*.test.ts`), the framework hosts on the stub (`widget/e2e/tests/s1-hosts.spec.ts`) and the sample site's own test (`docs/acceptance/S51/site/test/site.test.mjs`) pass. The steps below have not been run on a fresh stack yet: the Technical Lead runs them for the story's verdict.

## What you can try

A sample website, **Acme Corp support**, on its own address (`http://localhost:5174`), with our three request screens on it. You sign in once as a requester of tenant `acme`, see your own incidents, open one, comment on it, reopen or cancel it, and raise a new one. The same screens also run inside a React, an Angular, a Vue and a Svelte page, and on a page that styles them with v1's variable names.

## Try it (about 20 minutes on a cold Docker cache)

From the repository root, on the story branch, with Docker running, Git Bash or any POSIX shell, Node.js 22, Go, and port 5174 free:

```sh
sh docs/acceptance/S51/tools/run-kit.sh
```

It ends by serving the site in the foreground (Ctrl-C stops the site; the stack keeps running). Open **http://localhost:5174** and sign in as:

| User | Password | Who |
|---|---|---|
| `requester-emea@tenant-a.test` | `dev-only-requester-emea` | the seeded requester, tenant `acme` (tenant A in the realm) |

Keycloak asks for the username first, then the password. That is the only sign-in: every other page of the site signs in through the Keycloak session without asking again.

What `run-kit.sh` does, step by step (to run them by hand, set the `COMPOSE_*` variables as the script does):

1. **Fresh stack.** Deletes the stack's volumes and starts it (project `nava-s51`) with `docs/acceptance/S26/tools/compose.dev-origins.yaml` on top. That file sets `NAVA_ENV=dev` on nava-core, which a tenant needs to allow an `http://localhost` origin (ADR-007 D13; the S26 README lists everything the flag changes). The script checks nava-core really runs with it.
2. **Tenants.** `docs/acceptance/guide/tools/seed.sh` (tenants `acme` and `globex`, their users and the default incident rules, including the requester's Reopen and Cancel request) and `tunnels.sh up` (the operator API on `127.0.0.1:18082`).
3. **Embedding client and test data:** `node docs/acceptance/S51/tools/setup.mjs`
   - the operator registers the embedding client **`s51-host`**: web origin `http://localhost:5174`, one redirect address per page of the site;
   - `admin@tenant-a.test` enables `s51-host` in `acme` for `http://localhost:5174`;
   - as `acme`'s admin it creates, for the requester, an **open incident** "S51 laptop does not start" (`in_progress`) with a public reply and an **internal work note**, and a **resolved incident** "S51 cannot print on floor 3" with a public reply; and "S51 someone else's incident" for `requester-germany@tenant-a.test`;
   - with the requester's own token it checks that their list holds their two incidents and not the third, that the work note is not in their comments, and that the resolved one offers Reopen and the open one Cancel request;
   - it prints the three incident numbers and writes `.s51-kit/config.json` (the site's settings, public values only) and `.s51-kit/setup.json` (every request and answer, no token).
4. **Build:** `npm ci`, the SDK, the widget and the four framework hosts (`npm run s1:build -w widget`).
5. **Site:** `node docs/acceptance/S51/site/server.mjs`. It loads the v2 module from the platform (`/embed/v2/`, newest version in its manifest, with its `sha384` integrity) and serves every page with `Content-Security-Policy: script-src 'self' http://localhost:18080; style-src 'self'`.

## The five acceptance lines (TICK-1400)

Each page has an **Events** panel (plain HTML pages) or an `#out` line (framework pages) that shows every `nava-*` event with what it carries.

| # | Line | Do this | You should see |
|---|---|---|---|
| 1 | **List** | On `/`, look at **My requests**. Click a row. Then Ctrl-click (Cmd-click on a Mac) another row. | Your two incidents, not "S51 someone else's incident". The click adds `nava-open {"entity":"incident","record_id":…}` to Events and shows that incident under **Request**. The Ctrl-click fires no `nava-open` and opens `http://localhost:5174/?id=<id>` in a new tab, which shows that incident (it signs in without asking). |
| 2 | **Raise** | Fill in **Raise a request** (Short description) and submit. | `nava-created` in Events, and the new incident in **My requests** without reloading the page. |
| 3 | **One request** | Open the open incident. Type a comment and send it. Press **Cancel request**. Then open the resolved incident and press **Reopen**. | The comment appears in the timeline, and `nava-commented {entity, record_id, comment_id}`. Each action changes the status, adds the change to the timeline and fires `nava-transitioned {entity, record_id, state}` (`cancelled`, then `in_progress`). Only the actions the API offers are shown. The public reply is in the timeline; the work note ("S51 work note …") never appears. |
| 4 | **Styling** | On `/`, untick and tick **Brand theme**. Then open **v1 variable names**. | With the theme, the main buttons are orange (`--nava-color-accent`, `theme.css`), with uppercase rounded labels (`::part(primary)`); without it they are the default colour and shape. The v1 page sets only v1 names (`v1-names.css`): the text is dark green, the muted text purple, and the font Georgia. |
| 5 | **Frameworks** | Open **React**, **Angular**, **Vue** and **Svelte** in the site's menu. On each, open a row, raise a request, and comment on or act on the request shown. | The three elements, signed in as the same requester, against the same stack. `#out` lists `opened`, `created`, `commented` and `transitioned`; a raised request appears in that page's list. The request shown is the open incident (add `?id=<id>` for another). **SSR:** `npm run s1:ssr -w widget` imports the v2 module in Node and runs the Next.js, Nuxt and Angular server renders; it passes when the import does not throw (also in CI, the `widget` job). |

## Pages and files

| Path | What it is |
|---|---|
| `tools/run-kit.sh` | Steps 1 to 5 above. |
| `tools/setup.mjs` | Registers and enables `s51-host`, creates and checks the test data, writes `.s51-kit/`. |
| `site/server.mjs` | The site's server: Node's standard library only, 127.0.0.1 and ::1 only. `PORT`, `PLATFORM_URL`, `CONFIG`. |
| `site/index.html`, `site/app.js` | The plain HTML page: the three elements on `incident`. `app.js` cancels `nava-open` and shows the incident, and sets the list's `entity` again on `nava-created` (the list does not notice a new record by itself). |
| `site/theme.css` | Line 4: `--nava-color-accent` and `::part(primary)`, while `<html>` has the class `brand`. |
| `site/v1-names.html`, `site/v1-names.css` | Line 4: the same page with only v1 names. |
| `site/framework.js` | Line 5: signs the page in, then loads the S1 host bundle of that framework (`widget/e2e/hosts/src/`) with this stack's `getToken`, platform URL, `incident` and the incident to show. |
| `site/signin.js` | The sign-in (below). Reuses `examples/host-app/pkce.js` for PKCE, the redirect back and token renewal. |

## Signing in to a seeded tenant

The site signs in as the registered host app `s51-host` with PKCE (S256), `scope=openid organization:tenant-a`, and **no `kc_idp_hint`**. `acme` is a seeded tenant: its users are local to realm `nava`, and the names it has (`tenant-a`, `idp-tenant-a`) are not the `t-<uuid>` / `idp-<uuid>` pair that `GET /api/v1/embedding-clients/s51-host` returns for it (ADR-007-A1 RR-A1-6). A host app for an onboarded tenant sends that pair, as `examples/host-app/` does; here the organization comes from the realm and Keycloak asks for the username first (ADR-007-A1 D1-A1.5). Nothing on the server side differs: the token still names one organization, `Resolve` still maps it to `acme`, and every call still passes the client gate (`s51-host` enabled in `acme`) and CORS (`http://localhost:5174` in `acme`'s allowed origins).

## Known limits

- **Once per fresh stack.** Running `setup.mjs` again adds three more incidents.
- **Dev origins only.** `http://localhost` needs `NAVA_ENV=dev` (the override file). Production origins are https.
- **Tokens stay in each page's memory.** Reloading a page signs it in again through the Keycloak session, without a prompt.
- **Docker on Windows:** run from Git Bash.
