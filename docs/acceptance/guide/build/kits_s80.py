"""Bruno folder for story S80 (TICK-1569, ADR-019-A3). Imported by
collection.py; the helpers req, token, problem_req and LOAD_PRE come from
there.

running() holds the requests of P19-15 (TICK-1646), running an action. They
are numbered from S80.31, after the publish requests of P19-13 (TICK-1645).
"""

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
    return {
        "dir": "S80", "name": "S80 actions of a record type",
        "desc": "Story S80, TICK-1569 (ADR-019-A3): running a named action on a record (TICK-1646). Needs `tools/seed.sh`. Can run again on the same stack.",
        "items": running(req, token, problem_req),
    }
