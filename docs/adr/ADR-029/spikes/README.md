# Spikes behind ADR-029

All were functional, on 2026-12-26, in throwaway containers with simplified tables. No load was involved.

| File | Question | Answer |
|---|---|---|
| `solution-architect/rfc054_rev1_output.txt` (scripts: `rfc054_rev1_rules.sql`, `rfc054_rev1_races.sh`) | Do the rights, policies, triggers and locks hold together, as the CTO ruled them? | Yes: 18 rule cases (V1–V18) and 4 lock orders (W1–W4), PostgreSQL 16.10. The Postgres specialist re-ran them with the same results. V12 doesn't prove the 60-minute CHECK on its own, because the policy refused first |
| `solution-architect/rfc054_rev0_output.txt` | Does the first draft's consent rule hold? | Partly. Its S3 was refused for lack of any UPDATE right, not by a trigger. Superseded by the row above |
| `postgres/rfc054_round1.txt` | Can an approval be extended? Can an operator end access during a suspension? Does release catch an expired grant? | Not in the first draft. All three were fixed in rev 1 |
| `security/rfc054_d10.txt` | Can an approved grant be widened or re-dated? | In the first draft, yes (P2, P3). With the fix, no (F1–F9) |

The Technical Architect's scripts are inside their comments: the trigger and read-only spike in [round 1](../critique/technical-architect-round1.md), and the Keycloak 26.8.1 spike in the [re-check](../critique/technical-architect-recheck.md).
