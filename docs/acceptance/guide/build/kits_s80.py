"""Bruno folder for story S80 (TICK-1569, ADR-019-A3): a tenant admin reads a
record type's actions, tries a publish and publishes (P19-13, TICK-1645), and
running() runs actions on a record (P19-15, TICK-1646). Imported by
collection.py; the helpers req, token, problem_req and LOAD_PRE come from there.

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


INCIDENTS = "{{core_url}}/api/v1/records/incident"
RUN = INCIDENTS + "/{{s80_record}}/actions/s80_nothing"


def running(req, token, problem_req):
    fresh = {"Idempotency-Key": "{{$guid}}"}
    match = {"If-Match": 'W/"1"'}
    none = {"inputs": {}}
    return [
        token("S80.31 Sign in as agent@tenant-a (Alice)", "alice_username", "alice_password", "alice_token"),
        req("S80.32 Alice creates the incident to run on", "POST", INCIDENTS, auth="alice_token", headers=fresh,
            body={"data": {"short_description": "S80 run an action"}},
            tests="""N.status(201);
bru.setVar('s80_record', N.json().id);"""),
        problem_req("S80.33 runRecordAction 404: no such action", "POST", RUN, "not_found", 404,
                    auth="alice_token", headers={**fresh, **match}, body=none,
                    desc="The same answer whether the type has no actions or lacks this one."),
        problem_req("S80.34 runRecordAction 404: no such record", "POST", INCIDENTS + "/00000000-0000-7000-8000-000000000000/actions/s80_nothing",
                    "not_found", 404, auth="alice_token", headers={**fresh, **match}, body=none),
        problem_req("S80.35 runRecordAction 400: a member other than inputs", "POST", RUN, "unknown_field", 400,
                    auth="alice_token", headers={**fresh, **match}, body={"inputs": {}, "origin_id": "x"},
                    desc="Nobody can send the cascade a run belongs to, or anything else but `inputs`."),
        problem_req("S80.36 runRecordAction 400: no Idempotency-Key", "POST", RUN, "validation_failed", 400,
                    auth="alice_token", headers=match, body=none),
        problem_req("S80.37 runRecordAction 401: no token", "POST", RUN, "invalid_token", 401, headers={**fresh, **match}, body=none),
        req("S80.38 The refusals changed nothing", "GET", INCIDENTS + "/{{s80_record}}", auth="alice_token",
            tests="""N.status(200);
test('still version 1', () => expect(N.json().version).to.eql(1));"""),
    ]


def s80(req, token, problem_req, load_pre):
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
        problem_req("S80.13 putEntityTypeActions 404: unknown type", "PUT", UNKNOWN, "not_found", 404,
                    auth="admin_a_token", headers={**fresh, "If-Match": 'W/"0"'}, body=doc),
        problem_req("S80.14 getEntityTypeActions 404: unknown type", "GET", UNKNOWN, "not_found", 404, auth="admin_a_token"),
        problem_req("S80.15 getEntityTypeActionsVersion 404: no such version", "GET", ACTIONS + "/versions/0", "not_found", 404, auth="admin_a_token"),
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
        "desc": "Story S80, TICK-1569 (ADR-019-A3): a tenant admin tries, publishes and reads the actions of `incident` (TICK-1645), and people run actions on a record (TICK-1646). Needs `tools/seed.sh`. Can run again on the same stack: each run publishes one more version.",
        "items": items + running(req, token, problem_req),
    }
