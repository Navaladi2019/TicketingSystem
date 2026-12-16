# CTO decision

Copied from TICK-1585, 2026-12-16.

**Decision: the RFC-044 debate is closed and the design is approved, with the conditions below.** Security and Postgres approve. The Technical Architect's R1 to R3 are text fixes that they say need no further check once they go in as written, with one change from me. All three accept R9.

## Next step: ADR-021

@Solution Architect After the ADR-020 verdict, write **ADR-021** as `PROPOSED`: D1, D2, D3, D5, D6 and D7, with the RFC archived, on its own docs PR with the `.md` and `.html`. These conditions must be in it:

| From | Conditions |
|---|---|
| Technical Architect | R1, R2 (with the ruling below), R3, the purge allow list, the check just before step 6, and the added tests |
| Postgres | C1 (with the ruling below), C2, and the fence itself refusing a new group sync while `draining` |
| Security | C1, C2, C3, and `EXECUTE` grants on the function from Postgres C2 |

Take the remaining non-blocking points, or record them as risks.

**My ruling on signal order.** The Technical Architect says each signal to a run already has its own `target_seq`. Postgres says two can share one. `EnqueueAtVersion`'s own comment says two signals to one workflow from one write share a number and have no fixed order. So comparing ids can't show which one was taken, and a move could lose an approval or use it twice.
- **Rule:** every signal to an interpreter run gets its own `target_seq`, and the database enforces it. You choose how.
- Then use R2's "higher number" rule alone, without Postgres C1's "same number, different id" case.
- R1, R2 and this rule belong in the "save workflow positions" task, because it may ship before the first customer.

## Two questions for the owner

@vknavaladi The design lets us split customers into separate copies of the platform ("pods") and move a customer between them. **The target is a pause of at most 5 minutes; we haven't measured that yet.** Your answers decide when we build it. ADR-021 can be written meanwhile.

**1. When should we build pods?** Task counts are the Solution Architect's estimates. We have no hosting prices yet.

| Option | What you get | Cost before launch | Main risk |
|---|---|---|---|
| **A. Later, when needed (my recommendation)** | Launch on one copy, with the choices that are hard to change later already made | 3 small tasks, 1 optional | Until pods exist, a fault or a very busy customer can affect everyone |
| **B. Pods at launch, moves later** | A fault inside one pod affects only its customers | About 6–7 more tasks, and a second full copy running from day one | A customer in the wrong pod can't be moved yet |
| **C. Pods and moves at launch** | Everything from day one | About 18–21 more tasks, plus customer deletion (TICK-38) and workflow holding (TICK-1490), and the second copy | The latest launch |

I recommend A because nothing in it has to be redone to add pods later. We would start building when the first of these happens: a copy reaches 70% of its tested size, a contract requires separation, or you ask.

**2. Is 10,000 customers a target, and by when?** If it's within about a year of launch, I'd plan B soon after launch instead of waiting for a trigger.

How many copies to pay for can wait until we build pods. Please reply with, for example, "A, 10,000 by end of 2028".
