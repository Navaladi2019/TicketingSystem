# Frappe: generative-AI evidence

Part of [the comparison](../README.md), TICK-2016. IDs are ours. No code was copied or run.

Date read for every row: 2027-01-01. Label key: `seen in source`, `vendor docs`, `vendor marketing`, `third party`; `(snippet only)` = page not opened.

Source read (path prefix = repo): `frappe` 3a384842152c (develop), `helpdesk` 3badd2df165e, `crm` 97ac8b7d4c50, `flow_client` 4a3189b6cbef, `otto` 6a7ec7f5abce, `raven` 7c6d1e923885; `gh` = read through the GitHub API. Traces were made on **develop**. On tag v16.69.1 only these were checked: that the directories exist, the knowledge-retrieval comment, the guest API file and the store header. Assume the rest matches v16, but it was not compared line by line.

Could not open: `frappe.io` marketing, pricing and blog pages returned HTTP 403. Everything from them is snippet only. `docs.frappe.io` pages were read through a fetch tool that returns a summary, so wording is paraphrased.

**Short paths:** `harness X` and bare `loop.py`, `session.py`, `auto_review.py` = `frappe/flow/harness/src/flow_harness/…` (`agent/`, `session/`). Bare `retriever.py`, `store.py`, `ingest.py`, `chunker.py` = `frappe/frappe/flow/knowledge/…`. `builtins.py` = `frappe/frappe/flow/tools/`, `model.py` = `frappe/frappe/flow/lib/`, `callback.py` and `lifecycle.py` = `frappe/frappe/flow/daemon/`, `api/…` = `frappe/frappe/flow/api/`, `flow_*.py` and `flow_*.json` = `frappe/frappe/flow/doctype/…`, `triggers.py` = `frappe/frappe/flow/triggers/`.

## Which product is which

| ID | topic | claim | source | label | date read |
|---|---|---|---|---|---|
| <a id="fr1"></a>FR1 | Lineage | Flow (agents, chat, triggers, knowledge) is now part of the framework: Python in `frappe/flow`, agent server in `flow/harness` (PyPI `frappe-flow` 0.1.32), UI in `flow/frontend`. | frappe/frappe/flow; frappe/flow/README.md; frappe/pyproject.toml:91,250 | seen in source | 2027-01-01 |
| <a id="fr2"></a>FR2 | Lineage | `frappe/flow_client` is the older stand-alone app. It is archived; last push 2026-10-22. It shares the DocType names and code layout, but ran on LiteLLM and a LanceDB store. The framework version replaced both (own provider clients, SQLite). | gh repos/frappe/flow_client; flow_client/flow/knowledge/store.py:4; flow_client/flow/flow/doctype/flow_model/flow_model.py:113; frappe commits a2b6d952d9, 084afd9aaf | seen in source | 2027-01-01 |
| <a id="fr3"></a>FR3 | Lineage | The licence changed from AGPL-3.0 (flow_client) to MIT ("relicense Flow under MIT", 2026-10-18). | gh frappe/frappe commits, path frappe/flow; flow/README.md | seen in source | 2027-01-01 |
| <a id="fr4"></a>FR4 | Released? | Flow is in released version 16, not only develop. `frappe/flow` is present in tags v16.60.0 (2026-11-17), v16.66.0 and v16.69.1 (2026-12-30), and absent in v16.55.0 and earlier tags checked. There is no version-17 branch; version-15 has no Flow. | gh contents/releases of frappe/frappe | seen in source | 2027-01-01 |
| <a id="fr5"></a>FR5 | Released? | Docs: Flow is in **beta**, can make mistakes, available from v16.60. | https://docs.frappe.io/framework/flow/introduction | vendor docs | 2027-01-01 |
| <a id="fr6"></a>FR6 | Released? | The v16.60 announcement calls Flow **alpha** (conflicts with "beta" above). | https://frappe.io/blog/product-updates/announcing-framework-erpnext-and-frappe-hr-v1660 | vendor marketing (snippet only) | 2027-01-01 |
| <a id="fr7"></a>FR7 | Released? | The guest chat API (`api/guest.py`) is not in v16.60.0 but is in v16.69.1. | gh contents of both tags | seen in source | 2027-01-01 |
| <a id="fr8"></a>FR8 | CRM | CRM uses Flow in three ways: a `crm/setup` agent (4 own tools, 10 iterations) shipped through the `flow_agents` hook; an "ask Flow" entry that starts a chat in approval mode `Ask`; and a patch giving CRM sales users the Flow User role. | crm/crm/hooks.py:537; crm/crm/setup/agent.py:13-29; crm/crm/fcrm/doctype/crm_dashboard/ask_flow.py:7,20-30; crm/crm/patches/v1_0/give_sales_users_flow_role.py | seen in source | 2027-01-01 |
| <a id="fr9"></a>FR9 | CRM | CRM comments say "Frappe v16 has no Flow" / "Flow exists only on Frappe develop". That is out of date against the v16 tags above. `ask_flow.py` is in CRM v16.11.0; the `flow_agents` hook is not in that tag. | crm ask_flow.py:11; crm/setup/agent.py:14; gh crm v16.11.0 | seen in source | 2027-01-01 |
| <a id="fr10"></a>FR10 | CRM | `crm/automation` is NOT AI. It registers CRM actions, events and lead scoring with the framework's rule-based Automation Flow. | crm/crm/automation/reference_flows.py; crm/crm/hooks.py:174-197 | seen in source | 2027-01-01 |
| <a id="fr11"></a>FR11 | Helpdesk | Helpdesk ships **no AI agent, tool, prompt or trigger of its own**. A search of its Python, Vue and TS found only: the framework's Flow settings panel (models, agents, knowledge), a rule letting the Flow server callback through, and a skill file for outside assistants. | helpdesk/desk/src/components/Settings/FlowSettings.vue; settingsModal.ts:72-78; helpdesk/helpdesk/auth.py:73-74; helpdesk/skills/frappe-helpdesk/SKILL.md | seen in source | 2027-01-01 |
| <a id="fr12"></a>FR12 | Helpdesk | The Flow settings panel is on develop, not in release v16.4.0 (2026-12-23). The framework's Flow side panel does open over a Helpdesk ticket on v16 (a focus bug there was fixed). | gh helpdesk tree v16.4.0; https://github.com/frappe/helpdesk/pull/4105 | seen in source | 2027-01-01 |
| <a id="fr13"></a>FR13 | Otto | Otto moved to a personal account, last push 2025-11-18, "very early stages", "experimental". | gh surajshetty3416/otto; otto/README.md | seen in source | 2027-01-01 |
| <a id="fr14"></a>FR14 | frappe/mcp | Archived and marked deprecated: the framework now has a built-in MCP server. | gh repos/frappe/mcp README | seen in source | 2027-01-01 |

## 1. Architecture

| ID | topic | claim | source | label | date read |
|---|---|---|---|---|---|
| <a id="fr15"></a>FR15 | Where AI runs | The agent loop runs in a separate background server (FastAPI over a Unix socket), one per bench, shared by all sites on it. It is not in the web process or a job worker. | frappe/flow/README.md; frappe/frappe/flow/daemon/lifecycle.py:231-253 | seen in source | 2027-01-01 |
| <a id="fr16"></a>FR16 | Agent loop | Loop: call model, run tools, repeat until no tool calls, `max_turns`, token budget, abort, or an approval pause. | frappe/flow/harness/src/flow_harness/agent/loop.py:280-380 | seen in source | 2027-01-01 |
| <a id="fr17"></a>FR17 | Tool execution | Tools do not run in the agent server. It posts each call back to the Frappe site, which runs it in a web request, or on the `long` queue for tools marked `background`. | loop.py:720-722; frappe/frappe/flow/daemon/callback.py:115-154 | seen in source | 2027-01-01 |
| <a id="fr18"></a>FR18 | Persistence | Every durable event is appended to a per-session JSONL log inside the site (`private/flow`), then mirrored into Flow Session / Flow Run rows in the database. | frappe/flow/harness/docs/architecture.md; lifecycle.py:102-104; frappe/frappe/flow/doctype/flow_session/flow_session.py:409-437 | seen in source | 2027-01-01 |
| <a id="fr19"></a>FR19 | Crash | A run interrupted by a server crash is **not resumed**. On next start open tool calls get a stand-in result ("may have taken effect. Check before retrying") and the run ends as an error. The chat can continue with a new message. | frappe/flow/harness/src/flow_harness/session/session.py:255-262; session/transcript.py:52-53 | seen in source | 2027-01-01 |
| <a id="fr20"></a>FR20 | Crash | Nothing restarts the server after a crash or reboot unless the operator runs it under Supervisor. On Frappe Cloud it is managed. | https://docs.frappe.io/framework/flow/flow-server; flow/README.md | vendor docs | 2027-01-01 |
| <a id="fr21"></a>FR21 | Crash | If it stays down, a Flow Run can stay `Running` with no end and `on_complete` is not called (reported from code reading; issue closed, no explanation in comments). | https://github.com/frappe/frappe/issues/46405 | third party | 2027-01-01 |
| <a id="fr22"></a>FR22 | Web/worker death | A tool call is posted once with no retry; a web restart in between makes it fail (open issue). A background tool waits on an in-memory token, so a server restart loses the wait. | https://github.com/frappe/frappe/issues/48786; harness agent/client_tools.py:23,41-53 | third party (issue); seen in source (token) | 2027-01-01 |
| <a id="fr23"></a>FR23 | Long wait | An approval pause is stored in the log, so the answer can come later, from any client, after a restart. No expiry on the pause was seen. | loop.py:15-20,370-374 | seen in source | 2027-01-01 |
| <a id="fr24"></a>FR24 | Long wait | No agent "sleep until / wait for event" step was found. Tool waits are bounded: callback 120 s by default; background tool 600 s to start plus 1500 s to run. The rule-based Automation Flow does have a wait step. | harness session/config.py:105; callback.py:24-25,154; https://docs.frappe.io/framework/automations | seen in source | 2027-01-01 |

## 2. Models

| ID | topic | claim | source | label | date read |
|---|---|---|---|---|---|
| <a id="fr25"></a>FR25 | Choice | Built-in providers: OpenAI, Anthropic, Gemini, Azure, DeepSeek, Groq, Cerebras, xAI, OpenRouter, Mistral, Ollama, Grove, plus any server speaking one of four API styles. Bedrock and Vertex are "not supported yet". | harness model/providers/builtin.py:23-37, azure.py, grove.py; flow_provider.json; frappe commit bb774c055b | seen in source | 2027-01-01 |
| <a id="fr26"></a>FR26 | Own key | A System Manager enters the site's own provider key, or a key per model. Site default model, small "helper" model, per-agent and per-chat model. | frappe/frappe/flow/lib/model.py:22-26,98-143; https://docs.frappe.io/framework/flow/setup | seen in source | 2027-01-01 |
| <a id="fr27"></a>FR27 | Self-hosting | Ollama, LM Studio, vLLM or another compatible server by URL. The whole stack can be self-hosted (MIT framework). | https://docs.frappe.io/framework/flow/setup; flow_provider.json | vendor docs | 2027-01-01 |
| <a id="fr28"></a>FR28 | Vendor-hosted models | "Grove, Frappe Cloud's AI gateway": a key written by Frappe Cloud into site config gives access to OpenAI-style and Claude models without the customer's own key. | model.py:15-16,230-251; harness model/providers/grove.py:1-3 | seen in source | 2027-01-01 |
| <a id="fr29"></a>FR29 | Region | No statement found on where Grove or model inference runs, or on data residency for AI. The setup page does not cover it. | https://docs.frappe.io/framework/flow/setup | vendor docs | 2027-01-01 |
| <a id="fr30"></a>FR30 | Region | Frappe Cloud v2 (public beta, announced November 2026), which lists "LLM access (Frappe Flow)" as an extra, has one live region: Mumbai. v1 has many regions. | https://docs.frappe.io/cloud/frappe-cloud-v2 | vendor docs | 2027-01-01 |

## 3. Context and grounding

| ID | topic | claim | source | label | date read |
|---|---|---|---|---|---|
| <a id="fr31"></a>FR31 | Records | The agent reads live records with tools (`find_doctypes`, `describe`, `read_records`, `run_report`, `execute`), not from an index. | frappe/frappe/flow/tools/builtins.py:115-421 | seen in source | 2027-01-01 |
| <a id="fr32"></a>FR32 | Screen | `read_screen` asks the open page for its URL, title and text. | builtins.py:1205-1217 | seen in source | 2027-01-01 |
| <a id="fr33"></a>FR33 | Knowledge sources | Text, File (PDF, Word, Excel, text, image with OCR), URL (up to 10 MB, no redirects), or DocType (chosen fields plus a filter). DocType sources can sync daily. | https://docs.frappe.io/framework/flow/knowledge; flow_knowledge_source.json | vendor docs | 2027-01-01 |
| <a id="fr34"></a>FR34 | Data model | Knowledge Base > Source > Chunk. Chunks live in the site database; the search index is a disposable copy. | frappe/frappe/flow/knowledge/store.py:4-14; ingest.py:1-14 | seen in source | 2027-01-01 |
| <a id="fr35"></a>FR35 | Vector store | One SQLite file per site (`private/flow_search.db`) with the sqlite-vec extension. Search is an exact cosine scan over the selected knowledge bases; no nearest-neighbour index. | store.py:33,45-49,235-245 | seen in source | 2027-01-01 |
| <a id="fr36"></a>FR36 | Hybrid | Default is hybrid: vector ranks and SQLite full-text ranks merged by reciprocal rank fusion (k=60). `Vector` only is the other option. Top 5 by default. No reranker seen. | store.py:36-37,246-257; retriever.py:29; flow_knowledge_settings.json | seen in source | 2027-01-01 |
| <a id="fr37"></a>FR37 | Chunking | Fixed size by characters: 1000 with 200 overlap, breaking on whitespace; adjustable per source. | knowledge/chunker.py:14-44; flow_knowledge_settings.json | seen in source | 2027-01-01 |
| <a id="fr38"></a>FR38 | Embedding | One embedding model per site, chosen by the admin, called on the configured provider. Changing it rebuilds every source. | knowledge/embedder.py:22-64; ingest.py:75-88 | seen in source | 2027-01-01 |
| <a id="fr39"></a>FR39 | Citations | Each hit returns source title and, for DocType sources, the record type and name. The assistant is told to link the records it mentions. No enforced or checked citation was found. | retriever.py:88-96; assistant/assistant.py:76-78 | seen in source | 2027-01-01 |
| <a id="fr40"></a>FR40 | **Permissions on retrieval** | **Knowledge search does not check the user's permissions, neither record nor field level.** The code states it as a decision: "Retrieval is therefore not re-checked per chunk against the running user; the binding is the authorization." Same comment in v16.60.0 and v16.69.1. | retriever.py:10-16 | seen in source | 2027-01-01 |
| <a id="fr41"></a>FR41 | Permissions on retrieval | Ingestion of a DocType source reads with `frappe.get_all` (no permission check) and validates only that the chosen fields exist, not their permission level. So a restricted field can be indexed if the admin picks it. | ingest.py:262-268; knowledge/extract.py:103-124 | seen in source | 2027-01-01 |
| <a id="fr42"></a>FR42 | Permissions on retrieval | The docs warn: anyone who can use the agent can read its knowledge bases whatever their own permissions; do not add records those users should not see. | https://docs.frappe.io/framework/flow/knowledge; https://docs.frappe.io/framework/flow/permissions | vendor docs | 2027-01-01 |
| <a id="fr43"></a>FR43 | Permissions on retrieval | What is enforced: the model cannot pick or widen the knowledge bases, an empty scope is refused, and a disabled base is skipped. | retriever.py:57-68; builtins.py:580-590 | seen in source | 2027-01-01 |
| <a id="fr44"></a>FR44 | Memory | Agents can save short facts per user or for everyone using the agent (100 active per agent, scope and user). Only people who manage the agent save shared ones. Guests get none. | frappe/frappe/flow/memory/memory.py:22,42-46,99,155-156 | seen in source | 2027-01-01 |

## 4. Tools and openness

| ID | topic | claim | source | label | date read |
|---|---|---|---|---|---|
| <a id="fr45"></a>FR45 | Acting | Built-in write tools: `create`, `update`, `delete`, `run_action` (submit, cancel, workflow step), `call_api` (any whitelisted method), `execute` (sandboxed Python). Batches roll back together. | builtins.py:749-1202 | seen in source | 2027-01-01 |
| <a id="fr46"></a>FR46 | Custom tools | Apps add tools in Python (`flow_tools` hook). Admins can write a sandboxed Script tool in Desk. | flow/README.md; flow_tool.json | seen in source | 2027-01-01 |
| <a id="fr47"></a>FR47 | MCP server | Built into the framework at `/api/v2/mcp`; `enable_mcp` defaults to on; for desk users plus added roles; also serves skills. Present in v16.69.1. | frappe/frappe/mcp/access.py:8-17; frappe/frappe/mcp/server.py; system_settings.json | seen in source | 2027-01-01 |
| <a id="fr48"></a>FR48 | MCP server | Generic tools: list, get, count, create, update, delete documents; call a method; search methods and schemas. Runs as the signed-in user and reuses REST v2 permission checks, including field-level read. | frappe/frappe/mcp/tools/documents.py:63-102; tools/methods.py; frappe/frappe/model/document.py:440-453 | seen in source | 2027-01-01 |
| <a id="fr49"></a>FR49 | MCP server | The server itself has no approval step. It only sends `readOnlyHint` / `destructiveHint` labels; asking the person is left to the outside app. | tools/documents.py:105-151; tools/methods.py:272-286 | seen in source | 2027-01-01 |
| <a id="fr50"></a>FR50 | MCP client | Not found in `frappe/flow` or `flow/harness` (searched for "mcp"). Open request on the older repo; a framework issue mentions tools "from an MCP client" as future. | path search; https://github.com/frappe/flow_client/issues/114; https://github.com/frappe/frappe/issues/46987 | seen in source | 2027-01-01 |
| <a id="fr51"></a>FR51 | MCP gateway | `frappe/mcp-gateway` (created 2026-11-24, no licence file, 1 star): one address for ChatGPT and Claude that forwards each user to their own site by OAuth. Fixed tool list per app, no delete. Helpdesk has 10 tools, including reply, internal note and assign. Whether it is live for customers was not confirmed. | gh repos/frappe/mcp-gateway README | seen in source | 2027-01-01 |
| <a id="fr52"></a>FR52 | Helpdesk and outside AI | Helpdesk docs describe connecting an outside assistant by MCP or the `frappectl` command line: find tickets, explain SLA, draft replies, comment, assign, report. v16. | https://docs.frappe.io/helpdesk/ai-agents | vendor docs | 2027-01-01 |
| <a id="fr53"></a>FR53 | A2A | Not found. | - | - | 2027-01-01 |
| <a id="fr54"></a>FR54 | APIs | Python (`Agent.run`, sessions, `on_complete` hook), HTTP endpoints for chat and runs, and a token-based guest chat API. | flow/README.md; frappe/frappe/flow/api/api.py; api/guest.py | seen in source | 2027-01-01 |

## 5. Safety

| ID | topic | claim | source | label | date read |
|---|---|---|---|---|---|
| <a id="fr55"></a>FR55 | Tenant isolation | One site = one tenant, with its own database, config and files. The shared agent server separates sites by header plus a secret read from that site's own config, with a separate data folder and path fence per site. | harness server/tenants.py:1-6,80-100; lifecycle.py:256-268 | seen in source | 2027-01-01 |
| <a id="fr56"></a>FR56 | Tenant isolation | The agent server runs in a "deployed" profile: auth required, file, provider and settings routes off. Its own tools are limited to read, grep, subagent, web_fetch, web_search. App source code of the whole bench (`apps`) is readable; hidden files are not. | harness server/policy.py:70-87; lifecycle.py:241-268 | seen in source | 2027-01-01 |
| <a id="fr57"></a>FR57 | Identity | Tools run as the **chat owner**. The site switches to that user for each call and refuses if the user or agent is disabled. | callback.py:49-78,115-125 | seen in source | 2027-01-01 |
| <a id="fr58"></a>FR58 | Identity | Triggers run as the `run_as` user, else the trigger's owner. Only a System Manager can choose another user. | triggers/triggers.py:92-94; flow_trigger.py:83-111 | seen in source | 2027-01-01 |
| <a id="fr59"></a>FR59 | Identity | Guest chats run as Guest; "Website Users" chats run as the signed-in portal user. | api/guest.py:4-10,36-46 | seen in source | 2027-01-01 |
| <a id="fr60"></a>FR60 | Record level | Reads use permission-checked `get_list`; writes go through the normal document save, with permission checks and validation. | builtins.py:275,952-997 | seen in source | 2027-01-01 |
| <a id="fr61"></a>FR61 | **Field level, reads** | **Applied on live records.** `get_list` drops fields above the user's permission level; single records, `execute` and trigger prompts call `apply_fieldlevel_read_permissions`. Tests cover the sandbox and triggers. | frappe/frappe/database/query.py:1750-1826; builtins.py:320-328; utils/safe_exec.py:88-98; triggers.py:107-108; tests/test_safe_exec.py:199, test_ai_triggers.py:401 | seen in source | 2027-01-01 |
| <a id="fr62"></a>FR62 | Field level, writes | Normal save resets values in fields the user may not write. | frappe/frappe/model/document.py:1694-1717 | seen in source | 2027-01-01 |
| <a id="fr63"></a>FR63 | Field level, gaps | Not applied to knowledge search (section 3). `describe` lists every field's name and label without filtering by level. Reports were not traced for field level. | retriever.py:10-16; builtins.py:175-176 | seen in source | 2027-01-01 |
| <a id="fr64"></a>FR64 | Approval modes | Three per chat: **Ask** (person approves each change), **Auto** (default: a small model reviews the call and holds what it denies for the person), **Auto-approve** (no check). | flow_session.json (approval_mode); loop.py:641-663; https://docs.frappe.io/framework/flow/chat | seen in source | 2027-01-01 |
| <a id="fr65"></a>FR65 | Auto reviewer | The reviewer sees the user's words and the tool calls with full arguments, never tool results or the agent's text. Any error, unclear answer or oversized call goes to the person. Its "allow" is stored in the log. | harness agent/auto_review.py:1-9,67-103; loop.py:599-600,873-875 | seen in source | 2027-01-01 |
| <a id="fr66"></a>FR66 | No approval | **Trigger chats and guest chats always run in Auto-approve**; a tool that normally asks runs without asking. | flow_session.py:79-80,393-394; api/guest.py:6-8,44-45 | seen in source | 2027-01-01 |
| <a id="fr67"></a>FR67 | Reads ungated | Reads need no approval. `web_search` needs none either; `web_fetch` is gated. | builtins.py:90-99; https://docs.frappe.io/framework/flow/chat | seen in source | 2027-01-01 |
| <a id="fr68"></a>FR68 | Prompt injection | Defences seen: reviewer does not see tool results; web and docs tools tell the model to treat content as untrusted; web_fetch blocks private addresses; memory is labelled "data, not instructions". No scanner for injected text or personal data. An open proposal asks for hooks for that. | auto_review.py:3-5; harness tools/bundled/web_fetch.py:30,108-109; memory.py:67-70; https://github.com/frappe/frappe/issues/47351 | seen in source | 2027-01-01 |
| <a id="fr69"></a>FR69 | Secrets | Passwords are typed into a box that writes straight to the record; the model never gets the value. | builtins.py:1279-1347 | seen in source | 2027-01-01 |
| <a id="fr70"></a>FR70 | Limits | 100 steps per run by default (built-in assistant 500); optional token budget per run (empty = none); guest API 30 messages per address per hour. | flow_agent.json; assistant.py:10; api/guest.py:32-38 | seen in source | 2027-01-01 |
| <a id="fr71"></a>FR71 | Off switch | `disable_flow` per bench or site; takes up to a minute; a reply already being written finishes. | model.py:37-45; flow/README.md | seen in source | 2027-01-01 |

## 6. Audit and quality

| ID | topic | claim | source | label | date read |
|---|---|---|---|---|---|
| <a id="fr72"></a>FR72 | Run history | Each turn is a Flow Run: status, steps, input, output, tool calls, pending questions, usage, error, and the trigger and record that started it. The chat keeps the full transcript. | flow_run.json; flow_session.json | seen in source | 2027-01-01 |
| <a id="fr73"></a>FR73 | Attribution | Record changes made by an agent carry the agent's name and chat in the Version history, for Flow and MCP. | callback.py:121; frappe/frappe/auth.py:882-897; frappe/frappe/core/doctype/version/version.py:50-51 | seen in source | 2027-01-01 |
| <a id="fr74"></a>FR74 | Who can read | Chats are private to the owner. System Managers see trigger chats (except a Flow User's own) and guest chats, not people's chats; Administrator sees all. | frappe/frappe/flow/permissions.py:42-69 | seen in source | 2027-01-01 |
| <a id="fr75"></a>FR75 | Retention | Trigger and guest chats idle 30 days are deleted by default, with their runs. An agent can set its own retention. | flow_session.py:140-151 | seen in source | 2027-01-01 |
| <a id="fr76"></a>FR76 | Cost | Tokens (input, output, cache read and write) and cost are stored per run as JSON. The chat shows cost so far. | lib/session.py:45,177-178; https://docs.frappe.io/framework/flow/agents | seen in source | 2027-01-01 |
| <a id="fr77"></a>FR77 | Budgets | Only per run. No per-user, per-site or monthly cap, and no usage report, was found. Requested on the older repo. | flow_agent.json (token_budget); https://github.com/frappe/flow_client/issues/113 | seen in source | 2027-01-01 |
| <a id="fr78"></a>FR78 | Feedback | Thumbs up or down with a comment (500 characters) on a finished run. A thumbs-down comment can be saved as agent memory. | api/api.py:426-476 | seen in source | 2027-01-01 |
| <a id="fr79"></a>FR79 | Evals | Not found: no test sets, scoring, accuracy measure or pre-release check for agents in `frappe/flow` or the harness. Ordinary unit tests only. | path search | seen in source | 2027-01-01 |

## 7. What users get

| ID | topic | claim | source | label | date read |
|---|---|---|---|---|---|
| <a id="fr80"></a>FR80 | Chat assistant | Assistant at `/flow` and a side panel on Desk pages (Ctrl+I): questions, reports, record changes, customising the site. | https://docs.frappe.io/framework/flow/introduction; https://docs.frappe.io/framework/flow/chat | vendor docs | 2027-01-01 |
| <a id="fr81"></a>FR81 | AI-built screens and workflows | The assistant can create DocTypes, custom fields, workflows, print formats, and agents, tools and triggers, as ordinary record writes. | https://docs.frappe.io/framework/flow/introduction; assistant.py:55-69 | vendor docs | 2027-01-01 |
| <a id="fr82"></a>FR82 | Ticket triage | No ready-made feature in Helpdesk. An admin can build it with a trigger on HD Ticket; it would run without approval. | helpdesk source search; https://docs.frappe.io/framework/flow/triggers | seen in source | 2027-01-01 |
| <a id="fr83"></a>FR83 | Reply drafts | No ready-made button or agent in Helpdesk. Docs describe drafts through an outside assistant over MCP. | https://docs.frappe.io/helpdesk/ai-agents | vendor docs | 2027-01-01 |
| <a id="fr84"></a>FR84 | Ticket summaries | Not found as a Helpdesk feature (the `ticket_summary` report and `ConversationSummary.vue` are statistics, not AI text). | helpdesk source search | seen in source | 2027-01-01 |
| <a id="fr85"></a>FR85 | Self-service | No customer-portal bot found in Helpdesk. The framework has the building block: a guest chat API with per-agent Chat Access. The portal has a "Copy for LLM" button on articles. | api/guest.py; flow_agent.json; helpdesk/studio/helpdesk/components/knowledge_base/PortalCopyForLLM.vue | seen in source | 2027-01-01 |
| <a id="fr86"></a>FR86 | CRM setup | A setup chat drafts pipeline, team and form settings; its instructions say it never writes a record. | crm/crm/setup/agent.py:22-28; crm/frontend/src/components/FlowSetup/README.md | seen in source | 2027-01-01 |
| <a id="fr87"></a>FR87 | Automation without AI | Automation Flow (beta) is a separate no-code rule builder. No AI step was found in it. | https://docs.frappe.io/framework/automations; frappe/frappe/automation_engine/actions/core.py | vendor docs | 2027-01-01 |
| <a id="fr88"></a>FR88 | Raven (chat app) | Raven has its own separate AI bots on the OpenAI Agents SDK, with OpenAI file search for documents; it does not use Flow. | raven/pyproject.toml; raven/raven/ai/agents_integration.py:283-334 | seen in source | 2027-01-01 |
| <a id="fr89"></a>FR89 | Raven | Its "Get List" tool handler uses `frappe.get_all`, which skips permissions; no check precedes it in that handler. "Get Document" does check record and field permissions. The `get_all` call is also in release v3.3.0. | raven/raven/ai/sdk_tools.py:486-577,730-733 | seen in source | 2027-01-01 |

## 8. Who can set it up

| ID | topic | claim | source | label | date read |
|---|---|---|---|---|---|
| <a id="fr90"></a>FR90 | Admin, no code | A System Manager connects a provider and creates agents, skills, knowledge and triggers in settings, or asks Flow to make them. | https://docs.frappe.io/framework/flow/setup; https://docs.frappe.io/framework/flow/agents | vendor docs | 2027-01-01 |
| <a id="fr91"></a>FR91 | User | A Flow User can chat and make triggers that run as themselves. | https://docs.frappe.io/framework/flow/permissions; flow_trigger.py:83-88 | vendor docs | 2027-01-01 |
| <a id="fr92"></a>FR92 | Developer | Needed for imported tools, app-shipped agents, and a self-hosted server under Supervisor. Trigger conditions are Python expressions and prompts are Jinja. | flow/README.md; https://docs.frappe.io/framework/flow/triggers | vendor docs | 2027-01-01 |

## 9. Price and packaging

| ID | topic | claim | source | label | date read |
|---|---|---|---|---|---|
| <a id="fr93"></a>FR93 | Software | Flow is part of the MIT-licensed framework, with no AI edition or licence key seen in source. Self-hosted cost is the model provider's bill. | flow/README.md; flow/harness/LICENSE | seen in source | 2027-01-01 |
| <a id="fr94"></a>FR94 | Cloud plans | New Frappe Cloud plans include monthly AI credits: Starter $25/month with $2, Growth $100 with $10, Pro $200 with $20, up to Max $1,600 with $160. Credit figures for Growth and above are marked illustrative. Extra credits on demand. | https://frappe.io/cloud/new/pricing | vendor marketing (snippet only) | 2027-01-01 |
| <a id="fr95"></a>FR95 | Cloud plans | Comparison pages say there are no AI seats: AI use is included up to a limit, and you can connect your own provider for more. | https://frappe.io/helpdesk/comparisons/frappe-helpdesk-vs-chatwoot; https://frappe.io/crm/comparisons/frappe-crm-vs-attio | vendor marketing (snippet only) | 2027-01-01 |
| <a id="fr96"></a>FR96 | Conflict | The v16.60 announcement says credits will be bundled "eventually", while the pricing page already lists them. | https://frappe.io/blog/product-updates/announcing-framework-erpnext-and-frappe-hr-v1660 | vendor marketing (snippet only) | 2027-01-01 |
| <a id="fr97"></a>FR97 | Unit of charge | Dollar credits. How credits convert to tokens or models: not found. | https://frappe.io/cloud/new/pricing | vendor marketing (snippet only) | 2027-01-01 |
| <a id="fr98"></a>FR98 | Helpdesk price | Helpdesk from $20/month with unlimited agents, per a comparison page; this does not match the $25 Starter plan. | https://frappe.io/helpdesk/comparisons/frappe-helpdesk-vs-jira-service-management | vendor marketing (snippet only) | 2027-01-01 |

## Community apps (not Frappe; README only)

| ID | topic | claim | source | label | date read |
|---|---|---|---|---|---|
| <a id="fr99"></a>FR99 | Frappe Assistant Core | Community, AGPL-3.0, 344 stars. Free MCP server with 24 tools, OAuth as a real user, audit log of every call. Version 3.0 adds a paid hosted chat (FAC Cloud), off by default. Frappe v15 or v16. | https://github.com/buildswithpaul/Frappe_Assistant_Core | third party | 2027-01-01 |
| <a id="fr100"></a>FR100 | HUF | Community, AGPL-3.0, 131 stars, v1.0.0-beta.13. Claims multi-agent, visual flow builder with approval gates, MCP connections, hybrid search (FTS5, ChromaDB, pgvector), page citations, channel gateways, cost rollups. | https://github.com/tridz-dev/huf | third party | 2027-01-01 |

## Customer pain points

- <a id="fr101"></a>**FR101** **Knowledge search is too slow at service-desk scale.** On Frappe Cloud with about 114,000 documents (242,000 chunks), one search took about 130 s and hit the 120 s limit. One request for three past incidents took 18 searches and 39 minutes. The reporter blames the full vector scan; keyword search alone took 0.01-0.14 s. Open. https://github.com/frappe/frappe/issues/49897 (third party)
- <a id="fr102"></a>**FR102** **Tool calls fail when the web process restarts.** The call is sent once with no retry, and the user is told the write failed. Open. https://github.com/frappe/frappe/issues/48786 (third party)
- <a id="fr103"></a>**FR103** **Token use is high in real sessions.** One dashboard session: 68 model calls, 84 tool calls, about 3.9M input tokens (88% cached). https://github.com/frappe/frappe/issues/47924 . A broad skill loaded on 13 of 13 test requests and added about 2.5K tokens to every later call. https://github.com/frappe/frappe/issues/48744 (third party)
- <a id="fr104"></a>**FR104** **No spending cap per user or month.** One heavy user or runaway trigger can create a large bill. Filed on the older app; no such cap was found in the current code. https://github.com/frappe/flow_client/issues/113 (third party)
- <a id="fr105"></a>**FR105** **API credentials have no narrower scope than the user**, and delete tools in community MCP servers have no real gate. One forum author's view, July 2026, before Flow shipped in v16. https://discuss.frappe.io/t/to-everyone-building-agents-on-frappe-wheres-the-floor/163780 (third party)

## Ten-line summary

1. Flow is Frappe's AI system. It is inside the framework, in released v16 since v16.60 (November 2026), and labelled beta in the docs.
2. It replaces the archived `flow_client` app; `frappe/mcp` is also archived, and Otto is dormant under a personal account.
3. The agent loop runs in one background server per bench; tools run back on the site as the chat owner.
4. Chats are logged durably. Approval pauses survive a restart, but a run cut off by a crash ends as failed and is not resumed.
5. Live record reads and writes follow the user's record and field permissions.
6. Knowledge search does not: anyone who can use an agent can read everything in its knowledge bases. Frappe documents this.
7. By default a second, small model approves changes. Triggers and guest chats change data with no approval.
8. An MCP server is built in and on by default; no MCP client, A2A or eval tooling was found.
9. Tokens, cost, transcripts and thumbs feedback are recorded per run; the only budget is per run.
10. Helpdesk has no ready-made triage, reply-draft, summary or deflection AI. Cloud plans advertise monthly AI credits (snippet only).

## Not found
Topic 2: AI region or residency statement. Topic 4: MCP client, A2A. Topic 5: injection or personal-data scanner. Topic 6: evals or accuracy measurement, per-user or monthly budget. Topic 7: ready-made Helpdesk triage, reply drafts, summaries, portal bot. Topic 9: credit-to-token conversion, Grove price.
