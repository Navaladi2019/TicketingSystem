"""Bruno folder for story S39 (TICK-1332), the AI run view (TICK-1357;
ADR-012-A3 P11). Imported by collection.py; the helpers req, token and
problem_req come from there. No workflow can have an AI step before S40, so the
stack has no AI run: the folder asserts who is refused and the empty answers.
What a run shows is asserted by the folder S39-kit and in CI (internal/server/ai_runs_integration_test.go).

s39_kit is the folder S39-kit: the acceptance checks of the story, kit TICK-1358.
scripts/acceptance/s39.sh writes the AI runs into the database, then runs it and
passes what it needs with --env-var. A run's ids start with s39k_run; the last two
digits are the kind (1 an AI run, 2 its workflow run, 3 its suggestion) and the
number of the run (docs/acceptance/S39/seed/main.go).
"""

from kits_s89 import ANSWER
from kits_s90 import NO_404


def s39(req, token, problem_req):
    runs = "{{core_url}}/api/v1/ai/runs"
    unknown = "00000000-0000-4000-8000-000000000039"
    one, of = runs + "/" + unknown, runs + "?workflow_id=" + unknown
    a = {"auth": "admin_a_token"}
    no_404 = "N.status(404);\ntest('not_found', () => expect(N.json().code).to.eql('not_found'));"
    items = [
        token("Sign in as admin@tenant-a (tenant A's admins group)", "admin_a_username", "admin_a_password", "admin_a_token"),
        token("Sign in as agent@tenant-a (Alice)", "alice_username", "alice_password", "alice_token"),
        token("Sign in as auditor@tenant-a", "auditor_a_username", "auditor_a_password", "auditor_a_token"),
        req("getAIRun 404: an unknown run", "GET", one, **a, tests=no_404),
        req("getAIRun 404: not an id", "GET", runs + "/nope", **a, tests=no_404),
        problem_req("getAIRun 403: not a tenant admin", "GET", one, "forbidden", 403, auth="alice_token"),
        problem_req("getAIRun 403: an auditor", "GET", one, "forbidden", 403, auth="auditor_a_token"),
        problem_req("getAIRun 401: no token", "GET", one, "invalid_token", 401),
        req("listAIRuns 200: an unknown workflow run", "GET", of, **a,
            tests="N.status(200);\ntest('an empty list', () => expect(N.json()).to.eql({ items: [] }));"),
        problem_req("listAIRuns 400: no workflow_id", "GET", runs, "validation_failed", 400, **a),
        problem_req("listAIRuns 400: not an id", "GET", runs + "?workflow_id=nope", "validation_failed", 400, **a),
        problem_req("listAIRuns 403: an auditor", "GET", of, "forbidden", 403, auth="auditor_a_token"),
        problem_req("listAIRuns 401: no token", "GET", of, "invalid_token", 401),
    ]
    for n, item in enumerate(items, 1):
        item["name"] = f"S39.{n} {item['name']}"
    return {
        "dir": "S39", "name": "S39 what an AI agent did",
        "desc": "Story S39, TICK-1357 (ADR-012-A3 P11): reading the AI runs of a workflow run. No workflow can have an AI step before S40, so there is no AI run on the stack: the folder checks who is refused and the empty answers. Levels, masks, the hash chain and the filter on `decisions` are asserted in CI (`internal/server/ai_runs_integration_test.go`).",
        "items": items,
    }


ACCEPTED, REJECTED, EXPIRED, UNPRICED, TAMPERED = 1, 2, 3, 4, 5

# Shared by the tests below. NEVER marks what nobody gets, S39-SALARY the text of a hidden field.
JS = """const id = (kind, n) => `${N.v('s39k_run')}-0039-4000-8000-0000000000${kind}${n}`;
const at = N.v('s39k_at'), later = (s, us = '') => new Date(Date.parse(at) + s * 1000).toISOString().slice(0, 19) + us + 'Z';
const shown = (n, hidden) => ({ id: id(1, n), workflow_id: id(2, n), step_id: 'think', agent: { key: 's39k_' + N.v('s39k_run'), version: 3 }, created_at: at, outcome_hidden: hidden });
const ended = (b) => { expect(Date.parse(b.closed_at)).to.be.above(Date.parse(at)); return b.closed_at; };
test('nothing that nobody gets', () => expect(N.text()).to.not.include('NEVER'));
"""
SECRET = "test('no text of the hidden field', () => expect(N.text()).to.not.match(/salary/i));\n"

# A run in full. cost: what a turn cost for its tokens, or null. text: whether the texts are still there.
FULL = """const full = (b, n, { exit = 'next', applied = true, cost = (i, o) => 2 * (i + o), text = true, verified = true } = {}) => {
  const costs = [cost(100, 10), cost(101, 10)]; // as stored: the changed turn has another tokens_in, not another cost
  const turn = (no, tin, said) => ({ turn_no: no, role: 'assistant', created_at: later(no, '.000005'), tokens_in: tin, tokens_out: 10, latency_ms: 1500,
    cost_micros: costs[no], reported: true, ...(text ? said : { messages: null, reply: null, finish: null, failure: null }) });
  const say = (role, text, id = null, calls = []) => ({ role, text, tool_call_id: id, tool_calls: calls });
  return {
    ...shown(n, false), status: 'succeeded', closed_at: ended(b), exit, applied, cost_micros: costs[0] === null ? null : costs[0] + costs[1], currency: 'EUR',
    autonomy: 'apply', model_version: 2, model: 'kit-model', installation_model: null, usage: { input_tokens: verified ? 201 : 202, output_tokens: 20 }, text_expired: !text,
    turns: [
      turn(0, 100, { messages: [say('system', 'Suggest a plan.'), say('user', 'Laptop broken. Salary: S39-SALARY')],
        reply: say('assistant', null, null, [{ id: 'c1', name: 'set_plan', arguments: { text: 'Replace the laptop' } }]), finish: 'tool_calls', failure: null }),
      turn(1, verified ? 101 : 102, { messages: [say('tool', '{"ok":true}', 'c1')], reply: say('assistant', 'I suggested a new laptop.'), finish: 'stop', failure: null }),
    ],
    actions: [{ call_no: 1, name: 'set_plan', title: 'Set the plan', status: applied ? 'applied' : 'void', policy: 'needs_approval', gate: 'person', created_at: later(2) }],
    suggestions: [{ id: id(3, n), call_no: 1, status: applied ? 'accepted' : 'rejected', expires_at: b.suggestions[0].expires_at, decided_at: b.suggestions[0].decided_at,
      decided_by: { id: bru.getVar('s39k_admin'), display_name: N.v('s39k_admin_name') } }],
    chain_head: b.chain_head, chain_verified: verified,
  };
};
"""

# What differs between any two runs: ids, times and the ticket's number.
SAME = """const same = JSON.stringify(N.json()).replace(/[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}/g, 'ID').replace(/\\d{4}-\\d\\d-\\d\\dT[\\d:.]+Z/g, 'TIME')
  .replace(/"number":"[^"]*"/g, '"number":"N"').replace(/S39 \\w+ (accepted|rejected)/g, 'TITLE');
"""


def s39_kit(req, token):
    api = "{{core_url}}/api/v1"
    admin, second, other, admin_b = "admin_a_token", "s39k_second_token", "s39k_other_token", "admin_b_token"
    an_id = lambda kind, n: f"{{{{s39k_run}}}}-0039-4000-8000-0000000000{kind}{n}"
    run = lambda n: f"{api}/ai/runs/{an_id(1, n)}"
    of = lambda n: f"{api}/ai/runs?workflow_id={an_id(2, n)}"
    page = lambda n: f"{api}/workflow-runs/{an_id(2, n)}"
    decisions = lambda what: f"{api}/records/s39k_ticket_{{{{s39k_run}}}}/{{{{s39k_{what}}}}}/decisions"
    items = []

    def add(text, url, auth, tests, desc=""):
        items.append(req(f"S39K.{len(items) + 1} {text}", "GET", url, auth=auth, tests=tests, desc=desc))

    def get(text, url, auth, tests, desc=""):
        add(text, url, auth, "N.status(200);\n" + JS + tests, desc)

    def sign_in(who, user, store):
        items.append(token(f"S39K.{len(items) + 1} Sign in as {who}", user + "_username", user + "_password", store))

    def is_full(n, options=""):
        return FULL + f"test('exactly this', () => expect(N.json()).to.eql(full(N.json(), {n}{options})));"

    sign_in("admin@tenant-a, from whom nothing is hidden", "admin_a", admin)
    sign_in("admin2@tenant-a, who can't read the salary", "admin2_a", second)
    sign_in("the administrator who can't open the tickets", "s39k_other", other)
    sign_in("admin@tenant-b", "admin_b", admin_b)
    add("The administrator's id", api + "/me", admin, "N.status(200);\nbru.setVar('s39k_admin', N.json().user_id);")

    # ------------------------------------------------------------- check 1
    get("Check 1: the run in full", run(ACCEPTED), admin, is_full(ACCEPTED) + """
test('the head of the chain is the stored one', () => expect(N.json().chain_head).to.eql(N.v('s39k_head')));
test('when it was decided, and until when it could be', () => { const s = N.json().suggestions[0];
  expect(Date.parse(s.decided_at)).to.be.above(Date.parse(at)); expect(Date.parse(s.expires_at)).to.be.above(Date.parse(s.decided_at)); });""",
        desc="The comparison is of every member, so one that is missing or added fails it.")
    get("Check 1: the workflow run's AI runs", of(ACCEPTED), admin, """test('one item, without turns', () => { const b = N.json();
  expect(b).to.eql({ items: [{ ...shown(1, false), status: 'succeeded', closed_at: ended(b.items[0]), exit: 'next', applied: true, cost_micros: 442, currency: 'EUR' }] }); });""")
    get("Check 1: the workflow run names the AI run at its AI step", page(ACCEPTED), admin, """test('at that step only', () => expect(N.json().steps.map(s => [s.key, s.exit, s.ai_run_id])).to.eql([['think', 'next', id(1, 1)], ['done', null, null]]));""")
    get("Check 1: a rejected run took the other path, and no action ran", run(REJECTED), admin, is_full(REJECTED, ", { exit: 'on_rejected', applied: false }"))
    get("Check 1: the ticket's decisions: a person's, the accepted one and the AI's own", decisions("accepted"), admin,
        "test('newest first', () => expect(N.json().items.map(i => [i.source, i.action])).to.eql([['ai', 'set_plan'], ['user', 'set_plan'], ['user', 'set_plan']]));")

    # ------------------------------------------------------------- check 2
    for n, what in ((ACCEPTED, "accepted"), (REJECTED, "rejected")):
        get(f"Check 2: the {what} run: only that the step was reached", run(n), second,
            SECRET + f"test('exactly this', () => expect(N.json()).to.eql(shown({n}, true)));")
    for what, url in (("run", run), ("list", of), ("workflow run", page), ("ticket's decisions", lambda n: decisions({ACCEPTED: "accepted", REJECTED: "rejected"}[n]))):
        for n, which in ((ACCEPTED, "accepted"), (REJECTED, "rejected")):
            tests = SECRET + SAME
            if what == "list":
                tests += f"test('exactly this', () => expect(N.json()).to.eql({{ items: [shown({n}, true)] }}));\n"
            if what == "workflow run":
                tests += f"""test('the AI step with its run, its way out hidden, and no later step', () => {{ const b = N.json();
  expect(b.steps.map(s => [s.key, s.exit, s.ai_run_id])).to.eql([['think', null, id(1, {n})]]); expect(b.further_steps_hidden).to.eql(true); }});\n"""
            if what == "ticket's decisions":
                tests += "test('only the entry that is not the AI\\'s, and no next page', () => { expect(N.json().items.map(i => i.source)).to.eql(['user']); expect(N.json()).to.not.have.property('next_cursor'); });\n"
            if n == ACCEPTED:
                tests += "bru.setVar('s39k_same', same);"
            else:
                tests += "test('the same as for the accepted run, but for ids and times', () => expect(same).to.eql(bru.getVar('s39k_same')));"
            get(f"Check 2: the {what}, {which}", url(n), second, tests)

    # ------------------------------------------------------------- checks 3 and 4
    get("Check 3: a run whose text expired: still verified, text absent", run(EXPIRED), admin, SECRET + is_full(EXPIRED, ", { text: false }"))
    get("Check 4: a model without a price: the cost is null", run(UNPRICED), admin, is_full(UNPRICED, ", { cost: () => null }"))
    get("Check 4: also in the list", of(UNPRICED), admin, "test('null, not 0', () => expect(N.json().items.map(i => i.cost_micros)).to.eql([null]));")

    # ------------------------------------------------------------- check 5
    unknown = an_id(9, 9)
    for who, tok in (("tenant B's administrator", admin_b), ("the administrator who can't open the ticket", other)):
        add(f"Check 5: {who}: a run that doesn't exist", f"{api}/ai/runs/{unknown}", tok, NO_404 + "\n" + ANSWER + "\nbru.setVar('s39k_answer', answer);",
            desc="404 and not 403: this person has the permission `ai.runs.read`.")
        add(f"Check 5: {who}: the run: the same answer", run(ACCEPTED), tok,
            NO_404 + "\n" + ANSWER + "\ntest('status, headers and body are the same', () => expect(answer).to.eql(bru.getVar('s39k_answer')));")
        get(f"Check 5: {who}: the list is empty", of(ACCEPTED), tok, "test('empty', () => expect(N.json()).to.eql({ items: [] }));")
        add(f"Check 5: {who}: the workflow run", page(ACCEPTED), tok, NO_404)
        add(f"Check 5: {who}: the ticket's decisions", decisions("accepted"), tok, NO_404)
    get("Check 5: a run with a changed turn: not verified", run(TAMPERED), admin, is_full(TAMPERED, ", { verified: false }"))

    return {
        "dir": "S39-kit", "name": "S39-kit the story's checks",
        "desc": "Story S39, TICK-1332 (ADR-012-A3 P11), kit TICK-1358: acceptance checks 1 to 5. Run it with `sh scripts/acceptance/s39.sh`: nothing can start an AI step before S40, so that script writes the AI runs into the database first and passes their ids. New names in every pass, so it can run again on the same stack.",
        "items": items,
    }
