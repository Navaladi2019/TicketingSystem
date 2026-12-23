# S65 acceptance kit: the operator web app

Story TICK-1482 · task TICK-1499 · design [ADR-016](../../adr/ADR-016-operator-tenant-management.md) D11, D12, RFC-038 section 5. Builds on S62 (onboarding), S63 (the list), S67 (suspend and reactivate) and P16-10 (TICK-1498: serving and the sign-in client). Operator reference: [`docs/operator/onboarding.md`](../../operator/onboarding.md).

**Result: not run yet.** The kit is written and its parts that need no stack pass (component tests, the three-engine browser run against a stub, lint). Its fresh-stack run is the workflow `acceptance-s65` on the story branch; its result goes on TICK-1499 and here.

## What you can now do

Open the operator site (nava-onboard's address, `http://127.0.0.1:18082` on the compose stack), sign in with your password and one-time code, and use the Tenants page: list customers newest first, filter by state or exact domain, onboard a customer from a form, open a customer to see its history, and suspend or reactivate it.

## Try it

From the repository root, with Docker, Go and Node.js (the kit installs Playwright's Chromium):

```sh
make dev-ca
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh          # build, empty volumes, every service healthy
sh scripts/acceptance/s65.sh | tee docs/acceptance/S65/fresh-stack-run.txt   # ends with "s65: PASS"
```

## The story's steps

The kit uses the seeded tenants A (`tenant-a.test`) and B, and the development operator (`operator@nava.test`).

| # | Step | How the kit checks it |
|---|---|---|
| 1 | Open the operator site and sign in as the operator, with the one-time code: the list shows. Without the code, or as a customer's admin: refused | The shell checks that nava-onboard serves the app and its configuration, and that the token endpoint refuses the password alone and a wrong code. The browser (`operator-console/e2e/s65-kit.spec.ts`) signs in at Keycloak with a wrong code (no list), as `admin@tenant-a.test` (no list), then as the operator with the right code: the list shows A's domain, and `localStorage`, `sessionStorage` and cookies are empty |
| 2 | Onboard a tenant from the form. Try again with the same email domain: the error shows next to the domain field | The browser fills the form, reaches "Customer onboarded", presses "Onboard another", sends the same domain and finds `aria-invalid` and the message at the **Email domains** field. The shell then checks that exactly one tenant holds the domain |
| 3 | Suspend A: the dialog asks you to type its domain, and a reason. Reactivate it: the dialog warns that overdue steps will all run | The browser opens Suspend for A, sees "Type `<A's domain>` to confirm", is refused with a wrong domain (nothing is sent), suspends with the right one, opens Reactivate and reads "Timers and deadlines kept running. Overdue steps will all fire now.", then reactivates. The shell reads A's state: active |
| 4 | A's page shows who did both, when and why | The browser reads the History table: both references (`S65-1`, `S65-2`), both reasons in words, the `operator:` actor. The shell counts two operator `state_change` entries in `platform_audit_log` for A |

Screenshots go to `docs/acceptance/S65/evidence/`: `step1-tenant-list.png`, `step2-form.png`, `step2-done.png`, `step2-domain-claimed.png`, `step3-suspend-dialog.png`, `step3-reactivate-dialog.png`, `step4-history.png`.

## Limits

- **AR-036: a refused setup leaves a half-made customer.** If Keycloak itself refuses the provider settings (422 `invalid_idp_config`), the customer's row and its email domains are already saved. The operator corrects a field, which makes a new request key, and the retry gets 409 `domain_claimed` at the domains field. The operator frees the domains by cancelling the failed setup (`nava-operator tenant abandon`, S75, ADR-018) and sends the form again. The app does not do this itself; the form names the command when the settings are refused. The kit does not exercise it.
- **The one-time code.** The kit makes the code from the development secret (`NAVA_DEV_OPERATOR_TOTP_SECRET`, default in `scripts/acceptance/operator-totp.mjs`), as the S62 and S67 kits do. The browser waits for the next 30-second window before the second sign-in so the same code is not used twice.
- **State filter.** All states, Active, Suspended, Provisioning, Cancelled (a cancelled setup, S75).
- **The browser run against the stub** (`operator-console/e2e/operator-stub.spec.ts`, `make operator-console-e2e`, Chromium, Firefox and WebKit) is not the acceptance run: it checks CI-11's app part (every request is `/api/v1/operator/*`, the config, the app's own files or the issuer), the storage rule, a name holding markup, the onboarding key, and axe on the core screens.
