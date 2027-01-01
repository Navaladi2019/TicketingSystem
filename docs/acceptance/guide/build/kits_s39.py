"""Bruno folder for story S39 (TICK-1332), the AI run view (TICK-1357;
ADR-012-A3 P11). Imported by collection.py; the helpers req, token and
problem_req come from there. No workflow can have an AI step before S40, so the
stack has no AI run: the folder asserts who is refused and the empty answers.
What a run shows is asserted in CI (internal/server/ai_runs_integration_test.go).
"""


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
