# Spikes behind ADR-016-A1

All functional, run on 2026-12-26 in throwaway containers: Keycloak 26.8.1 and PostgreSQL 16.10. No load tests, no timings claimed. Go files are stored as Markdown so the module never compiles them. The author ran none of these; each belongs to the reviewer named by its folder.

| File | Question | Answer |
|---|---|---|
| `technical-architect/kcspike.py`; `baseline.txt`, `swapped.txt`, `u2.txt`, `u5.txt`, `u8.txt`, `u9.txt` | Does everything still work without `manage-realm`, and what stops working for a thief? | 42 of 42 calls work. Keys, sign-in flows and realm settings answer 403. `manage-users` can still give its own rights to any account |
| `technical-architect/u4roles.py`; `u4-old.txt`, `u4-new.txt` | Does the new role exist in an upgraded realm? | Yes, tested from 26.1.3 |
| `technical-architect/u6.py`; `u6.txt` | Can a rewritten company login sign in as someone else? | Yes. Keycloak issued the token; it wasn't run through `nava-core` |
| `technical-architect/u7.py`; `u7.txt` | Do Keycloak's fine-grained permissions close the gap? | No |
| `technical-architect/extras.py`; `extras.txt` | Does an account planted earlier survive a new secret? | Yes |
| `technical-architect/drift.py`; `drift.txt` | Does the drift check find it? How does Keycloak return company-login settings? | It finds the account. It missed the registration token, which is why step 6 replaces those |
| `technical-architect/v2rat.py`; `v2rat.txt` | Does replacing the registration token end the old one? Does `logout-all` end every session? | Yes to both |
| `security/longtoken.py`, `security/tick1733_longtoken_test.go.md` | Can a token made before the upgrade outlive it? | Yes, for 10 years, until the signing key is replaced |
| `security/tick1733_operator_integration_admin_test.go.md` | Can an integration account in the administrators group read tickets? | Only after the tenant enables it (TICK-1835) |
| `postgres/20261226230000_rfc056_spike.sql`, `grants-and-code.diff`, `rfc056_spike_test.go.md` | Does the first draft's database part work? | Yes, with two corrections: the slot guard and the tenant states |
| `postgres/rfc056_rev1_spike.sql`, `rfc056_rev1_test.go.md` | Do the corrections hold, with the new table and role? | Yes. `abandoned` stood in for the closing states, which don't exist yet |

The results are explained in [../critique/](../critique/).
