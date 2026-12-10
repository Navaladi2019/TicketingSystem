# Review: TICK-1454, Firefox reloads the used sign-in callback (PR #1222)

Reviewed at `484a4c353`. Verdict: **changes requested** (one Bug).

## Findings

1. **Bug: the new navigation is an open redirect.** `examples/host-app/pkce.js:141` and `:145` call
   `location.replace(location.pathname + location.hash)`. When the path starts with `//`, the browser reads it as
   another host. `http://localhost:5174//other-host/?code=x` serves the sample page, which then sends the user to
   `http://other-host/`. `?error=x` does the same. Integrators copy this file.
   The old code stayed on the host in the same test. No token or code leaves the page.
   **Fix:** build the target from the full address, for example
   `const u = new URL(location.href); u.search = ""; location.replace(u.href)`.
   **Test that catches it:** a `pkce.test.mjs` case with pathname `//evil.example/`, for both `code` and `error`,
   that resolves the replaced address and expects the host's own origin.
2. **Missing test (not blocking): the Firefox test does not show the original bug when repeated.** It passed 200 of
   200 on the old code. Its passes on the new code do not prove the fix. The evidence is the design (a real
   navigation, so nothing depends on the `load` event) and the unit tests that fail on the old code.

## Evidence

Run 48493660331 (GitHub-hosted, `cross-origin-firefox`, `host-app.spec.ts:80`):

| Sample host code | Repeats | Passed | `//` path stays on the host (3 browsers, `code` and `error`) |
|---|---|---|---|
| PR `484a4c353` | 50 | 50 | 0 of 6 |
| PR `484a4c353` | 200 | 200 | 0 of 6 |
| Before the PR `1a6ce3989` | 200 | 200 | 6 of 6 |

Run 48493198251 (`ci` on the PR): `widget` passed. `lint` failed in the config-surface `compat` check on
`type_definition` `layout` fields, which this PR does not touch.
