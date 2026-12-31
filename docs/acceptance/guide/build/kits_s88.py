"""Bruno folder S88-kit: the acceptance checks of story S88 (TICK-1680), kit
TICK-1971 (ADR-024 D8, D9, ADR-024-E4). Imported by collection.py; the helpers
req and token come from there.

scripts/acceptance/s88.sh prepares the stack, runs this folder with
--env-var s88k_run=<run>, and then does what one request can't: checks 4 and 5's
timing, the account of a program, the screens and the database. It finds a run's
workflows (s88k_<name>_<run>) and tickets (title "S88 <run> <name>") by the run
id, so the names here and there must agree. Every workflow is published through
the API, and the engine runs, fails and retries every run.
"""

import kits_s89
import kits_s90

TYPE = "s88k_ticket_{{s88k_run}}"
MERGE = kits_s90.MERGE
LOAD_PRE = kits_s90.LOAD_PRE
NO_404 = kits_s90.NO_404
ANSWER = kits_s89.ANSWER
UNKNOWN = kits_s89.UNKNOWN
step = kits_s90.step

# A workflow starts at most once per ticket for one save and all that follows
# from it (ADR-001-A5), so two workflows can't start each other for ever. The
# limit is 8 changes deep: the ninth workflow of a chain is refused.
CHAIN = 9

DEFINITION = {
    "schema": {
        "$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object", "additionalProperties": False,
        "required": ["title"],
        "properties": {
            "title": {"type": "string", "minLength": 1},
            "state": {"type": "string", "enum": ["open", "closed"]},
            "flow": {"type": "string", "enum": ["none", "order", "budget", "wait", "chain"]},
            "salary": {"type": "string", "enum": ["low", "high"]},
            "cost_center": {"type": "string", "minLength": 1},
            "ordered": {"type": "string", "enum": ["yes"]},
            "outcome": {"type": "string"},
            "hop": {"type": "string"},
        },
        # The missing field of check 3: nothing can be ordered without a cost center.
        "dependentRequired": {"ordered": ["cost_center"]},
    },
    "fixed_columns": {"state": "state"},
    "states": {"initial": "open", "states": ["open", "closed"], "transitions": [{"from": "open", "to": "closed"}]},
}


def workflow(on, path, value, start, *steps):
    """Starts when a ticket of the kit's type is created or updated and has this value."""
    return {"format": "nava.workflow/v1",
            "trigger": {"on": "record." + on, "entity": TYPE, "when": {"field": {"path": path, "op": "eq", "value": value}}},
            "start": start, "steps": list(steps)}


def hop(n):
    on, path, value = ("created", "/flow", "chain") if n == 1 else ("updated", "/hop", str(n - 1))
    return workflow(on, path, value, "pass_on", step("pass_on", "update_record", set={"hop": str(n)}, next="done"), step("done", "end"))


WORKFLOWS = {
    # Checks 3 and 4: fails while the ticket has no cost center.
    "orders": workflow("created", "/flow", "order", "pause",
                       step("pause", "timer", duration="PT1S", next="place_order"),
                       step("place_order", "update_record", set={"ordered": "yes"}, next="done"),
                       step("done", "end", result="ordered")),
    # Checks 5 and 7: a branch on the salary before the change. The timer is the
    # time s88.sh has to hold the ticket before the change is tried.
    "budget": workflow("created", "/flow", "budget", "look",
                       step("look", "branch", cases=[{"field": "/salary", "op": "eq", "value": "high", "next": "cool_off"}], default="small"),
                       step("cool_off", "timer", duration="PT20S", next="set_budget"),
                       step("set_budget", "update_record", set={"outcome": "budget set"}, next="granted"),
                       step("granted", "end", result="granted"), step("small", "end", result="small")),
    # Checks 6 and 7: waits two days.
    "waits": workflow("created", "/flow", "wait", "hold",
                      step("hold", "wait_signal", name="record_changed", timeout="P2D", on_timeout="done", next="done"), step("done", "end")),
    # Check 6: each one's change starts the next one.
    **{f"hop{n}": hop(n) for n in range(1, CHAIN + 1)},
}


def s88_kit(req, token):
    api = "{{core_url}}/api/v1"
    flow = lambda name: f"{api}/workflow-definitions/s88k_{name}_{{{{s88k_run}}}}"
    recs = f"{api}/records/{TYPE}"
    admin, second, admin_b = "admin_a_token", "s88k_admin2_token", "admin_b_token"
    key = {"Idempotency-Key": "{{$guid}}"}
    n = iter(range(1, 200))
    name = lambda text: f"S88K.{next(n)} {text}"
    items = []

    def add(text, method, url, *, auth=admin, **kw):
        items.append(req(name(text), method, url, auth=auth, **kw))

    def sign_in(who, user, store, extra=""):
        items.append(token(name(f"Sign in as {who}"), user + "_username", user + "_password", store, extra=extra))

    def ticket(text, title, var, **data):
        add(text, "POST", recs, headers=key, body={"data": {"title": "S88 {{s88k_run}} " + title, **data}},
            tests=f"N.status(201);\nbru.setVar('{var}', N.json().id);")

    def one_run(text, var, state, store):
        path = f"/records/{TYPE}/{{{{{var}}}}}/runs"
        add(text, "GET", api + path, pre=LOAD_PRE + f"await K.until('GET', '{path}', ({{ items }}) => items.some(i => i.state === '{state}'));",
            tests=f"""N.status(200);
const items = N.json().items;
test('one run, {state}', () => expect(items.map(i => i.state)).to.eql(['{state}']));
bru.setVar('{store}', items[0].id);""")

    def run(text, var, tests, auth=admin, desc="", until=""):
        path = f"/workflow-runs/{{{{{var}}}}}"
        add(text, "GET", api + path, auth=auth, desc=desc, pre=LOAD_PRE + f"await K.until('GET', '{path}', b => {until});" if until else "",
            tests="N.status(200);\nconst b = N.json();\n" + tests)

    steps = lambda *want: f"test('its steps', () => expect(b.steps.map(s => [s.key, s.status])).to.eql({[list(w) for w in want]}));\n"
    retry = lambda var: f"{api}/workflow-runs/{{{{{var}}}}}:retry"
    CAN = "test('it can be retried', () => expect(b.retry).to.eql({ allowed: true, reason: null }));"

    # ------------------------------------------------------------- setup
    sign_in("admin@tenant-a", "admin_a", admin,
            "if (!N.v('s88k_run')) bru.setVar('s88k_run', Math.random().toString(16).slice(2, 10));")
    sign_in("the second administrator, admin2@tenant-a, who may not see the salary", "admin2_a", second)
    sign_in("admin@tenant-b", "admin_b", admin_b)
    add("Who the administrator is, and the group of tenant A's administrators", "GET", api + "/me",
        tests="""N.status(200);
const admins = N.json().group_paths.find(g => g.path.endsWith('/admins'));
test('in the group admins', () => expect(admins).to.be.an('object'));
bru.setVar('s88k_me', N.json().user_id);
bru.setVar('s88k_admins', admins.id);""")
    add("Setup: the ticket type", "POST", api + "/entity-types", headers=key,
        pre="// A number prefix is letters only.\nbru.setVar('s88k_prefix', 'Q' + String(bru.getVar('s88k_run') || bru.getEnvVar('s88k_run')).slice(0, 5).replace(/[0-9a-f]/g, c => 'ABCDEFGHIJKLMNOP'[parseInt(c, 16)]));",
        body={"key": TYPE, "name": "S88 ticket {{s88k_run}}", "number_prefix": "{{s88k_prefix}}", "definition": DEFINITION},
        tests="N.status(201);")
    add("Setup: the administrators read and write the tickets, one of them sees the salary", "PUT", f"{api}/entity-types/{TYPE}/access",
        headers={**key, "If-Match": 'W/"0"'},
        body={"rules": [{"id": "s88-admins", "ops": ["read", "write"], "who": {"groups": ["{{s88k_admins}}"]}}],
              "masks": [{"field": "salary", "read": {"users": ["{{s88k_me}}"]}, "write": {"users": ["{{s88k_me}}"]}}]},
        tests="N.status(200);")
    for flow_name, body in WORKFLOWS.items():
        add(f"Setup: publish the workflow {flow_name}", "POST", flow(flow_name) + "/versions", headers=key, body=body, tests="N.status(201);")

    # ------------------------------------------------------------- check 3
    ticket("Check 3: a ticket without a cost center", "no cost center", "s88k_order", flow="order")
    one_run("Check 3: its run fails", "s88k_order", "failed", "s88k_failed")
    run("Check 3: it failed at the change that needs the field, and can be retried", "s88k_failed",
        steps(("pause", "done"), ("place_order", "failed")) + """test('a value is not valid', () => expect(b.failure).to.eql({ code: 'validation', step: 'place_order', exact: true }));
test('no attempt before or after it', () => expect([b.retry_of, b.retried_by]).to.eql([null, null]));
""" + CAN)
    add("Check 3: fill in the cost center", "PATCH", f"{recs}/{{{{s88k_order}}}}", headers={**key, "Content-Type": MERGE, "If-Match": 'W/"1"'},
        body={"data": {"cost_center": "CC-1"}}, tests="N.status(200);")
    add("Check 3: retry the run", "POST", retry("s88k_failed"), headers={"Idempotency-Key": "s88-{{s88k_run}}-retry"},
        tests="""N.status(200);
const b = N.json();
test('a new run, which retries the first one', () => {
  expect(b.id).to.not.eql(N.v('s88k_failed'));
  expect(b.retry_of.id).to.eql(N.v('s88k_failed'));
  expect(b.started_by).to.eql('retry');
  expect(b.record.id).to.eql(N.v('s88k_order'));
});
bru.setVar('s88k_retried', b.id);""")
    run("Check 3: it began at the failed step and finished", "s88k_retried", until="b.state === 'finished'",
        tests=steps(("place_order", "done"), ("done", "done")) + "test('finished', () => expect([b.state, b.result.key, b.retry]).to.eql(['finished', 'ordered', null]));")
    add("Check 3: the ticket has the change", "GET", f"{recs}/{{{{s88k_order}}}}",
        tests="N.status(200);\ntest('version 3: created, corrected, ordered', () => expect([N.json().version, N.json().data.ordered]).to.eql([3, 'yes']));")
    add("Check 3: the ticket shows both runs, newest first", "GET", f"{recs}/{{{{s88k_order}}}}/runs",
        tests="""N.status(200);
test('both runs', () => expect(N.json().items.map(i => [i.id, i.state, i.retry_of])).to.eql([
  [N.v('s88k_retried'), 'finished', N.v('s88k_failed')], [N.v('s88k_failed'), 'failed', null]]));""")

    # ------------------------------------------------------------- check 4
    run("Check 4: the failed run names its retry", "s88k_failed",
        "test('already retried', () => expect([b.retry, b.retried_by.id]).to.eql([{ allowed: false, reason: 'already_retried' }, N.v('s88k_retried')]));")
    add("Check 4: retry it again: refused", "POST", retry("s88k_failed"), headers=key, tests="N.problem('already_retried', 409);")
    add("Check 4: the second administrator retries it: refused", "POST", retry("s88k_failed"), auth=second, headers=key, tests="N.problem('already_retried', 409);")
    add("Check 4: the first request sent again gets the first answer", "POST", retry("s88k_failed"), headers={"Idempotency-Key": "s88-{{s88k_run}}-retry"},
        desc="The same Idempotency-Key: a browser that lost the answer. No other run starts.",
        tests="N.status(200);\ntest('the same new run', () => expect(N.json().id).to.eql(N.v('s88k_retried')));")

    # ------------------------------------------------------------- check 6
    ticket(f"Check 6: a ticket that starts a chain of {CHAIN} workflows", "chain", "s88k_chain", flow="chain")
    path = f"/records/{TYPE}/{{{{s88k_chain}}}}/runs"
    add("Check 6: the limit ended the last one", "GET", api + path + "?limit=50",
        pre=LOAD_PRE + f"await K.until('GET', '{path}?limit=50', ({{ items }}) => items.length === {CHAIN} && items.every(i => ['finished', 'failed'].includes(i.state)));",
        tests=f"""N.status(200);
const items = N.json().items;
test('{CHAIN} runs, only the newest failed', () => expect(items.map(i => i.state)).to.eql(['failed', ...Array({CHAIN - 1}).fill('finished')]));
bru.setVar('s88k_loop', items[0].id);""")
    run("Check 6: it says why, and offers no retry", "s88k_loop",
        "test('a loop stop', () => expect([b.failure.code, b.retry]).to.eql(['loop_limit', { allowed: false, reason: 'loop_limit' }]));")
    add("Check 6: retry it: refused", "POST", retry("s88k_loop"), headers=key, tests="N.problem('not_retryable', 409);")
    ticket("Check 6: a ticket whose failed run others try to retry", "for others", "s88k_others", flow="order")
    one_run("Check 6: its run fails", "s88k_others", "failed", "s88k_others_run")
    add("Check 6, tenants: tenant B's administrator retries a run that doesn't exist", "POST", f"{api}/workflow-runs/{UNKNOWN}:retry", auth=admin_b, headers=key,
        tests=NO_404 + "\n" + ANSWER + "\nbru.setVar('s88k_answer', answer);")
    add("Check 6, tenants: and tenant A's failed run: the same answer", "POST", retry("s88k_others_run"), auth=admin_b, headers=key,
        tests=NO_404 + "\n" + ANSWER + "\ntest('status, headers and body are the same', () => expect(answer).to.eql(bru.getVar('s88k_answer')));")
    run("Check 6, tenants: nobody has retried it", "s88k_others_run", CAN + "\ntest('no retry', () => expect(b.retried_by).to.eql(null));")

    # ------------------------------------------------------------- check 7
    for title, var, data in (("waits", "s88k_waiting", {"flow": "wait"}), ("stopped", "s88k_stop", {"flow": "wait"})):
        ticket(f"Check 7: a ticket for the diagram: {title}", title, var, **data)
        one_run("Check 7: its run waits", var, "waiting", var + "_run")
    add("Check 7: stop the second one", "POST", f"{api}/workflow-runs/{{{{s88k_stop_run}}}}:stop", headers=key,
        tests="N.status(200);\nconst b = N.json();\n" + steps(("hold", "stopped")))
    ticket("Check 7: a ticket whose workflow branches on the salary", "hidden progress", "s88k_hidden", flow="budget", salary="high")
    one_run("Check 7: its run finishes", "s88k_hidden", "finished", "s88k_hidden_run")
    run("Check 7: who sees the salary gets every step", "s88k_hidden_run",
        steps(("look", "done"), ("cool_off", "done"), ("set_budget", "done"), ("granted", "done")) + "test('nothing hidden', () => expect(b.further_steps_hidden).to.eql(false));")
    run("Check 7: who doesn't gets none after the branch", "s88k_hidden_run", auth=second,
        tests=steps(("look", "done")) + """test('further steps are hidden', () => expect([b.further_steps_hidden, b.result]).to.eql([true, null]));
test('the answer names nothing behind the branch', () => ['cool_off', 'set_budget', 'granted', 'salary'].forEach(x => expect(N.text()).to.not.include(x)));""")

    return {
        "dir": "S88-kit", "name": "S88-kit the story's checks",
        "desc": "Story S88, TICK-1680 (ADR-024 D8, D9, ADR-024-E4), kit TICK-1971: acceptance checks 3, 4, 6 and 7 as requests. Run it with `sh scripts/acceptance/s88.sh`: that adds the users the realm lacks, runs this folder, and then does check 5, two retries at once, the account of a program and the screens. New names in every pass, so it can run again on the same stack.",
        "items": items,
    }
