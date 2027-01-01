# How our AI design compares with five other products

Read on 2027-01-01 for TICK-2016. Owner: Solution Architect.

> **Invariants source.** The project description is empty, so the check against its invariants is **incomplete**. The recommendations were checked against [ADR-001](../../adr/ADR-001-platform-blueprint.md) I1 to I9 instead.

## Summary

**Our design is ahead on safety and on surviving failures. It is behind on what the AI knows and on what people get. No customer can use any AI from us today, and all five others already ship some.**

| Topic | Our design against the others | Usable today? |
|---|---|---|
| 1. Architecture | **Ahead.** The only one for which we found that an interrupted service-desk agent goes on from its last saved step | No, being built |
| 2. Models | **Level.** Any model with an OpenAI-style interface; never moved to another region | Settings only. No keys yet, one vendor tested |
| 3. Context and grounding | **Behind all five.** Our AI reads one ticket's fields and nothing else | No, and no design |
| 4. Tools and openness | **Behind on MCP,** the standard by which assistants such as Claude use other software. **Level on A2A,** the standard by which agents talk to each other | No |
| 5. Safety | **Ahead,** with one hole: personal data typed into free text | Partly: isolation and hidden fields work, AI doesn't use them yet |
| 6. Audit and quality | **Ahead** on tests before release. **Behind** on learning from what people reject | No |
| 7. What users get | **Behind.** Triage is planned; reply drafts, summaries and an assistant aren't | No |
| 8. Who can set it up | **Behind** until the screens are built | Model settings by API only |
| 9. Price | **Not decided.** Customers pay their own model provider | No |

**Three things others do better**

1. **They ground answers in knowledge.** Salesforce, ServiceNow and Frappe search articles and records by meaning as well as by words. Freshworks searches articles, files and connected apps. Twenty searches records by words.
2. **They help the person at the desk.** ServiceNow, Salesforce and Freshworks draft replies and summarise tickets. We have neither, nor a plan for it.
3. **They let other assistants in.** All five have an MCP server. We don't.

**What to do about it**

| # | Gap | Recommendation |
|---|---|---|
| G1 | When a person rejects a suggestion, we don't keep why | **Change the design now,** in the first AI triage story (S40) |
| G2 | The AI can't look anything up | **Change the design now:** start the decision record on search and retrieval. Build it after S40 |
| G3 | There is no monthly limit on AI cost that works | **Change the plan now.** It is designed, but no story builds it |
| G4 | AI only starts from a workflow, never when a person asks | **Record for later,** as one design with reply drafts and summaries |
| G5 to G10 | [Below](#gaps-ranked) | Later, already planned, or don't do |

**The owner decided on 2027-01-01:** this report shows where we are behind, and its findings go into the list of [future enhancements](../../future-enhancements/README.md). No story or design changes now. The table keeps our recommendations as they were made. Sources for this page are in the sections below.

## How to read this

- **Built** = in `main` today. **Designed** = decided in writing, but not in `main`; most of it isn't built at all. **Absent** = neither. A design is never counted as a feature.
- **References** such as [SF1·D](evidence/salesforce.md#sf1) lead to a numbered row in [evidence/](evidence/), with its source, label and date. The letter is the label: **S** seen in source, **D** vendor docs, **M** vendor marketing, **T** third party, **N** nothing found. **†** = we read only a search excerpt, not the page. All rows were read on 2027-01-01.
- **"Not found" doesn't mean "no".** Three of the five products are closed, and many Salesforce help pages can't be opened by our tools.
- We only read. No product was installed, run or timed, and no code was copied.
- **Names that changed in 2026:** ServiceNow now calls Now Assist "ServiceNow Otto" [SN1·M](evidence/servicenow.md#sn1) [SN2·D†](evidence/servicenow.md#sn2). Salesforce calls Data Cloud "Data 360" [SF28·D](evidence/salesforce.md#sf28).
- **Our codes:** S36 to S45, S56, S86 = the AI stories. ADR-012 = our decision on AI in workflows, with amendments A1 to A4 and errata E1 to E10. ADR-019 = named actions. ADR-023 = stored keys.

## Our architecture

```mermaid
flowchart LR
  T["Ticket changes"] --> W["Workflow (Temporal + Go)<br/>BUILT"]
  W --> A["AI step: agent loop (ADK for Go)<br/>DESIGNED, S38 being built"]
  A --> M["Model chosen by the customer<br/>port BUILT, keys S86"]
  A --> R["Reads: this ticket's fields,<br/>hidden fields removed<br/>DESIGNED, S40"]
  A --> G["Checks in Go<br/>DESIGNED, S40"]
  G --> P["A person accepts or rejects<br/>DESIGNED, S40"]
  P --> D["Normal write path + audit log<br/>BUILT"]
  A --> L["Log of every turn<br/>tables BUILT, API S39"]
  A -.-> X["Customer's own agent over A2A<br/>DESIGNED, S41 and S43"]
  A -.-> K["Knowledge and past tickets<br/>ABSENT"]
```

Status on 2027-01-01, `main` at `51eb6e1c1c`:

| State | What |
|---|---|
| **Built** | Signal numbers (S36). The nine AI tables, the model port, model settings per customer, the region check when a model is resolved (S37). The [A2A client library](../../../internal/ai/a2a). None of it has a caller yet: no feature calls a model |
| **Designed, being built** | Agent loop (S38, TICK-1331): on its story branch. AI run view API (S39, TICK-1332): its API and test kit are merged into the story branch, not into `main` |
| **Designed, not started** | AI triage (S40), customers' agents (S41, S43), customers' own agent versions and their test gate (S42), Azure and Bedrock (S44), AI that acts by itself, and feedback (S45), AI-drafted access rules and layouts (S56), customers' model keys (S86), admin screens (TICK-1871, TICK-1872). A design for AI-drafted workflows is still to be written (TICK-1991) |
| **Absent** | Search by meaning, knowledge articles, reply drafts, summaries, a chat assistant, a self-service bot, an MCP server or client |

## Comparison

"Ours" describes the design; the state is in bold.

| Topic | Ours | Frappe | Twenty CRM | Salesforce | ServiceNow | Freshworks |
|---|---|---|---|---|---|---|
| **1. Architecture** | Each agent is a child workflow in Temporal, run by Google ADK for Go. After a crash, saved model answers and changes aren't repeated; a cut-off model call is. A person may take up to 30 days. **Designed** ([ADR-012](../../adr/ADR-012-ai-in-workflows.md) D1, D2; [A3](../../adr/ADR-012-A3-one-exit-from-an-ai-step.md) P8) | Own loop in one background server per installation [FR15·S](evidence/frappe.md#fr15) [FR16·S](evidence/frappe.md#fr16). A crash ends the run as an error [FR19·S](evidence/frappe.md#fr19). An approval can wait across a restart [FR23·S](evidence/frappe.md#fr23) | Loop on the Vercel AI SDK in queue jobs [TW1·S](evidence/twenty.md#tw1) [TW3·S](evidence/twenty.md#tw3). A crash fails the run [TW4·S](evidence/twenty.md#tw4). Waits are database rows, up to 365 days, or without limit for events [TW6·S](evidence/twenty.md#tw6) [TW7·S](evidence/twenty.md#tw7) | Hosted engine that mixes fixed logic and model steps [SF1·D](evidence/salesforce.md#sf1) [SF2·D](evidence/salesforce.md#sf2). Sessions close after 72 or 2 hours, sources differ [SF7·D†](evidence/salesforce.md#sf7) [SF8·D†](evidence/salesforce.md#sf8). Checkpoints described as in progress [SF10·D](evidence/salesforce.md#sf10) | A model-driven orchestrator [SN4·D](evidence/servicenow.md#sn4). State in tables, failures retried 3 times [SN6·D](evidence/servicenow.md#sn6) [SN7·D](evidence/servicenow.md#sn7). Resume after a restart: not found [SN8·N](evidence/servicenow.md#sn8). Supervised steps in unattended runs stall [SN9·D](evidence/servicenow.md#sn9) | Agents run workflows that admins build from blocks [FW4·D](evidence/freshworks.md#fw4) [FW5·D](evidence/freshworks.md#fw5). Crash, retry and long waits: not found [FW11·N](evidence/freshworks.md#fw11) |
| **2. Models** | One model per job and customer; the installation's or the customer's own address. Self-hosting possible. **Built.** Keys: **designed** (S86). Only Gemini is tested ([report](../../quality/model-provider-spike.md)). A model outside the customer's region is refused: **built** when a model is resolved; before every call **designed** ([E8](../../adr/ADR-012-E8-ai-settings-before-every-call.md)) | 12 built-in providers and compatible servers, own key, self-hosting [FR25·S](evidence/frappe.md#fr25) [FR26·S](evidence/frappe.md#fr26) [FR27·D](evidence/frappe.md#fr27). Region: not found [FR29·D](evidence/frappe.md#fr29) | Cloud: Twenty's accounts only, no own key [TW15·D](evidence/twenty.md#tw15). Self-hosted: own keys [TW16·D](evidence/twenty.md#tw16). EU-only policy, behind a flag [TW18·S](evidence/twenty.md#tw18) | Managed mix, or the customer's account at four providers [SF15·D†](evidence/salesforce.md#sf15) [SF17·D†](evidence/salesforce.md#sf17). Without a model in the region, requests go to the US [SF20·D†](evidence/salesforce.md#sf20); a setting stops that for some models [SF21·D†](evidence/salesforce.md#sf21). Running it yourself: not found [SF19·D†](evidence/salesforce.md#sf19) | Third-party models by default [SN13·D](evidence/servicenow.md#sn13), own keys [SN16·D](evidence/servicenow.md#sn16), one model for self-hosted customers [SN19·D](evidence/servicenow.md#sn19). Overflow to Azure is on by default [SN23·D](evidence/servicenow.md#sn23) | Freshworks picks the models [FW12·M](evidence/freshworks.md#fw12) [FW13·D](evidence/freshworks.md#fw13). Own model and self-hosting: not found [FW16·N](evidence/freshworks.md#fw16) [FW17·N](evidence/freshworks.md#fw17). Some features for India, Australia and the Middle East run in the US [FW19·D](evidence/freshworks.md#fw19) |
| **3. Context and grounding** | The fields of one ticket and the category list. No comments, links, articles or other tickets (A3 P12). **Designed.** Search by meaning (RAG), articles, similar tickets: **absent** | Live records, plus knowledge from files, pages and records [FR31·S](evidence/frappe.md#fr31) [FR33·D](evidence/frappe.md#fr33). Vector and word search merged [FR36·S](evidence/frappe.md#fr36). Knowledge search **ignores the user's permissions** [FR40·S](evidence/frappe.md#fr40) [FR42·D](evidence/frappe.md#fr42) | Live records and full-text search [TW22·S](evidence/twenty.md#tw22) [TW23·S](evidence/twenty.md#tw23). Vectors: not found [TW24·S](evidence/twenty.md#tw24). Permissions apply to each query [TW29·S](evidence/twenty.md#tw29) | Articles, files, web and cases in vector or hybrid indexes [SF23·D](evidence/salesforce.md#sf23) [SF24·D](evidence/salesforce.md#sf24) [SF25·D](evidence/salesforce.md#sf25). Row checks on results [SF30·D†](evidence/salesforce.md#sf30). What happens to hidden fields inside a chunk: not found [SF34·N](evidence/salesforce.md#sf34) | Hybrid search with re-ranking [SN25·D](evidence/servicenow.md#sn25) [SN27·D](evidence/servicenow.md#sn27), filtered by the user's access [SN33·D](evidence/servicenow.md#sn33). Scripted and conditional field rules aren't supported [SN34·D](evidence/servicenow.md#sn34) | Articles, files, sites and connected apps [FW26·D](evidence/freshworks.md#fw26) [FW29·D](evidence/freshworks.md#fw29). Connected apps filter by user [FW32·D](evidence/freshworks.md#fw32); Freshdesk uses only public articles [FW34·D](evidence/freshworks.md#fw34). Vector store: not found [FW25·D](evidence/freshworks.md#fw25) |
| **4. Tools and openness** | The AI may use only the named actions listed on its step. **Designed** ([ADR-019](../../adr/ADR-019-tenant-ontology.md) D13). A2A: client library **built**, feature **designed** (S41, S43). MCP server and client: **absent**; ADR-012 D6 leaves room for a server | Broad tools, including sandboxed Python [FR45·S](evidence/frappe.md#fr45). MCP server built in, on by default [FR47·S](evidence/frappe.md#fr47). MCP client: not found [FR50·S](evidence/frappe.md#fr50). A2A: not found [FR53·N](evidence/frappe.md#fr53) | Records, email, web calls, workflows [TW30·S](evidence/twenty.md#tw30). MCP server [TW31·D](evidence/twenty.md#tw31) and client [TW33·S](evidence/twenty.md#tw33). A2A: not found [TW35·S](evidence/twenty.md#tw35) | Flow, Apex, prompts [SF36·M](evidence/salesforce.md#sf36). MCP servers generally available [SF39·D](evidence/salesforce.md#sf39); client called beta in April 2026 [SF37·M](evidence/salesforce.md#sf37). A2A announced, status unclear [SF41·M](evidence/salesforce.md#sf41) [SF42·D†](evidence/salesforce.md#sf42) | Many tool types [SN38·D](evidence/servicenow.md#sn38), MCP client [SN39·D](evidence/servicenow.md#sn39), MCP server in the top tier only [SN40·D](evidence/servicenow.md#sn40) [SN41·D](evidence/servicenow.md#sn41), A2A [SN42·D](evidence/servicenow.md#sn42), a gateway over outside tools [SN43·D](evidence/servicenow.md#sn43) | API calls and 30 integrations [FW36·D](evidence/freshworks.md#fw36). MCP server in both products [FW37·D](evidence/freshworks.md#fw37) [FW39·D](evidence/freshworks.md#fw39). MCP client announced as early access [FW41·M](evidence/freshworks.md#fw41). A2A "being explored" in 2025 [FW43·T](evidence/freshworks.md#fw43) |
| **5. Safety** | Customers are separated in the database: **built**. **Designed:** hidden fields never reach the model; every suggestion waits for a person; someone with a hidden field can't see a free-text suggestion that might reveal it (A3 P11); at most 50 turns and 100 tool calls. Detection of attacks or of personal data in text: **absent** | One database per customer [FR55·S](evidence/frappe.md#fr55). Record and field rules on live reads [FR61·S](evidence/frappe.md#fr61). By default a small model approves changes [FR64·S](evidence/frappe.md#fr64); triggers and guest chats change data with no approval [FR66·S](evidence/frappe.md#fr66) | Field rules shape tools and queries [TW40·S](evidence/twenty.md#tw40). Approval is the model's choice [TW44·S](evidence/twenty.md#tw44). Against attacks: prompt text and escaping [TW43·S](evidence/twenty.md#tw43). A past leak across customers [TW49·D](evidence/twenty.md#tw49) | Service agents share one account, so a builder must filter records [SF45·D†](evidence/salesforce.md#sf45) [SF46·D†](evidence/salesforce.md#sf46) [SF47·T](evidence/salesforce.md#sf47). Data masking is off for agents [SF50·D](evidence/salesforce.md#sf50). Attack detection [SF57·D†](evidence/salesforce.md#sf57). Confirmation by the person chatting [SF59·D†](evidence/salesforce.md#sf59) | Runs as the user or as a fixed AI account [SN44·D](evidence/servicenow.md#sn44). Approval per tool [SN56·D](evidence/servicenow.md#sn56). Attack blocking on, except for custom skills and MCP calls [SN62·D](evidence/servicenow.md#sn62) [SN63·D](evidence/servicenow.md#sn63). Optional masking [SN64·D](evidence/servicenow.md#sn64) | Prompt shields and content filters [FW51·D](evidence/freshworks.md#fw51). Confirmation by the person chatting [FW55·D](evidence/freshworks.md#fw55). Field-level limits: not found [FW49·N](evidence/freshworks.md#fw49) |
| **6. Audit and quality** | Tables for turns, tools, tokens and cost, each turn chained by hashes: **built**, empty. **Designed:** the view (S39); triage opens only after a real model passes 200 test tickets and 120 attacks ([A4](../../adr/ADR-012-A4-ai-accuracy-check.md)). Feedback: **designed** for S45. Monthly limit: a column, nothing uses it | Run, tool, token and cost records [FR72·S](evidence/frappe.md#fr72) [FR76·S](evidence/frappe.md#fr76). Thumbs with a comment [FR78·S](evidence/frappe.md#fr78). Limit per run only [FR77·S](evidence/frappe.md#fr77). Tests: not found [FR79·S](evidence/frappe.md#fr79) | Runs, tokens, credits [TW50·S](evidence/twenty.md#tw50) [TW51·S](evidence/twenty.md#tw51). Limits per day to month that stop runs [TW54·S](evidence/twenty.md#tw54) [TW55·D](evidence/twenty.md#tw55). Agent tests were removed [TW52·S](evidence/twenty.md#tw52). Rating: not found [TW53·S](evidence/twenty.md#tw53) | Step traces [SF62·M](evidence/salesforce.md#sf62), feedback with a reason [SF64·D](evidence/salesforce.md#sf64), batch tests [SF66·D](evidence/salesforce.md#sf66), live quality scores [SF69·D](evidence/salesforce.md#sf69). Usage isn't stopped when credits run out [SF72·M](evidence/salesforce.md#sf72) | Runs and traces [SN70·D](evidence/servicenow.md#sn70) [SN72·D](evidence/servicenow.md#sn72), scored tests [SN73·D](evidence/servicenow.md#sn73); no rule found that a test must pass [SN74·D](evidence/servicenow.md#sn74). Alerts, no hard limit found [SN80·D](evidence/servicenow.md#sn80) | Conversation logs, open to everyone with Studio access [FW61·D](evidence/freshworks.md#fw61) [FW62·D](evidence/freshworks.md#fw62). Batch tests without a score [FW66·D](evidence/freshworks.md#fw66). "Was this helpful?" [FW70·D](evidence/freshworks.md#fw70). Release gate: not found [FW68·N](evidence/freshworks.md#fw68) |
| **7. What users get** | Triage suggestions: **designed** (S40). AI-drafted access rules and layouts: **designed** (S56); workflows: only a request for a design (TICK-1991). Reply drafts, summaries, assistant, self-service: **absent** | Chat assistant [FR80·D](evidence/frappe.md#fr80) that also builds record types and workflows [FR81·D](evidence/frappe.md#fr81). In Helpdesk, ready-made triage, drafts and summaries: not found [FR82·S](evidence/frappe.md#fr82) [FR83·D](evidence/frappe.md#fr83) [FR84·S](evidence/frappe.md#fr84) | Chat assistant and agents [TW57·D](evidence/twenty.md#tw57), AI-built workflows and dashboards [TW59·S](evidence/twenty.md#tw59) [TW60·S](evidence/twenty.md#tw60). Self-service bot: not found [TW61·D](evidence/twenty.md#tw61) | Triage, reply drafts, summaries, service agents on many channels [SF73·D](evidence/salesforce.md#sf73); an ITSM product [SF75·M](evidence/salesforce.md#sf75); AI-drafted flows [SF78·D†](evidence/salesforce.md#sf78). AI-built screens: not found | Summaries, drafts, resolution notes [SN81·D](evidence/servicenow.md#sn81), triage [SN82·D](evidence/servicenow.md#sn82), self-service and voice [SN83·D](evidence/servicenow.md#sn83), AI-built apps [SN85·D](evidence/servicenow.md#sn85) | Summaries, drafts, similar tickets and more [FW72·D](evidence/freshworks.md#fw72), portal, Teams and Slack agents [FW73·D](evidence/freshworks.md#fw73), triage [FW75·D](evidence/freshworks.md#fw75), AI-built workflows [FW76·M](evidence/freshworks.md#fw76). AI-built screens: not found [FW77·M](evidence/freshworks.md#fw77) |
| **8. Who can set it up** | Model settings: an admin, by API. **Built.** Screens: **designed** (TICK-1871, TICK-1872). Own agent versions: **designed** (S42) | An admin, no code [FR90·D](evidence/frappe.md#fr90); code for app tools [FR92·D](evidence/frappe.md#fr92) | An admin, no code [TW62·D](evidence/twenty.md#tw62); code for packaged agents [TW36·D](evidence/twenty.md#tw36) | No-code builder [SF80·D](evidence/salesforce.md#sf80); custom Apex actions are code [SF81·D](evidence/salesforce.md#sf81) | Guided setup [SN86·D](evidence/servicenow.md#sn86); building new agents needs the top tier [SN87·D](evidence/servicenow.md#sn87) | No-code studio [FW78·D](evidence/freshworks.md#fw78); API steps need technical details [FW79·D](evidence/freshworks.md#fw79) |
| **9. Price and packaging** | No price decided: **absent**. Customers on their own model pay its provider. Token prices can be entered: **built** | Free software [FR93·S](evidence/frappe.md#fr93). Cloud plans list monthly AI credits, $2 to $160 [FR94·M†](evidence/frappe.md#fr94) | $9 to $39 per user a month, with an AI allowance [TW64·M](evidence/twenty.md#tw64) [TW65·D](evidence/twenty.md#tw65); further use at $1 a credit [TW66·D](evidence/twenty.md#tw66) | $0.10 per action or $2 per conversation [SF82·M](evidence/salesforce.md#sf82); or $150 per user a month, unmetered [SF85·M](evidence/salesforce.md#sf85) | Three tiers, usage in "assists" [SN89·D](evidence/servicenow.md#sn89) [SN92·D](evidence/servicenow.md#sn92). Prices not published [SN90·T](evidence/servicenow.md#sn90) | Freshdesk: $49 per 100 sessions after 500 free [FW87·M](evidence/freshworks.md#fw87). Copilot $29 per agent a month [FW84·D](evidence/freshworks.md#fw84) [FW87·M](evidence/freshworks.md#fw87). MCP charged per call [FW90·D](evidence/freshworks.md#fw90) |

## Product by product

### Frappe

**Official:** Flow, an agent system inside the Frappe framework, in released version 16 since November 2026 and labelled beta [FR4·S](evidence/frappe.md#fr4) [FR5·D](evidence/frappe.md#fr5). It replaces the archived app `flow_client` [FR2·S](evidence/frappe.md#fr2). CRM ships a setup agent on it [FR8·S](evidence/frappe.md#fr8). Helpdesk ships no AI of its own [FR11·S](evidence/frappe.md#fr11). **Community:** Frappe Assistant Core [FR99·T](evidence/frappe.md#fr99) and HUF [FR100·T](evidence/frappe.md#fr100).

- **Better than us:** usable today, free, any model, a built-in MCP server, and an admin can ask it to build things in plain words.
- **Worse:** its knowledge search leaves permissions to whoever set it up. Unattended agents write without approval. One user measured about 130 seconds per knowledge search at 242,000 text pieces [FR101·T](evidence/frappe.md#fr101).
- **Licence:** the framework and Flow are MIT [FR3·S](evidence/frappe.md#fr3); Helpdesk, CRM, Raven and `flow_client` are AGPL-3.0. `mcp-gateway` has no licence file [FR51·S](evidence/frappe.md#fr51).

### Twenty CRM

- **Better than us:** it stores long waits well [TW6·S](evidence/twenty.md#tw6) [TW8·S](evidence/twenty.md#tw8), enforces spending limits [TW54·S](evidence/twenty.md#tw54), works with MCP in both directions, and builds workflows from chat. A person can edit a proposed call before approving it [TW44·S](evidence/twenty.md#tw44).
- **Worse:** a crash fails the run. The model decides whether to ask a person. It removed its agent tests. Cloud customers can't bring their own model key.
- **Like us:** a hidden field is kept away from the model, in the tool's description and in the query [TW40·S](evidence/twenty.md#tw40).
- **Licence:** AGPL-3.0, with some files under a commercial licence and some packages MIT [TW69·S](evidence/twenty.md#tw69).

### Salesforce

- **Better than us:** the widest grounding, live quality scores, batch tests, and an ITSM product on top [SF75·M](evidence/salesforce.md#sf75).
- **Worse:** service agents use one shared account. Hidden instructions in a public web form made an agent send out CRM data (ForcedLeak, 2025) [SF90·T](evidence/salesforce.md#sf90), and a similar attack was reported in 2026 [SF91·T](evidence/salesforce.md#sf91). Its own engineers describe resuming from checkpoints as work in progress [SF10·D](evidence/salesforce.md#sf10).
- **Weak evidence:** most help pages could be read only as excerpts (†).

### ServiceNow

- **Better than us:** the most complete set for service desks, control over outside agents and MCP tools, and an emergency stop across vendors [SN60·D](evidence/servicenow.md#sn60).
- **Worse:** several protections are off or only warn by default [SN59·D](evidence/servicenow.md#sn59) [SN63·D](evidence/servicenow.md#sn63). Serious AI flaws were reported in 2025 and 2026 [SN65·T](evidence/servicenow.md#sn65) [SN67·T](evidence/servicenow.md#sn67) [SN68·T](evidence/servicenow.md#sn68). In one, the step that asks for confirmation didn't help, because the attacker confirmed it [SN66·T](evidence/servicenow.md#sn66).
- **Lesson for us:** the person who approves must be signed in separately from whoever started the AI. Ours is: accepting needs a signed-in person with the right to make the change (ADR-012 D8).

### Freshworks

Freshservice and Freshdesk differ; the evidence rows say which is meant.

- **Better than us:** ready-made help for agents and requesters, set up without code, with most prices published.
- **Worse:** no choice of model, and some models train on several customers' data unless the customer opts out by email [FW22·D](evidence/freshworks.md#fw22) [FW23·D](evidence/freshworks.md#fw23). Everyone with access to the agent studio can read every conversation [FW62·D](evidence/freshworks.md#fw62).

## Where our design costs more than theirs

| Cost | Who pays | Why we accept it |
|---|---|---|
| **Time.** ADR-012 was accepted on 2026-12-08. Since then it has had 4 amendments and 10 errata, and no customer can use AI yet | Customers, sales | Wrong rules on who sees what are hard to repair once data exists |
| **Every ADK update is a change to running workflows:** a queue per version, a replay test, and up to 30 days until old runs are gone (ADR-012 D1a, R7). Frappe and Twenty restart a process | Our engineers | It is the price of resuming after a crash |
| **Two releases per new kind of step:** one that understands it, one that lets customers publish it | Our engineers | The same |
| **More to run:** Temporal and its database beside ours. Twenty uses a job queue and PostgreSQL; Frappe one extra process | Whoever runs the installation | Ordinary workflows need Temporal anyway |
| **Fewer people can decide.** Someone with a hidden field never sees the AI's reason, and never a suggestion with free text. If nobody qualifies, it times out | Customers who hide fields | The suggestion could give away what is hidden |
| **Rows kept for good.** One row per run, turn, action and suggestion stays until the customer leaves (PLAN-013 D-13-19); texts go after 30 days by default | Whoever runs the database | A missing row could start an agent twice. Growth hasn't been measured |
| **The customer brings a model.** The others include one or sell usage | Customers without a provider | An operator can offer the installation's own models |

## Gaps, ranked

The first four could change a table, an API or a story from S38 to S40.

### G1. We don't keep why a person rejected a suggestion

- **Missing:** `ai_suggestion` stores accepted or rejected, who and when. It doesn't say what was wrong, or what would have been right. Feedback comes with S45, part 2. But S45 starts after 200 decided suggestions, and by then the reasons for those are gone.
- **Who feels it:** administrators who ask why the AI is often wrong, and we, when we tune it.
- **Evidence:** Salesforce stores thumbs down with a reason [SF64·D](evidence/salesforce.md#sf64), Frappe with a comment [FR78·S](evidence/frappe.md#fr78). In Twenty a person can correct a proposal before approving it [TW44·S](evidence/twenty.md#tw44).
- **Recommendation: change the design now.** In **S40** (TICK-1360), `:reject` takes an optional reason from a fixed list, such as wrong values, not needed, not enough information, looks manipulated, other. One nullable column on `ai_suggestion`. **No free text,** because it could carry a hidden value; show the reason only to readers from whom nothing is hidden. It needs a short erratum to ADR-012-A3. Accepting with a correction is a bigger change: leave it to S45. TICK-1872 adds the list to the screen.

### G2. The AI can't look anything up

- **Missing:** search by meaning, knowledge articles and similar tickets. There is no design, table or story, only two broad backlog items, TICK-27 (search) and TICK-28 (AI assistance).
- **Who feels it:** everyone who expects an answer, not just a category. It also limits how good triage can get.
- **Evidence:** topic 3 for all five. Frappe shows what to avoid: permissions dropped at indexing [FR40·S](evidence/frappe.md#fr40) [FR41·S](evidence/frappe.md#fr41) and a full scan that is too slow [FR101·T](evidence/frappe.md#fr101). ServiceNow's search doesn't support some field rules [SN34·D](evidence/servicenow.md#sn34).
- **Recommendation: change the design now,** but build it after S40. S38 to S40 stay as they are: their closed list of tools is right until this is settled. Start the decision record before **S42**, where customers choose their agents' tools. It must answer:
  1. Permissions inside the search query, never filtering afterwards (TICK-28 already demands this).
  2. What happens to text from a field that some people can't see.
  3. **Who may see and decide on a suggestion that used other tickets.** Today's rule looks only at the run's own ticket. So each run must record which records it read, and that record must outlive the 30 days after which texts are deleted. This adds a table.
  4. Speed at our scale: a design spike first, before any story builds on it.

### G3. The monthly limit on AI cost doesn't work

- **Missing:** the column `monthly_cost_cap_micros` exists, but no API sets it and nothing checks it. A limit per step is being built. PLAN-013 put the monthly one off until "the first admin console story". That console exists now, and neither TICK-1872 nor any other story mentions the limit.
- **Who feels it:** the administrator who gets the provider's bill.
- **Evidence:** Twenty stops a run after the step that uses up its credits; its docs say work already running can go slightly over the limit [TW54·S](evidence/twenty.md#tw54) [TW55·D](evidence/twenty.md#tw55). Salesforce [SF72·M](evidence/salesforce.md#sf72) and ServiceNow [SN80·D](evidence/servicenow.md#sn80) only warn. Users of Frappe's older app asked for one [FR104·T](evidence/frappe.md#fr104).
- **Recommendation: change the plan now.** ADR-012's detailed text (RFC-030 D30) decides that there is a limit, but not how it holds when many agents ask at once. That needs a counter that parallel calls update one at a time; the proposal uses one new table ([proposal](../../future-enhancements/ai-reject-reason-and-cost-limit/PROPOSAL.md)). The check belongs beside the one before every model call (ADR-012-E8), in **S40** with the limit on parallel runs (TICK-1362). The settings API gains one field, and TICK-1872 the input. Runs on a model without a price can't be counted, so the proposal refuses them while a limit is set.

### G4. AI starts only from a workflow, never when a person asks

- **Missing:** reply drafts, ticket summaries and an assistant beside the ticket. `ai_draft` steps are refused, and no story changes that.
- **Who feels it:** everyone who answers tickets. Of all gaps, this is the one they would notice first.
- **Evidence:** [SN81·D](evidence/servicenow.md#sn81) [SF73·D](evidence/salesforce.md#sf73) [FW72·D](evidence/freshworks.md#fw72); general assistants in [FR80·D](evidence/frappe.md#fr80) and [TW57·D](evidence/twenty.md#tw57).
- **What it touches:** `agent_run` and the **S39** API require a workflow and a step. Our agents also act as an app's account, while TICK-28 wants such help to act as the person who asks. That would solve a problem too: a draft made only from what this person may read can be shown to them.
- **Recommendation: record for later,** as one design for drafts, summaries and the assistant. Look again when S40 is accepted. **Don't loosen S39 for it.** A run that a person starts has no path, no approval step and another identity, so it should get a table and routes of its own.

### G5. Other assistants can't use our product, and our agents can't use outside tools (MCP)

- **Who feels it:** customers who work in Claude, ChatGPT or Copilot, and administrators with tools elsewhere.
- **Evidence:** servers [FR47·S](evidence/frappe.md#fr47) [TW31·D](evidence/twenty.md#tw31) [SF39·D](evidence/salesforce.md#sf39) [SN40·D](evidence/servicenow.md#sn40) [FW37·D](evidence/freshworks.md#fw37); clients [TW33·S](evidence/twenty.md#tw33) [SN39·D](evidence/servicenow.md#sn39) [SF37·M](evidence/salesforce.md#sf37).
- **Recommendation: record for later,** as two entries. The server comes first: a thin layer over our public API, acting as the signed-in person, with no new tables expected (unverified). PLAN-013 waits until "a tenant asks for MCP". With five of five offering it, I would look again when S41's tool surface is built. Outside tools for our agents need the rules for data that leaves (ADR-012 D8), so they come after S42.

### G6. Personal data typed into free text reaches the model

- **Missing:** we remove hidden **fields**. An identity number typed into the description goes to the model.
- **Who feels it:** customers in regulated work, such as the loans and visas in our [vision](../vision.md).
- **Evidence:** ServiceNow offers masking and warns of less accurate results [SN64·D](evidence/servicenow.md#sn64). Freshdesk claims detection, without details [FW53·D](evidence/freshworks.md#fw53). Salesforce switched it off for agents because it hinders them [SF51·M](evidence/salesforce.md#sf51).
- **Recommendation: record for later.** Today's protection: AI is off until the customer switches it on, in a region it allows, with a model it chose, and an administrator can keep the description from the agent. Say this on the screen that switches AI on.

### G7. No self-service assistant for requesters

- **Who feels it:** requesters who could solve it themselves, and the desk that gets the ticket.
- **Evidence:** [SN83·D](evidence/servicenow.md#sn83) [SF73·D](evidence/salesforce.md#sf73) [FW73·D](evidence/freshworks.md#fw73).
- **Recommendation: record for later.** It needs G2 and G4 first.

### G8. Already planned

| Missing today | Others | Our story |
|---|---|---|
| Keys for a customer's own model | [FR26·S](evidence/frappe.md#fr26) [SF17·D†](evidence/salesforce.md#sf17) [SN16·D](evidence/servicenow.md#sn16) | S86 |
| Azure OpenAI and Amazon Bedrock | [SF17·D†](evidence/salesforce.md#sf17) [SN12·D](evidence/servicenow.md#sn12) | S44 |
| Screens for models, runs, suggestions and AI steps | [FR90·D](evidence/frappe.md#fr90) [TW62·D](evidence/twenty.md#tw62) [SF80·D](evidence/salesforce.md#sf80) | TICK-1871, TICK-1872 |
| Agents written by administrators, with tests | [SF80·D](evidence/salesforce.md#sf80) [SN86·D](evidence/servicenow.md#sn86) [FW78·D](evidence/freshworks.md#fw78) | S42 |
| Accuracy tracking in daily use | [SF69·D](evidence/salesforce.md#sf69) [SN76·D](evidence/servicenow.md#sn76) | S45, part 2 |
| Workflows, layouts and access rules drafted by AI | [TW59·S](evidence/twenty.md#tw59) [SF78·D†](evidence/salesforce.md#sf78) [FW76·M](evidence/freshworks.md#fw76) | TICK-1991 (design), S56 |

### G9. No detector for attacks hidden in text

- **Evidence:** [SF57·D†](evidence/salesforce.md#sf57) [SN62·D](evidence/servicenow.md#sn62) [FW51·D](evidence/freshworks.md#fw51). ServiceNow says its detector may miss attacks [SN62·D](evidence/servicenow.md#sn62); an attack was shown to work with such protection on [SN67·T](evidence/servicenow.md#sn67).
- **Recommendation: don't do it now.** Our protection doesn't depend on spotting the attack: the AI can only propose listed actions on one ticket, and a person decides. A detector adds cost, delay and false alarms. Look again in S45, before AI acts by itself.

### G10. No switch to another model during an outage

- **Evidence:** Salesforce moves OpenAI calls to Azure by itself [SF14·M](evidence/salesforce.md#sf14).
- **Recommendation: don't do it.** It could send data to a provider or region the customer didn't choose (ADR-012 D7). The workflow takes its "failed" path, and a person goes on.

## What the owner decided

On 2027-01-01 the owner said that this report was made to find where we are behind, and that the findings belong in the list of [future enhancements](../../future-enhancements/README.md).

- **G1 to G7, G9 and G10 are listed there,** each as "decision not taken", with the moment to look again. G8 isn't, because its parts are already planned.
- **Two of them have an early moment:** the reason for a rejection (G1) before the first task of S40 starts, and the monthly cost limit (G3) before customers can publish AI steps. A [draft design](../../future-enhancements/ai-reject-reason-and-cost-limit/PROPOSAL.md) for both is kept there.
- **Nothing else follows from this report** until the owner asks for it.
