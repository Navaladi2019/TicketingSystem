---
title: "SP-1: the OpenAI-compatible model adapter on Gemini"
spike: SP-1 (RFC-030 §10)
issue: TICK-1342 (P13-04)
adr: ADR-012 D7 (RFC-030 D16, D17)
measured: 2026-12-26, on Gemini only
versions: "gemini-3.8-flash over https://generativelanguage.googleapis.com/v1beta/openai, Go 1.27.5 windows/amd64"
author: Senior Software Engineer
---

# SP-1: the OpenAI-compatible model adapter on Gemini

**Verdict: the adapter works with Gemini (`gemini-3.8-flash`), after two fixes made here.** Chat, JSON Schema answers, tool calls, cancellation, the response cap and error mapping all behave as contract C2 says.

**Not tested: any self-hosted server, and any cloud provider other than Gemini.** The owner chose cloud models first (vknavaladi, 2026-12-26, TICK-1342; PLAN-013 D-13-17). The Ollama run is parked in TICK-1722 and must happen before the first installation or customer uses a self-hosted model. Until then nothing here says that Ollama, vLLM, OpenAI, Azure OpenAI or Bedrock work.

The two fixes:

1. **Tool calls need `ToolCall.ProviderData`, a new C2 field.** Gemini refuses the second turn of a tool call that lost its `thought_signature`.
2. **Thinking tokens were not counted.** Gemini shows them only in `total_tokens`. They now count in `Usage.OutputTokens`.

**For the loop host (P13-16): do not send tools and an output schema in the same request to Gemini.** It never answered. Send the schema in a last request without tools (pattern B below). The Technical Lead chose pattern B for every model (TICK-1354).

## Results on Gemini

About 100 calls on made-up text. No rate limit was hit. The samples are small, so a count such as "4 of 4" is not a rate.

| Question | Result |
|---|---|
| Tool call, first turn | 18 of 18 called a tool. `TestSP1_02` also checks the name and key: right in 15 of 15 |
| Tool call, second turn, signature dropped | 7 of 7 refused: `400`, "Function call is missing a thought_signature" |
| Tool call, second turn, `ProviderData` sent | 10 of 10 accepted, one of them with the data reformatted as `jsonb` may do |
| JSON Schema, `strict: false` | 4 of 4 matched, on a simple schema and on one that OpenAI's strict mode refuses |
| JSON Schema, `strict: true` | 4 of 4 matched, so no difference was seen. The adapter keeps `false` |
| No `response_format` (control) | 0 of 6 matched |
| `max_tokens` | Accepted. It includes thinking: a limit of 16 left 1 token of answer |
| Cancel during a call | `Chat` returned after 3 ms: `timeout`, not retryable. Whether Gemini stops working or billing is not visible |
| Cancel mid-stream | Not applicable: the adapter does not stream |
| Deadline | `timeout`, retryable, with an estimated usage |
| Response cap | At 1 MiB accepted, one byte more is `too_large`. The proxy padded a real answer with white space |
| Unknown model, malformed request | Real `404` and `400`: `bad_request` |
| 401, 413, 429, 500, 503, 504 | Injected by the proxy with Gemini's own error body: `auth`, `too_large`, `rate_limited`, `upstream`, `upstream`, `timeout` |
| Provider text in errors or spans | None found |
| Input over the server's context | Not run: a very large paid call. TICK-1722 covers it on Ollama |

## Tools and an output schema in one step

The prompt, the tools and the tool result were the same in every pattern. The harness compares the requests of A and B: turn 1 differs only in `response_format`. Each run allowed 5 turns.

| Pattern | Run | Requests | Calls of `get_ticket`, same arguments | Finish reasons | Answer matches the schema |
|---|---|---|---|---|---|
| **A.** Tools and schema in every request | 1 | 5 | 5 | `tool_calls` each time | No answer |
| | 2 | 5 | 5 | `tool_calls` each time | No answer |
| **B.** Tools until the model answers in text, then the schema without tools | 1 | 3 | 1 | `tool_calls`, `stop`, `stop` | Yes, and correct |
| | 2 | 3 | 1 | `tool_calls`, `stop`, `stop` | Yes, and correct |
| **C.** Tools alone in turn 1, then tools and schema | 1 | 4 | 4 | `tool_calls` each time | No answer when the call limit of the test was reached |

- An earlier run of A, stopped after turn 2, repeated the call in 2 of 2 runs.
- The last request of B holds the whole history, the model's text answer and one more user message: "Give your final answer in the required format." Gemini accepts the earlier tool calls in the history although the request offers no tools.
- B costs one more request than an answer in turn 2 would. It was still cheaper than A, which used about 3,100 input and 1,100 output tokens in run 1 without an answer. B used about 520 and 490.
- Why Gemini repeats the call is not known. This is one model, one prompt and one small schema.

## Known limits

- **A bad key is `bad_request`, not `auth`.** Gemini answers `400` with the status `INVALID_ARGUMENT`, as it does for a malformed request. Only the message differs, and the adapter does not read provider text.
- **The signature on a plain text reply is dropped.** Only tool calls carry `ProviderData`.
- **A small `MaxOutputTokens` can leave no answer.** At 256, 17 of 18 answers were cut off by thinking. At 2,048, 8 of 8 matched their schema.

## How to run it

```bash
SPIKE_MODEL_URL=http://127.0.0.1:11434/v1 SPIKE_MODEL_NAME=<model> \
  go test -tags spike -run TestSP1 -count=1 -v -timeout 60m ./internal/ai/model/openaicompat/
```

A recording proxy sits between the adapter and the server. It shows what the server really answered, changes requests and answers where a test needs it, and adds the API key from `SPIKE_MODEL_KEY`, which the adapter never sees. Without `SPIKE_MODEL_URL` the tests run against a stub, which proves only the harness.
