# Which plain bodies pass the "references only" check?

**Question.** SP-0's sample lets a payload of `nava.agent` stay plain if it passes `outbox.ValidatePayload`. Does that accept what the real system sends, and only that?

**Answer: no, twice.** It refuses the body our relay sends with every signal, and it accepts a key name that a model chose.

Run on 2026-12-26 against `main` at `6afb51b8`, with `go test`. No database, no Temporal.

| Body | Result |
|---|---|
| `outbox.Delivery`, the relay's signal body: `{"outbox_id":…,"kind_version":1,"causation_id":…,"causation_depth":0,"payload":{"signal":…}}` | **refused**: "payload value is not a canonical UUID or an array of them" |
| `{"run_id":"<uuid>"}` | accepted |
| `{"run_id":"<uuid>","outcome":"approved"}` | refused, same error |
| `{"customer_smith_is_bankrupt":"<uuid>"}` | **accepted** |

SP-0 did not show the first row, because the sample signals through its own client with `{"outbox_id":"<uuid>"}` (`Wake`), not through the relay (`internal/relay/dispatch.go`, `SignalWorkflow(…, delivery)`).

The last row matters because `ActivityAsTool` passes on the model's own arguments, so a model chooses those key names (SP-0 F6). A key can be 32 characters of `a-z0-9_`.

## Code

A throwaway test in a package under `internal/outbox/`, not committed:

```go
func TestShapes(t *testing.T) {
	c := uuid.New()
	b, _ := json.Marshal(outbox.Delivery{OutboxID: uuid.New(), KindVersion: 1, CausationID: &c,
		Payload: json.RawMessage(`{"signal":"` + uuid.NewString() + `"}`)})
	t.Logf("delivery %s -> %v", b, outbox.ValidatePayload(b))
	t.Logf("run_id only -> %v", outbox.ValidatePayload([]byte(`{"run_id":"`+uuid.NewString()+`"}`)))
	t.Logf("run_id+outcome -> %v", outbox.ValidatePayload([]byte(`{"run_id":"`+uuid.NewString()+`","outcome":"approved"}`)))
	t.Logf("model-chosen key -> %v", outbox.ValidatePayload([]byte(`{"customer_smith_is_bankrupt":"`+uuid.NewString()+`"}`)))
}
```
