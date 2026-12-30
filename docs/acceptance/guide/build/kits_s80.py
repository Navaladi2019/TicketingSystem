"""Bruno folder for story S80 (TICK-1569, ADR-019-A3): a tenant admin reads a
record type's actions, tries a publish and publishes (P19-13, TICK-1645), and
running() runs actions on a record (P19-15, TICK-1646) and lists them (TICK-1647). Imported by
collection.py; the helpers req, token, problem_req, LOAD_PRE and S50_404 come from there.

It publishes on the seeded type incident, from whatever version it has, so it
can run again on the same stack.
"""

ACTIONS = "{{core_url}}/api/v1/entity-types/incident/actions"
UNKNOWN = "{{core_url}}/api/v1/entity-types/s80_nothing/actions"


def document(title, field="short_description"):
    """One action that sets a field from its one input."""
    return {
        "format": "nava.actions/v1",
        "actions": {"s80_rename": {
            "title": title,
            "params": {"type": "object", "additionalProperties": False, "required": ["text"],
                       "properties": {"text": {"type": "string", "minLength": 1, "maxLength": 160}}},
            "edits": [{"set": {"field": field, "param": "text"}}],
        }},
    }


TYPES = "{{core_url}}/api/v1/entity-types"
RECORDS = "{{core_url}}/api/v1/records/{{s80_type}}"
RUN = RECORDS + "/{{s80_record}}/actions/"
DECISIONS = RECORDS + "/{{s80_record}}/decisions"


def running(req, token, problem_req, not_found):
    """Runs actions on a type of its own, new in each pass, so that its access
    rules hide a field from Alice and touch no other folder. Needs the two
    sign-ins of S80.1 and S80.2."""
    admin = {"users": ["{{s80_admin}}"]}
    schema = {"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object", "additionalProperties": False,
              "required": ["short_description", "state"],
              "properties": {"short_description": {"type": "string", "maxLength": 160}, "internal_note": {"type": "string"},
                             "state": {"type": "string", "enum": ["new", "closed"], "default": "new"}}}
    none = {"type": "object", "additionalProperties": False, "properties": {}}
    actions = {"format": "nava.actions/v1", "actions": {
        **document("Rename")["actions"],
        "s80_close": {"params": none, "criteria": {"field": {"path": "/short_description", "op": "eq", "value": "ready"}},
                      "edits": [{"set": {"field": "state", "value": "closed"}}]},
        "s80_note": {"params": none, "edits": [{"set": {"field": "internal_note", "value": "seen"}}]},
        "s80_remark": {**document("Remark", "internal_note")["actions"]["s80_rename"]},
    }}
    key = lambda k: {"Idempotency-Key": "s80-{{s80_run}}-" + k}
    at = lambda version: {"If-Match": f'W/"{version}"'}
    rename = lambda text: {"inputs": {"text": text}}
    ran = """N.status(200);
test('what ran, and no record', () => expect(N.json()).to.eql({ record_id: bru.getVar('s80_record'), action: 's80_rename', document_version: 1, version: 2 }));
test('the new ETag', () => expect(res.getHeader('etag')).to.eql('W/"2"'));"""
    return [
        req("S80.22 Alice's id", "GET", "{{core_url}}/api/v1/me", auth="alice_token", tests="N.status(200);\nbru.setVar('s80_alice', N.json().user_id);"),
        req("S80.23 The admin's id", "GET", "{{core_url}}/api/v1/me", auth="admin_a_token", tests="N.status(200);\nbru.setVar('s80_admin', N.json().user_id);"),
        req("S80.24 Setup: a type to run actions on", "POST", TYPES, auth="admin_a_token", headers=key("type"),
            body={"key": "{{s80_type}}", "name": "Acceptance actions type", "number_prefix": "{{s80_prefix}}", "definition": {
                "schema": schema, "fixed_columns": {"state": "state"},
                "states": {"initial": "new", "states": ["new", "closed"], "transitions": [{"from": "new", "to": "closed"}]}}},
            pre="""
// One type key and prefix per pass, so the folder can run again.
bru.setVar('s80_type', `s80_${bru.getVar('s80_run')}`);
bru.setVar('s80_prefix', Array.from({ length: 6 }, () => String.fromCharCode(65 + Math.floor(Math.random() * 26))).join(''));
""", tests="N.status(201);"),
        req("S80.25 Setup: Alice reads and writes it, but not internal_note", "PUT", TYPES + "/{{s80_type}}/access", auth="admin_a_token",
            headers={**key("access"), **at(0)},
            body={"rules": [{"id": "s80-users", "ops": ["read", "write"], "who": {"users": ["{{s80_admin}}", "{{s80_alice}}"]}}],
                  "masks": [{"field": "internal_note", "read": admin, "write": admin}]}, tests="N.status(200);"),
        req("S80.26 Setup: its actions", "PUT", TYPES + "/{{s80_type}}/actions", auth="admin_a_token", headers={**key("actions"), **at(0)},
            body=actions, tests="N.status(200);\ntest('version 1', () => expect(N.json().version).to.eql(1));"),
        req("S80.27 Setup: Alice creates the record", "POST", RECORDS, auth="alice_token", headers=key("record"),
            body={"data": {"short_description": "printer"}}, tests="N.status(201);\nbru.setVar('s80_record', N.json().id);"),
        req("S80.28 runRecordAction 200: Alice renames it", "POST", RUN + "s80_rename", auth="alice_token",
            headers={**key("rename"), **at(1)}, body=rename("scanner"),
            desc="One save. The answer never holds the record, which the caller may no longer be allowed to read.", tests=ran),
        req("S80.29 runRecordAction 200: the same request again", "POST", RUN + "s80_rename", auth="alice_token",
            headers={**key("rename"), **at(1)}, body=rename("scanner"),
            desc="A replay: the stored answer, though `If-Match` is stale by now. Nothing runs again.", tests=ran),
        problem_req("S80.30 runRecordAction 409: the key with other inputs", "POST", RUN + "s80_rename", "idempotency_key_reuse", 409,
                    auth="alice_token", headers={**key("rename"), **at(1)}, body=rename("another")),
        problem_req("S80.31 runRecordAction 412: based on an old version", "POST", RUN + "s80_rename", "version_conflict", 412,
                    auth="alice_token", headers={**key("stale"), **at(1)}, body=rename("late"),
                    extra="test('the current ETag', () => expect(res.getHeader('etag')).to.eql('W/\"2\"'));"),
        problem_req("S80.32 runRecordAction 428: no If-Match", "POST", RUN + "s80_rename", "if_match_required", 428,
                    auth="alice_token", headers=key("nomatch"), body=rename("x")),
        problem_req("S80.33 runRecordAction 422: a missing and an unknown input", "POST", RUN + "s80_rename", "action_inputs_invalid", 422,
                    auth="alice_token", headers={**key("inputs"), **at(2)}, body={"inputs": {"colour": "red"}},
                    desc="Every problem at once, as a place and a rule, never the value.",
                    extra="test('both', () => expect(N.json().errors).to.eql([{ pointer: '/inputs/colour', rule: 'unknown_input' }, { pointer: '/inputs/text', rule: 'required' }]));"),
        problem_req("S80.34 runRecordAction 422: the conditions aren't met", "POST", RUN + "s80_close", "action_criteria_failed", 422,
                    auth="alice_token", headers={**key("criteria"), **at(2)},
                    desc="No body means no inputs. The answer doesn't say which condition failed, or why.",
                    extra="test('no reason', () => { expect(N.json().detail).to.eql(\"This action's conditions aren't met.\"); expect(N.json()).to.not.have.property('errors'); });"),
        problem_req("S80.35 runRecordAction 403: an action that writes a field Alice can't", "POST", RUN + "s80_note", "forbidden", 403,
                    auth="alice_token", headers={**key("note"), **at(2)}),
        not_found("S80.36 runRecordAction 404: no such action", "POST", RUN + "s80_nothing",
                  auth="alice_token", headers={**key("noaction"), **at(2)}, desc="The same answer as for a type without actions."),
        not_found("S80.37 runRecordAction 404: no such record", "POST", RECORDS + "/00000000-0000-7000-8000-000000000000/actions/s80_rename",
                  auth="alice_token", headers={**key("norecord"), **at(2)}, body=rename("x")),
        problem_req("S80.38 runRecordAction 400: a member other than inputs", "POST", RUN + "s80_rename", "unknown_field", 400,
                    auth="alice_token", headers={**key("member"), **at(2)}, body={"inputs": {"text": "x"}, "origin_id": "x"},
                    desc="Nobody can send the cascade a run belongs to, or anything else but `inputs`."),
        problem_req("S80.39 runRecordAction 400: no Idempotency-Key", "POST", RUN + "s80_rename", "validation_failed", 400,
                    auth="alice_token", headers=at(2), body=rename("x")),
        problem_req("S80.40 runRecordAction 401: no token", "POST", RUN + "s80_rename", "invalid_token", 401,
                    headers={**key("anon"), **at(2)}, body=rename("x")),
        req("S80.41 One run changed the record, the refusals nothing", "GET", RECORDS + "/{{s80_record}}", auth="alice_token",
            tests="""N.status(200);
test('version 2, renamed', () => expect([N.json().version, N.json().data.short_description]).to.eql([2, 'scanner']));"""),
        req("S80.42 Setup: the admin sets the note Alice can't read", "POST", RUN + "s80_remark", auth="admin_a_token",
            headers={**key("remark"), **at(2)}, body=rename("call the supplier"), tests="N.status(200);"),
        req("S80.43 listRecordDecisions 200: Alice sees her input, not the admin's", "GET", DECISIONS, auth="alice_token",
            desc="Newest first. An input that sets a field the reader can't see is named and marked `hidden`, without its value.",
            tests="""N.status(200);
const [note, name] = N.json().items;
test('both runs, newest first', () => expect(N.json().items.map((d) => d.action)).to.eql(['s80_remark', 's80_rename']));
test('the hidden input', () => expect(note.inputs).to.eql([{ name: 'text', hidden: true }]));
test('her own input', () => expect(name.inputs).to.eql([{ name: 'text', value: 'scanner' }]));
test('the value is nowhere', () => expect(JSON.stringify(N.json())).to.not.contain('supplier'));"""),
        req("S80.44 listRecordDecisions 200: the admin sees both", "GET", DECISIONS + "?limit=1", auth="admin_a_token",
            tests="""N.status(200);
test('the note', () => expect(N.json().items[0].inputs).to.eql([{ name: 'text', value: 'call the supplier' }]));
test('a next page', () => expect(N.json().next_cursor).to.be.a('string'));"""),
        problem_req("S80.45 listRecordDecisions 400: a forged cursor", "GET", DECISIONS + "?cursor=nonsense", "invalid_cursor", 400, auth="alice_token"),
        not_found("S80.46 listRecordDecisions 404: no such record", "GET", RECORDS + "/00000000-0000-7000-8000-000000000000/decisions",
                  auth="alice_token"),
        problem_req("S80.47 listRecordDecisions 401: no token", "GET", DECISIONS, "invalid_token", 401),
    ]


def s80(req, token, problem_req, load_pre, no_instance):
    # These 404s leave `instance` out, so one for a thing the caller may not
    # see reads the same as one for a thing that isn't there. N.status is what
    # the guide's coverage table counts.
    not_found = lambda *a, **k: req(*a, tests="N.status(404);\n" + no_instance, **k)
    key = {"Idempotency-Key": "s80-{{s80_run}}"}
    match = {"If-Match": "{{s80_etag}}"}
    fresh = {"Idempotency-Key": "{{$guid}}"}
    doc = document("Rename")
    items = [
        token("S80.1 Sign in as admin@tenant-a (tenant A's admins group)", "admin_a_username", "admin_a_password", "admin_a_token",
              extra="bru.setVar('s80_run', Math.random().toString(16).slice(2, 10));"),
        token("S80.2 Sign in as agent@tenant-a (Alice)", "alice_username", "alice_password", "alice_token"),
        req("S80.3 putEntityTypeActions 200: a trial run", "PUT", ACTIONS + "?dry_run=true", auth="admin_a_token",
            headers={**key, **match}, body=doc,
            pre=load_pre + """
const g = await N.send({ url: N.url('""" + ACTIONS + """'), method: 'GET', headers: { Authorization: 'Bearer ' + bru.getVar('admin_a_token') } });
bru.setVar('s80_etag', g.status === 200 ? g.headers.etag : 'W/"0"');
req.setHeader('If-Match', bru.getVar('s80_etag'));""",
            desc="Every check runs and nothing is written. `version` is the number a publish would get, and there is no `ETag`.",
            tests="""N.status(200);
const b = N.json();
test('the next version', () => expect('W/"' + (b.version - 1) + '"').to.eql(bru.getVar('s80_etag')));
test('no workflow uses an action yet', () => expect(b.report).to.eql({ workflows: [], total: 0 }));
test('no ETag', () => expect(res.getHeader('etag')).to.eql(undefined));
bru.setVar('s80_version', String(b.version));"""),
        req("S80.4 putEntityTypeActions 200: publish with the trial's key", "PUT", ACTIONS, auth="admin_a_token",
            headers={**key, **match}, body=doc,
            desc="The trial run stored no idempotency record, so its key works. The answer is the trial's, now with an `ETag`.",
            tests="""N.status(200);
test('the version the trial run gave', () => expect(String(N.json().version)).to.eql(bru.getVar('s80_version')));
test('its ETag', () => expect(res.getHeader('etag')).to.eql('W/"' + bru.getVar('s80_version') + '"'));"""),
        req("S80.5 putEntityTypeActions 200: the same request again", "PUT", ACTIONS, auth="admin_a_token",
            headers={**key, **match}, body=doc,
            desc="A replay: the stored answer, though `If-Match` is stale by now. No second version.",
            tests="""N.status(200);
test('the same version', () => expect(String(N.json().version)).to.eql(bru.getVar('s80_version')));"""),
        problem_req("S80.6 putEntityTypeActions 409: the key with another document", "PUT", ACTIONS, "idempotency_key_reuse", 409,
                    auth="admin_a_token", headers={**key, **match}, body=document("Rename it")),
        req("S80.7 getEntityTypeActions 200", "GET", ACTIONS, auth="admin_a_token",
            desc="The newest version, with the `ETag` the next publish needs.",
            tests="""N.status(200);
const b = N.json();
test('the published version', () => expect(String(b.version)).to.eql(bru.getVar('s80_version')));
test('the published document', () => expect(b.document.actions.s80_rename.title).to.eql('Rename'));
test('its publisher', () => expect(b.published_by).to.be.a('string'));
bru.setVar('s80_etag', res.getHeader('etag'));"""),
        req("S80.8 getEntityTypeActionsVersion 200", "GET", ACTIONS + "/versions/{{s80_version}}", auth="admin_a_token",
            tests="""N.status(200);
test('that version', () => expect(String(N.json().version)).to.eql(bru.getVar('s80_version')));"""),
        problem_req("S80.9 putEntityTypeActions 412: based on an old version", "PUT", ACTIONS, "version_conflict", 412,
                    auth="admin_a_token", headers={**fresh, "If-Match": 'W/"0"'}, body=doc,
                    desc="Two administrators edit the same type: the second gets the current version in `ETag`.",
                    extra="test('the current ETag', () => expect(res.getHeader('etag')).to.eql(bru.getVar('s80_etag')));"),
        problem_req("S80.10 putEntityTypeActions 428: no If-Match", "PUT", ACTIONS, "if_match_required", 428,
                    auth="admin_a_token", headers=fresh, body=doc),
        problem_req("S80.11 putEntityTypeActions 422: a field the type lacks", "PUT", ACTIONS, "invalid_actions", 422,
                    auth="admin_a_token", headers={**fresh, **match}, body=document("Rename", "s80_nothing"),
                    extra="test('the place and the rule', () => expect(N.json().errors).to.eql([{ pointer: '/actions/s80_rename/edits/0/set/field', rule: 'unknown_field' }]));"),
        problem_req("S80.12 putEntityTypeActions 400: no Idempotency-Key", "PUT", ACTIONS + "?dry_run=true", "validation_failed", 400,
                    auth="admin_a_token", headers=match, body=doc, desc="A trial run needs the key too, though none is stored."),
        not_found("S80.13 putEntityTypeActions 404: unknown type", "PUT", UNKNOWN,
                  auth="admin_a_token", headers={**fresh, "If-Match": 'W/"0"'}, body=doc),
        not_found("S80.14 getEntityTypeActions 404: unknown type", "GET", UNKNOWN, auth="admin_a_token"),
        not_found("S80.15 getEntityTypeActionsVersion 404: no such version", "GET", ACTIONS + "/versions/0", auth="admin_a_token"),
        problem_req("S80.16 putEntityTypeActions 403: not a tenant admin", "PUT", ACTIONS, "forbidden", 403,
                    auth="alice_token", headers={**fresh, **match}, body=doc),
        problem_req("S80.17 getEntityTypeActions 403: not a tenant admin", "GET", ACTIONS, "forbidden", 403, auth="alice_token"),
        problem_req("S80.18 getEntityTypeActionsVersion 403: not a tenant admin", "GET", ACTIONS + "/versions/1", "forbidden", 403, auth="alice_token"),
        problem_req("S80.19 putEntityTypeActions 401: no token", "PUT", ACTIONS, "invalid_token", 401, headers={**fresh, **match}, body=doc),
        problem_req("S80.20 getEntityTypeActions 401: no token", "GET", ACTIONS, "invalid_token", 401),
        problem_req("S80.21 getEntityTypeActionsVersion 401: no token", "GET", ACTIONS + "/versions/1", "invalid_token", 401),
    ]
    return {
        "dir": "S80", "name": "S80 actions of a record type",
        "desc": "Story S80, TICK-1569 (ADR-019-A3): a tenant admin tries, publishes and reads the actions of `incident` (TICK-1645), people run actions on a record (TICK-1646), and list what ran (TICK-1647). Needs `tools/seed.sh`. Can run again on the same stack: each run publishes one more version, and makes a new type for the runs.",
        "items": items + running(req, token, problem_req, not_found),
    }
