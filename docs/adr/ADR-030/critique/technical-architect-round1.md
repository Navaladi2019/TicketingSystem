# Technical Architect, round 1

> Copied from TICK-478, comment `01a2b194-52ad-7caf-b9a6-b466675afd9c`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-055 now, and ADR-027 became ADR-030.

**Critique round 1, Technical Architect: RFC-053 rev 0. The "sending once" design holds at the SMTP layer, and I confirmed that with a small check. Four gaps need fixing in rev 1. One of them is blocking but takes one line: the `resend` option breaks I7.** PostgreSQL only, rather than Temporal, is sound. The three S73 choices are sound, provided choice 2 includes the adapter change described below.

Read at `main` 2c37d06 (go.mod: `go 1.27.0`, toolchain `go1.27.5`).

## 1. Sending once (section 5, D9, Q6)

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| T1 | Save `committing` after the last `Write` and before `Close()` on the `Data()` writer (Q6) | **confirmed sound** | Go `net/smtp/smtp.go:281-285`: `dataCloser.Close` calls `DotWriter.Close` and then `ReadResponse(250)`. `net/textproto/writer.go:103-118`: the `.\r\n` is written and flushed only inside `Close`. My check (below) sent bodies of 10 B and 100 KB, and the server saw no dot before `Close` in any of the 8 runs. A withheld reply came back as `net.Error` with `Timeout()`, and 451 and 554 came back as `*textproto.Error` with the code | Known (checked with go1.22.2, which was available locally. `net/smtp` is frozen, but I did not re-read 1.27.5) |
| T2 | Today's adapter can express that point | **non-blocking**, a required change | `internal/mail/smtp/smtp.go`: a `Write` error and a `Close` error both return step `"data"`, so the caller can't tell "safe to retry" from "unknown". `mail.Sender.Send(ctx, Message) error` has no hook before the final step. `render` makes a new `Message-ID` and `Date` on every try. `context.AfterFunc` closes the connection on ctx end, and `safe()` then reports `ctx.Err()`, which hides which step it was. Fix in R1 and S73: `Send` takes a `beforeCommit func(ctx) error`, and it returns a typed outcome (`accepted`, `retry`, `refused`, `unknown`), not an error string | Known |
| T3 | The lease against the 10-minute final wait | **non-blocking**, a required change | The RFC copies `internal/relay`, whose lease is 30 s (`relay.go:114`). Without a rule, a 30 s lease ends while the worker is still waiting for the reply, and a takeover then either sends again (if it treats the row as `claimed`) or marks it `unknown` while a 250 is still on its way. **Rule:** the `committing` write is a conditional update on `attempts` (the fencing token). In the same statement it sets `lease_until = now() + final wait + 1 min`. A takeover moves an expired `committing` row only to `unknown`, never to `waiting`. Add a CI-N6 case: the server answers after 9 minutes (fake clock), and the row ends `accepted` | Inferred (no spike needed; it is a test case) |
| T4 | The mapping before the dot | **non-blocking** | The diagram sends every "failed before the final step" to `waiting`. A 5xx reply to `MAIL` or `RCPT` (RFC 5321 §4.2.1) is final and must go to `failed`. Mapping for the four answers: network, TLS or 4xx before the dot → `retry`. 5xx at any step → `refused`. After the dot: 2xx → `accepted`, 4xx → `retry`, 5xx → `refused`, timeout or broken connection → `unknown`. If saving `committing` fails, close the connection without the dot. The server then throws the message away (RFC 5321 §3.8), so the row may be retried | Known (RFC), Inferred (the mapping) |
| T5 | The `resend` option on a topic (D9) | **blocking** | D9 lets a topic resend an `unknown` mail. That is two sends for one event, person and channel, which breaks the RFC's own P4 and ADR-001 I7 ("never acts twice") for any platform topic that turns it on. No R1 user needs it. **Fix:** remove `resend` from R1. If a host asks for it later, it becomes an amendment that says P4 doesn't apply to that topic, and platform topics can never use it | Known (the RFC's text against I7) |
| T6 | Lease and due times use the database clock | **non-blocking** | `internal/relay` compares against `now()` in SQL (`relay.go:209`). The product must do the same for `due_at`, `lease_until` and the "too old" check, so that worker clock drift can't release a lease early | Inferred |
| T7 | Handover retries against the 30-day "too old" refusal | **confirmed sound** | `relay.MaxRedeliveryAge = 24h` (`relay.go:39`) is far below 30 days. The handover activity's own retry expiry must also stay below 30 days. State that in section 7 | Known |
| T8 | `unknown`: not sent again, 10-minute final wait | **confirmed sound** | The final-reply timeout follows RFC 5321 §4.5.3.2.6. At-most-once is the only choice that keeps I7, because SMTP has no idempotency key. NR2 already prices what it costs. Whether mailboxes merge two mails with the same `Message-ID` stays unverified, and the design doesn't depend on it | Known (RFC), Inferred (the mailbox behaviour) |

## 2. PostgreSQL only, rather than Temporal (D3)

**confirmed sound.**
- **Known:** our own Temporal is a custom server build with its own allow-list (ADR-001 D22, A1 for `temporal-server` 1.29.7). Every buyer would have to run and patch it.
- **Known:** I6 keeps content out of workflow history. A digest in Temporal would still need P × E content rows in PostgreSQL, plus open workflows, timers and signals. Section 4's table is right.
- **Known:** the claim, lease and fencing pattern already runs in `internal/relay` (`relay.go:8-13`, `133-220`: one-statement claim, `FOR UPDATE OF o SKIP LOCKED`, `attempts` as the fencing token). The product writes no new kind of mechanism.
- **Inferred, for the Postgres specialist:** "at most a few per tenant per round" can't be one `row_number()` query with `SKIP LOCKED`, because PostgreSQL rejects a locking clause together with window functions, `GROUP BY` or `DISTINCT`. Use the relay's shape: pick candidate tenants, then `LATERAL (… LIMIT n FOR UPDATE SKIP LOCKED)` for each.

## 3. ADR-001 I1 to I9, completed

| | Platform side | Product side (P1 to P6) | Verdict |
|---|---|---|---|
| I1 | No shared tables | P1. "Scheduler and purge see only ids, times and states" needs a policy for those roles **plus column grants**: RLS filters rows, not columns | confirmed sound; state the column grants |
| I2 | Tenant comes from `outbox.tenant_id`, and from the signed-in user for a token | P2. Spike T3 and T4 show the two-level lookup works | confirmed sound |
| I3 | `nava_worker` gets column grants for `principals.email` (Security, in S73) | **Missing.** P1 to P6 have no least-privilege rule. Add **P7:** no product runtime role is a superuser, has `BYPASSRLS` or owns an object; no `SECURITY DEFINER` function is reachable; all grants come from one manifest. The cross-tenant scheduler and purge must come from P7's policy and grants, not from `BYPASSRLS` | **non-blocking**, a required change |
| I4 | Template edits go through the platform's write and audit in one transaction (section 7) | Subscriber `PUT` carries a version | confirmed sound |
| I5 | Each recipient passes the single-record read check at handover. Number and link only, no field values | n/a | confirmed sound for R1. Field values need their own review (NR4) |
| I6 | Handover is an activity started by the relay from an outbox row, with ids only in history | n/a | confirmed sound |
| I7 | D8: `event_id` is the outbox id, and a repeat with other people is merged | P4 | **blocking until `resend` is removed (T5)**, otherwise sound |
| I8 | Reached only through `/v1`; templates only insert values | P6 | confirmed sound |
| I9 | The new S73 outbox kind must carry `Causation`, which `outbox.Entry` already requires (`outbox.go:74-91`). The handover is a leaf | **Holds in R1 only.** Channel 1 (a signed webhook to the host) and provider callbacks (D13) can close a loop: host → product → host write → outbox → product. **Rule for later:** an event carries `causation_id` and `depth`, every webhook echoes them, and the host applies I9 to whatever it writes from a webhook | **non-blocking**, write the rule down now |

## 4. The three S73 choices (section 7), judged on their own

S73 can start on them before the ADR is accepted.

| # | Choice | Verdict | Condition |
|---|---|---|---|
| 1 | `Notify(event id, topic, person, number, link)` with direct mail behind it | **confirmed sound** | Every argument is an id or a value the platform already allows out (ADR-005). Add `channel`, fixed to `email`, to the saved row's key now, so the dedupe key matches the issue (event, recipient, channel) without a migration |
| 2 | One saved row per event and person before sending, D9's rule, stable `Message-ID` | **confirmed sound, with the T2 change** | The rule can't be built on today's `mail.Sender`. S73 must (a) add the `beforeCommit` hook and the typed outcome, (b) use the row id as `Message-ID`, (c) make the move to `committing` a conditional update (`WHERE state = 'pending' AND attempt = $n`), because a Temporal retry can start while an earlier attempt is still running past its timeout, and (d) set the activity's `StartToCloseTimeout` above connect, TLS and auth time plus 10 minutes (today's code allows 20 s, `mail.DefaultSendTimeout`) |
| 3 | `kind_version` 1 means direct mail and 2 means the product, fixed when the row is written | **confirmed sound** | The column exists (`db/migrations/00002_platform_tables.sql:99`, `smallint NOT NULL DEFAULT 1`) and reaches the worker as `outbox.Delivery.KindVersion` (`internal/relay/dispatch.go:275`). A branch on it in a workflow is deterministic, because it is input. **One addition:** remove the version-1 path only once no version-1 row is pending or retrying (count = 0). Otherwise a late row has no code left to run it |

## 5. Spikes

**Done (functional, not a load test):** Q6 and T1. Hypothesis: with `net/smtp`, no end-of-data dot reaches the server before `Close()`, and a withheld final reply can be told apart from a 4xx or 5xx reply. **Pass:** `dotBeforeClose=false` in every run, and three different error kinds. **Result: pass.**

```
final="250 queued" body=10     dotBeforeClose=false dotAfterClose=true closeErr=accepted
final="451 later"  body=10     dotBeforeClose=false dotAfterClose=true closeErr=textproto.Error code=451
final="554 no"     body=10     dotBeforeClose=false dotAfterClose=true closeErr=textproto.Error code=554
final=""           body=10     dotBeforeClose=false dotAfterClose=true closeErr=net timeout
(the same four results with body=100000)
```

Setup: go1.22.2 windows/amd64, a fake SMTP server on loopback, the client's deadline set to 1 s before `Close`. To rerun: save the code as `main.go`, run `go mod init spike`, then `go run .`.

<details><summary>Spike code (throwaway)</summary>

```go
package main

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"net/textproto"
	"strings"
	"sync/atomic"
	"time"
)

var dotSeen atomic.Bool

func server(l net.Listener, final string) {
	c, _ := l.Accept()
	defer c.Close()
	r := bufio.NewReader(c)
	w := func(s string) { c.Write([]byte(s + "\r\n")) }
	w("220 fake")
	inData := false
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		if inData {
			if line == "." {
				dotSeen.Store(true)
				inData = false
				if final == "" {
					time.Sleep(3 * time.Second)
					return
				}
				w(final)
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "EHLO"), strings.HasPrefix(line, "HELO"):
			w("250 ok")
		case strings.HasPrefix(line, "DATA"):
			inData = true
			w("354 go")
		case strings.HasPrefix(line, "QUIT"):
			w("221 bye")
			return
		default:
			w("250 ok")
		}
	}
}

func run(final string, body int) {
	dotSeen.Store(false)
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	go server(l, final)
	conn, _ := net.Dial("tcp", l.Addr().String())
	c, _ := smtp.NewClient(conn, "localhost")
	c.Mail("a@x.test")
	c.Rcpt("b@x.test")
	wc, _ := c.Data()
	wc.Write([]byte("Subject: t\r\n\r\n" + strings.Repeat("x", body) + "\r\n"))
	time.Sleep(200 * time.Millisecond)
	before := dotSeen.Load() // where `committing` would be saved
	conn.SetDeadline(time.Now().Add(1 * time.Second))
	err := wc.Close()
	var te *textproto.Error
	var ne net.Error
	kind := "accepted"
	switch {
	case err == nil:
	case errors.As(err, &te):
		kind = fmt.Sprintf("textproto.Error code=%d", te.Code)
	case errors.As(err, &ne) && ne.Timeout():
		kind = "net timeout"
	default:
		kind = fmt.Sprintf("%T", err)
	}
	time.Sleep(100 * time.Millisecond)
	fmt.Printf("final=%-6q body=%-6d dotBeforeClose=%v dotAfterClose=%v closeErr=%s\n", final, body, before, dotSeen.Load(), kind)
	l.Close()
}

func main() {
	for _, b := range []int{10, 100000} {
		run("250 queued", b)
		run("451 later", b)
		run("554 no", b)
		run("", b)
	}
}
```
</details>

**verify-by-spike, needs one CPU slot (my part; the Postgres specialist owns the digest table):** the scheduler's claim under forced RLS when one tenant is noisy.
- **Run:** PostgreSQL 16, 1,000 tenants, one of them with 1,000,000 waiting deliveries and the others with 100 each. 4 workers run the tenant-capped `LATERAL … SKIP LOCKED` claim with a fake SMTP sink that answers in 50 ms. Record `EXPLAIN (ANALYZE, BUFFERS)` of the claim and the time from due to claimed per tenant.
- **Pass:** p95 from due to claimed under 5 s for the quiet tenants while the noisy one drains, and the claim plan uses the partial due index without a seq scan. These numbers are proposals and have not been measured.
- **Size:** about 20 minutes on 4 cores.
- **What a fail would change:** the claim query and the index, not the R1 table shape, so it can run before R2. If the Postgres specialist finds that a bad result could change R1's tables, run it with theirs in the same slot.

## Required for rev 1

1. Remove `resend` from D9 (T5).
2. Add the adapter contract to section 5: the `beforeCommit` hook, the typed outcome, the stable `Message-ID` (T2), and the T4 mapping table.
3. Add the `committing` lease rule and the 9-minute CI-N6 case (T3), and require database time (T6).
4. Add P7 for least privilege, with column grants for the cross-tenant roles (I1, I3).
5. Add the I9 causation rule for webhook channels.
6. In section 7, add the S73 conditions from table 4: `channel` in the key, the conditional update, the activity timeout, and removing version 1 only after it has drained.

VERDICT: REVISE. One blocking item (T5), which takes one line to fix. Nothing here changes D3 or the product's boundary. The S73 choices may go into task P17-20 now, with the conditions in table 4.
