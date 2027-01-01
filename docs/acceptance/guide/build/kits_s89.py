"""Bruno folder S89-kit: the acceptance checks of story S89 (TICK-1677), kit
TICK-1959 (ADR-024 D7, D8, D11). Imported by collection.py; the helpers req and
token come from there. The folder S89 (collection.py) is the API suite: every
route with every status.

scripts/acceptance/s89.sh prepares the stack, runs this folder with
--env-var s89k_run=<run>, then reads the database and does check 6. It finds a
run's workflows (s89k_<name>_<run>) and tickets (title "S89 <run> <name>") by
the run id, so the names here and there must agree. Every workflow is published
through the API, check 6's too.
"""

import kits_s90

TYPE = "s89k_ticket_{{s89k_run}}"
MERGE = kits_s90.MERGE
LOAD_PRE = kits_s90.LOAD_PRE
NO_404 = kits_s90.NO_404
UNKNOWN = "00000000-0000-4000-8000-000000000000"
step = kits_s90.step

DEFINITION = {
    "schema": {
        "$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object", "additionalProperties": False,
        "required": ["title"],
        "properties": {
            "title": {"type": "string", "minLength": 1},
            "state": {"type": "string", "enum": ["open", "pending", "closed"]},
            "flow": {"type": "string", "enum": ["none", "approve", "refuse", "hold", "wait", "salary", "pause"]},
            "salary": {"type": "string", "enum": ["low", "high"]},
            "outcome": {"type": "string"},
            "requester": {"type": "string", "format": "uuid"},
        },
    },
    "fixed_columns": {"state": "state", "requester": "requester_id"},
    # No way from open straight to closed: the change that fails in checks 1 and 2.
    "states": {"initial": "open", "states": ["open", "pending", "closed"],
               "transitions": [{"from": "open", "to": "pending"}, {"from": "pending", "to": "closed"}]},
}


def workflow(on, path, value, start, *steps):
    """Starts when a ticket of the kit's type is created or updated and has this value."""
    return {"format": "nava.workflow/v1",
            "trigger": {"on": "record." + on, "entity": TYPE, "when": {"field": {"path": path, "op": "eq", "value": value}}},
            "start": start, "steps": list(steps)}


WENT_ON = step("write", "update_record", set={"outcome": "went on"}, next="done")

WORKFLOWS = {
    # Checks 1 and 2. Three workflows of one ticket: it is created with the first flow, then saved
    # with the second and the third, so the order of the runs is known.
    "approves": workflow("created", "/flow", "approve", "ask",
                         step("ask", "condition", field="/state", op="eq", value="open", then="approved", **{"else": "denied"}),
                         step("approved", "end", result="approved"), step("denied", "end", result="denied")),
    "fails": workflow("updated", "/flow", "refuse", "pause",
                      step("pause", "timer", duration="PT1S", next="close"),
                      step("close", "update_record", set={"state": "closed"}, next="done"), step("done", "end")),
    "runs": workflow("updated", "/flow", "hold", "hold",
                     step("hold", "timer", duration="P2D", next="done"), step("done", "end")),
    # Checks 3, 5 and 6: waits two days, or until somebody saves the ticket.
    "waits": workflow("created", "/flow", "wait", "hold",
                      step("hold", "wait_signal", name="record_changed", timeout="P2D", on_timeout="done", next="write"),
                      WENT_ON, step("done", "end")),
    # Check 4: one branches on the salary, one starts only when it is high.
    "branches": workflow("created", "/flow", "salary", "look",
                         step("look", "branch", cases=[{"field": "/salary", "op": "eq", "value": "high", "next": "review"}], default="plain"),
                         step("review", "timer", duration="PT1S", next="board"),
                         step("board", "end", result="board_review"), step("plain", "end", result="no_review")),
    "highpay": workflow("created", "/salary", "high", "done", step("done", "end", result="informed")),
    # Check 6: its wait is over soon after the kit has ended the run in Temporal.
    "pauses": workflow("created", "/flow", "pause", "pause",
                       step("pause", "timer", duration="PT45S", next="write"), WENT_ON, step("done", "end")),
}

# An answer in full: status, every header and the bytes. Left out is only what differs between any two
# answers: the time, the request's own id (also where the body repeats it) and the rate limit's count.
ANSWER = """const id = N.header('X-Request-Id');
const headers = Object.entries(res.getHeaders()).filter(([k]) => !/^(date|x-request-id|(x-)?ratelimit.*|traceparent|traceresponse)$/i.test(k)).sort();
const answer = JSON.stringify([res.getStatus(), headers, id ? N.text().split(id).join('<request id>') : N.text()]);"""


def s89_kit(req, token):
    api = "{{core_url}}/api/v1"
    flow = lambda name: f"{api}/workflow-definitions/s89k_{name}_{{{{s89k_run}}}}"
    recs = f"{api}/records/{TYPE}"
    admin, second, alice, hanna, admin_b = "admin_a_token", "s89k_admin2_token", "alice_token", "s89k_hanna_token", "admin_b_token"
    key = {"Idempotency-Key": "{{$guid}}"}
    n = iter(range(1, 200))
    name = lambda text: f"S89K.{next(n)} {text}"
    is_flow = lambda f: f"i.workflow.key === 's89k_{f}_' + N.v('s89k_run')"
    items = []

    def add(text, method, url, *, auth=admin, **kw):
        items.append(req(name(text), method, url, auth=auth, **kw))

    def sign_in(who, user, store, extra=""):
        items.append(token(name(f"Sign in as {who}"), user + "_username", user + "_password", store, extra=extra))

    def ticket(text, title, var, auth=admin, **data):
        add(text, "POST", recs, auth=auth, headers=key, body={"data": {"title": "S89 {{s89k_run}} " + title, **data}},
            tests=f"N.status(201);\nbru.setVar('{var}', N.json().id);")

    def save(text, var, version, **data):
        add(text, "PATCH", f"{recs}/{{{{{var}}}}}", headers={**key, "Content-Type": MERGE, "If-Match": f'W/"{version}"'},
            body={"data": data}, tests=f"N.status(200);\ntest('version {version + 1}', () => expect(N.json().version).to.eql({version + 1}));")

    def runs(text, var, until="", tests="", auth=admin, desc=""):
        """The ticket's runs; until: first repeat the request as the administrator until this holds of the items, 90 s at most."""
        path = f"/records/{TYPE}/{{{{{var}}}}}/runs"
        add(text, "GET", api + path, auth=auth, desc=desc,
            pre=LOAD_PRE + f"await K.until('GET', '{path}', ({{ items }}) => {until});" if until else "",
            tests="N.status(200);\nconst items = N.json().items;\n" + tests)

    def one_run(text, var, flow_name, state, store):
        runs(text, var, until=f"items.some(i => {is_flow(flow_name)} && i.state === '{state}')",
             tests=f"""test('one run, {state}', () => expect(items.map(i => [i.workflow.key, i.state])).to.eql([['s89k_{flow_name}_' + N.v('s89k_run'), '{state}']]));
bru.setVar('{store}', items[0].id);""")

    def run(text, var, tests, auth=admin, desc=""):
        add(text, "GET", f"{api}/workflow-runs/{{{{{var}}}}}", auth=auth, desc=desc, tests="N.status(200);\nconst b = N.json();\n" + tests)

    steps = lambda *want: f"test('its steps', () => expect(b.steps.map(s => [s.key, s.status])).to.eql({[list(w) for w in want]}));"
    stop = lambda var: f"{api}/workflow-runs/{{{{{var}}}}}:stop"

    # ------------------------------------------------------------- setup
    sign_in("admin@tenant-a", "admin_a", admin,
            "if (!N.v('s89k_run')) bru.setVar('s89k_run', Math.random().toString(16).slice(2, 10));")
    sign_in("the second administrator, admin2@tenant-a, who may not see the salary", "admin2_a", second)
    sign_in("agent@tenant-a (Alice), of the service desk", "alice", alice)
    sign_in("hr@tenant-a (Hanna), who raises a ticket and has no staff role on it", "hr_a", hanna)
    sign_in("admin@tenant-b", "admin_b", admin_b)
    for who, tok, var in (("administrator", admin, "s89k_me"), ("second administrator", second, "s89k_me2"),
                          ("service desk member", alice, "s89k_alice"), ("tenant B administrator", admin_b, "s89k_me_b")):
        add(f"The id of the {who}", "GET", api + "/me", auth=tok, tests=f"N.status(200);\nbru.setVar('{var}', N.json().user_id);")
    staff = [{"id": "s89-staff", "ops": ["read", "write"], "who": {"users": ["{{s89k_me}}", "{{s89k_me2}}", "{{s89k_alice}}"]}},
             {"id": "s89-requester", "ops": ["read", "write"], "who": {"requester": True}}]
    salary = [{"field": "salary", "read": {"users": ["{{s89k_me}}", "{{s89k_alice}}"]}, "write": {"users": ["{{s89k_me}}"]}}]
    for tenant, tok, rules, masks in (
            ("A", admin, staff, salary),
            ("B", admin_b, [{"id": "s89-admin", "ops": ["read", "write"], "who": {"users": ["{{s89k_me_b}}"]}}], [])):
        add(f"Setup, tenant {tenant}: the ticket type", "POST", api + "/entity-types", auth=tok, headers=key,
            pre="// A number prefix is letters only.\nbru.setVar('s89k_prefix', 'R' + String(bru.getVar('s89k_run') || bru.getEnvVar('s89k_run')).slice(0, 5).replace(/[0-9a-f]/g, c => 'ABCDEFGHIJKLMNOP'[parseInt(c, 16)]));",
            body={"key": TYPE, "name": "S89 ticket {{s89k_run}}", "number_prefix": "{{s89k_prefix}}", "definition": DEFINITION},
            tests="N.status(201);")
        add(f"Setup, tenant {tenant}: who reads and writes the tickets" + (", and who sees the salary" if masks else ""),
            "PUT", f"{api}/entity-types/{TYPE}/access", auth=tok, headers={**key, "If-Match": 'W/"0"'},
            body={"rules": rules, "masks": masks}, tests="N.status(200);")
    # Labels come with a draft, not with POST /versions.
    add("Setup: a draft of the approval, with a name and a label for its result", "PUT", flow("approves") + "/draft",
        headers={**key, "If-None-Match": "*"},
        body={"body": WORKFLOWS["approves"], "base_version": 0, "name": "Approval", "result_labels": {"approved": "Approved"}},
        tests="N.status(200);\nbru.setVar('s89k_etag', N.header('ETag'));")
    add("Setup: publish it", "POST", flow("approves") + "/draft:publish", headers={**key, "If-Match": "{{s89k_etag}}"}, body={}, tests="N.status(201);")
    for flow_name, body in WORKFLOWS.items():
        if flow_name != "approves":
            add(f"Setup: publish the workflow {flow_name}", "POST", flow(flow_name) + "/versions", headers=key, body=body, tests="N.status(201);")

    # ------------------------------------------------------------- check 1
    ticket("Check 1: a ticket, which starts the approval", "three runs", "s89k_three", flow="approve")
    one_run("Check 1: the approval has finished", "s89k_three", "approves", "finished", "s89k_approved_run")
    save("Check 1: a save starts the workflow that fails", "s89k_three", 1, flow="refuse")
    save("Check 1: a save starts the one that goes on running", "s89k_three", 2, flow="hold")
    settled = f"items.some(i => {is_flow('fails')} && i.state === 'failed') && items.some(i => {is_flow('runs')} && i.state === 'waiting')"
    # Every member of a listed run but its id; a start time that is one reads "a time", so that the rest compares exactly.
    listed = "items.map(({ id, ...i }) => ({ ...i, started_at: Number.isNaN(Date.parse(i.started_at)) ? i.started_at : 'a time' }))"
    three = """const key = (f) => `s89k_${f}_${N.v('s89k_run')}`;
test('three runs, newest first, with Finished: Approved last', () => expect(%(listed)s).to.eql([
  { workflow: { key: key('runs'), name: null }, state: 'waiting', result: null, can_open: %(open)s, retry_of: null, started_at: %(started)s },
  { workflow: { key: key('fails'), name: null }, state: 'failed', result: null, can_open: %(open)s, retry_of: null, started_at: %(started)s },
  { workflow: { key: key('approves'), name: 'Approval' }, state: 'finished', result: { key: 'approved', label: 'Approved' }, can_open: %(open)s, retry_of: null, started_at: %(started)s },
]));"""
    runs("Check 1: the administrator's list of the three runs", "s89k_three", until=settled,
         tests=three % {"listed": listed, "open": "true", "started": "'a time'"} + "\nbru.setVar('s89k_failed_run', items[1].id);")
    runs("Check 1: Alice's list: the same, and nothing more", "s89k_three", auth=alice, tests=three % {"listed": listed, "open": "false", "started": "null"},
         desc="The comparison is of every member, so a step, a time or a reason in the answer fails it.")

    # ------------------------------------------------------------- check 2
    run("Check 2: the failed run: its steps, their times, the failed step and its reason", "s89k_failed_run",
        steps(("pause", "done"), ("close", "failed")) + """
test('failed at close, for a refused change', () => {
  expect(b.state).to.eql('failed');
  expect(b.failure).to.eql({ code: 'illegal_transition', step: 'close', exact: true });
  expect(b.steps[0].exit).to.eql('next');
});
test('the times rise from the start to the end', () => {
  const t = [b.started_at, ...b.steps.map(s => s.at), b.ended_at].map(x => Date.parse(x));
  t.forEach((x, i) => { expect(x).to.be.a('number').and.not.NaN; if (i) expect(x).to.be.at.least(t[i - 1]); });
});
test('nothing is missing or hidden, and it can no longer be stopped', () => {
  expect([b.earlier_steps_missing, b.further_steps_hidden, b.can_stop]).to.eql([false, false, false]);
  expect(b.started_by).to.eql('record.updated');
  expect(b.record.id).to.eql(bru.getVar('s89k_three'));
});""")

    # ------------------------------------------------------------- check 3
    ticket("Check 3: a ticket whose run waits two days", "stopped", "s89k_stopped", flow="wait")
    ticket("Check 3: a second one, whose run nobody stops", "not stopped", "s89k_control", flow="wait")
    one_run("Check 3: the first run waits", "s89k_stopped", "waits", "waiting", "s89k_stopped_run")
    one_run("Check 3: the second run waits", "s89k_control", "waits", "waiting", "s89k_control_run")
    run("Check 3: the run's page: it waits two days", "s89k_stopped_run", steps(("hold", "current")) + """
test('until two days after it began to wait', () => {
  const wait = Date.parse(b.steps[0].waiting_until) - Date.parse(b.steps[0].at);
  expect(Math.abs(wait - 2 * 86400e3)).to.be.below(5 * 60e3);
  expect(b.can_stop).to.eql(true);
});""")
    add("Check 3: stop the run", "POST", stop("s89k_stopped_run"), headers=key,
        tests="N.status(200);\nconst b = N.json();\n" + steps(("hold", "stopped")) + """
test('stopped', () => { expect(b.state).to.eql('stopped'); expect(b.can_stop).to.eql(false); expect(b.ended_at).to.be.a('string'); });""")
    save("Check 3: change its ticket, which is what the workflow waited for", "s89k_stopped", 1, state="pending")
    save("Check 3: change the other ticket in the same way", "s89k_control", 1, state="pending")
    add("Check 3: the run that nobody stopped went on and wrote", "GET", f"{recs}/{{{{s89k_control}}}}",
        pre=LOAD_PRE + f"await K.until('GET', '/records/{TYPE}/{{{{s89k_control}}}}', b => b.data.outcome);",
        tests="N.status(200);\ntest('version 3, written by the workflow', () => { expect(N.json().version).to.eql(3); expect(N.json().data.outcome).to.eql('went on'); });")
    add("Check 3: the stopped one wrote nothing", "GET", f"{recs}/{{{{s89k_stopped}}}}",
        desc="Ten seconds after the other run has written. `scripts/acceptance/s89.sh` compares the version again at the end.",
        pre="await bru.sleep(10000);",
        tests="N.status(200);\ntest('version 2, as the change left it', () => { expect(N.json().version).to.eql(2); expect(N.json().data).to.not.have.property('outcome'); });")
    add("Check 3: stop it again: it had already ended", "POST", stop("s89k_stopped_run"), headers=key, tests="N.problem('run_closed', 409);")

    # ------------------------------------------------------------- check 4
    ticket("Check 4: a ticket with a high salary", "pay", "s89k_salary", flow="salary", salary="high")
    both = ("branches", "highpay")
    runs("Check 4: the administrator who sees the salary: two runs", "s89k_salary",
         until=" && ".join(f"items.some(i => {is_flow(f)} && i.state === 'finished')" for f in both),
         tests="""const find = (f) => items.find(i => i.workflow.key === `s89k_${f}_${N.v('s89k_run')}`);
test('both workflows, each with its result', () => {
  expect(items).to.have.length(2);
  expect(find('branches').result).to.eql({ key: 'board_review', label: null });
  expect(find('highpay').result).to.eql({ key: 'informed', label: null });
});
bru.setVar('s89k_branches_run', find('branches').id);
bru.setVar('s89k_highpay_run', find('highpay').id);""")
    run("Check 4: that administrator sees every step", "s89k_branches_run",
        steps(("look", "done"), ("review", "done"), ("board", "done")) + """
test('the way it took, and the result', () => {
  expect(b.steps[0].exit).to.eql('case');
  expect(b.result.key).to.eql('board_review');
  expect(b.further_steps_hidden).to.eql(false);
});""")
    runs("Check 4: the second administrator, who may not: one run, without a result", "s89k_salary", auth=second,
         tests="""test('the workflow that starts on a high salary is not there', () => expect(""" + listed + """).to.eql([
  { workflow: { key: 's89k_branches_' + N.v('s89k_run'), name: null }, state: 'finished', result: null, can_open: true, retry_of: null, started_at: 'a time' },
]));
test('no next page', () => expect(N.json()).to.not.have.property('next_cursor'));""")
    run("Check 4: that person sees no step after the branch", "s89k_branches_run",
        steps(("look", "done")) + """
test('no way out, no result, no end time', () => {
  expect([b.steps[0].exit, b.steps[0].exit_label, b.result, b.ended_at, b.failure]).to.eql([null, null, null, null, null]);
  expect(b.further_steps_hidden).to.eql(true);
});
test('the answer names nothing behind the branch', () => ['review', 'board', 'plain', 'salary'].forEach(x => expect(N.text()).to.not.include(x)));""", auth=second)
    add("Check 4: the other run doesn't exist for that person: 404", "GET", f"{api}/workflow-runs/{{{{s89k_highpay_run}}}}", auth=second, tests=NO_404)

    # ------------------------------------------------------------- check 5
    ticket("Check 5: Hanna raises a ticket", "requester", "s89k_raised", auth=hanna, flow="wait")
    one_run("Check 5: the administrator sees its run", "s89k_raised", "waits", "waiting", "s89k_raised_run")
    add("Check 5: Hanna reads her ticket", "GET", f"{recs}/{{{{s89k_raised}}}}", auth=hanna, tests="N.status(200);")
    add("Check 5: Hanna asks for its runs: refused", "GET", f"{recs}/{{{{s89k_raised}}}}/runs", auth=hanna, tests="N.problem('forbidden', 403);")
    add("Check 5: Hanna opens the run: not found", "GET", f"{api}/workflow-runs/{{{{s89k_raised_run}}}}", auth=hanna, tests=NO_404)
    add("Check 5: Hanna stops the run: refused", "POST", stop("s89k_raised_run"), auth=hanna, headers=key, tests="N.problem('forbidden', 403);")
    for what, method, url, headers in (
            ("lists the runs of", "GET", lambda ticket, run: f"{recs}/{ticket}/runs", None),
            ("opens", "GET", lambda ticket, run: f"{api}/workflow-runs/{run}", None),
            ("stops", "POST", lambda ticket, run: f"{api}/workflow-runs/{run}:stop", key)):
        thing = "ticket" if "runs" in what else "run"
        add(f"Check 5: tenant B's administrator {what} a {thing} that doesn't exist", method, url(UNKNOWN, UNKNOWN), auth=admin_b, headers=headers,
            tests=NO_404 + "\n" + ANSWER + "\nbru.setVar('s89k_answer', answer);")
        add(f"Check 5: tenant B's administrator {what} tenant A's {thing}: the same answer", method,
            url("{{s89k_raised}}", "{{s89k_raised_run}}"), auth=admin_b, headers=headers,
            tests=NO_404 + "\n" + ANSWER + "\ntest('status, headers and body are the same', () => expect(answer).to.eql(bru.getVar('s89k_answer')));")
    run("Check 5: the run still waits", "s89k_raised_run", steps(("hold", "current")) + "\ntest('waiting', () => expect(b.state).to.eql('waiting'));")

    return {
        "dir": "S89-kit", "name": "S89-kit the story's checks",
        "desc": "Story S89, TICK-1677 (ADR-024), kit TICK-1959: acceptance checks 1 to 5, one section each. Run it with `sh scripts/acceptance/s89.sh`: that adds the users the realm lacks, runs this folder, reads from the database what no request shows, and does check 6, which ends a run in Temporal. New names in every pass, so it can run again on the same stack.",
        "items": items,
    }
