"""Bruno folder for story S37 (TICK-1330), AI models and settings (TICK-1350;
ADR-012 D7). Imported by collection.py; the helpers req, token and problem_req
come from there. A model can't be deleted yet (TICK-1671), so the folder runs
once per stack: a second run gets 409 at S37.6. It needs no installation models.
"""

import json


def s37(req, token, problem_req):
    models = "{{core_url}}/api/v1/ai/models"
    model = models + "/{{s37_model}}"
    options = "{{core_url}}/api/v1/ai/model-options"
    settings = "{{core_url}}/api/v1/ai/settings"
    unknown = models + "/00000000-0000-4000-8000-000000000037"

    def body(**changes):
        m = {"role": "triage", "base_url": "https://203.0.113.10/v1", "model": "example-model", **changes}
        return json.dumps({k: v for k, v in m.items() if v is not None})

    def choice(**changes):
        return json.dumps({"opt_in": True, "residency": None, "turn_text_retention_days": 30, **changes})

    def head(match=None):
        return {"Idempotency-Key": "{{$guid}}", **({"If-Match": match} if match else {})}

    def pointer(p):
        return f"test('the pointer', () => expect(N.json().errors[0].pointer).to.eql('{p}'));"

    now, stale = 'W/"{{s37_settings}}"', 'W/"99999"'
    keep = "bru.setVar('s37_settings', String(N.json().version));\n"
    a = {"auth": "admin_a_token"}
    items = [
        token("S37.1 Sign in as admin@tenant-a (tenant A's admins group)", "admin_a_username", "admin_a_password", "admin_a_token"),
        token("S37.2 Sign in as agent@tenant-a (Alice)", "alice_username", "alice_password", "alice_token"),
        token("S37.3 Sign in as admin@tenant-b (tenant B's admins group)", "admin_b_username", "admin_b_password", "admin_b_token"),
        req("S37.4 getAIModelOptions 200", "GET", options, **a, desc="What a model can be set to. The regions and the installation's models come from `NAVA_AI_CONFIG_FILE`.",
            tests="""N.status(200);
test('the jobs, and only names and regions of the models', () => {
  const o = N.json();
  expect(o.roles).to.eql(['triage']);
  expect(o.max_price_micros).to.eql(1000000000);
  expect(o.regions).to.be.an('array');
  o.installation_models.forEach((m) => expect(Object.keys(m).sort()).to.eql(['name', 'region']));
});"""),
        problem_req("S37.5 createAIModel 422: a private address", "POST", models, "ai_model_url_refused", 422, **a, headers=head(),
                    body=body(base_url="https://10.0.0.5/v1"), extra=pointer("/base_url")),
        req("S37.6 createAIModel 201", "POST", models, **a, headers=head(), body=body(),
            desc="A model at a provider of tenant A's own. No request is sent to it.",
            tests="""N.status(201);
bru.setVar('s37_model', N.json().id);
test('version 1, by the admin, with no region and no price', () => {
  const m = N.json();
  expect(m.version).to.eql(1);
  expect(m.state).to.eql('active');
  expect(m.region).to.eql(null);
  expect(m.price_input_micros).to.eql(null);
  expect(Object.keys(m.created_by).sort()).to.eql(['display_name', 'id']);
  expect(res.getHeader('etag')).to.eql('W/"1"');
});"""),
        problem_req("S37.7 createAIModel 409: the job has a model", "POST", models, "ai_role_taken", 409, **a, headers=head(), body=body()),
        problem_req("S37.8 createAIModel 400: a member that does not exist", "POST", models, "unknown_field", 400, **a, headers=head(), body=body(tenant_id="x")),
        problem_req("S37.9 createAIModel 422: a key", "POST", models, "secret_store_not_available", 422, **a, headers=head(), body=body(credential="example"),
                    desc="Keys come with TICK-1671."),
        problem_req("S37.10 createAIModel 403: not a tenant admin", "POST", models, "forbidden", 403, auth="alice_token", headers=head(), body=body()),
        problem_req("S37.11 createAIModel 401: no token", "POST", models, "invalid_token", 401, headers=head(), body=body()),
        req("S37.12 putAIModel 200: version 2", "PUT", model, **a, headers=head('W/"1"'), body=body(model="example-model-2"),
            tests="N.status(200);\ntest('version 2', () => { expect(N.json().version).to.eql(2); expect(res.getHeader('etag')).to.eql('W/\"2\"'); });"),
        req("S37.13 getAIModel 200: version 1 is kept", "GET", model, **a,
            tests="""N.status(200);
test('both versions, the newest first', () => {
  const m = N.json();
  expect(m.model).to.eql('example-model-2');
  expect(m.versions.map((v) => [v.version, v.state, v.model])).to.eql([[2, 'active', 'example-model-2'], [1, 'superseded', 'example-model']]);
});"""),
        problem_req("S37.14 putAIModel 412: another version", "PUT", model, "version_conflict", 412, **a, headers=head('W/"1"'), body=body(),
                    extra="test('the current ETag', () => expect(res.getHeader('etag')).to.eql('W/\"2\"'));"),
        problem_req("S37.15 putAIModel 428: no If-Match", "PUT", model, "if_match_required", 428, **a, headers=head(), body=body()),
        problem_req("S37.16 putAIModel 422: the metadata address", "PUT", model, "ai_model_url_refused", 422, **a, headers=head('W/"2"'),
                    body=body(base_url="https://169.254.169.254/latest"), extra=pointer("/base_url")),
        problem_req("S37.17 putAIModel 422: an unknown job", "PUT", model, "unknown_ai_role", 422, **a, headers=head('W/"2"'), body=body(role="other"), extra=pointer("/role")),
        problem_req("S37.18 putAIModel 400: a member that does not exist", "PUT", model, "unknown_field", 400, **a, headers=head('W/"2"'), body=body(version=3)),
        problem_req("S37.19 putAIModel 403: not a tenant admin", "PUT", model, "forbidden", 403, auth="alice_token", headers=head('W/"2"'), body=body()),
        problem_req("S37.20 putAIModel 401: no token", "PUT", model, "invalid_token", 401, headers=head('W/"2"'), body=body()),
        # The 404 has no instance (D-3-10), so N.problem does not fit.
        req("S37.21 putAIModel 404: tenant A's model, as tenant B", "PUT", model, auth="admin_b_token", headers=head('W/"2"'), body=body(),
            tests="N.status(404);\ntest('not_found', () => expect(N.json().code).to.eql('not_found'));"),
        req("S37.22 getAIModel 404: tenant A's model, as tenant B", "GET", model, auth="admin_b_token",
            tests="N.status(404);\ntest('not_found', () => expect(N.json().code).to.eql('not_found'));"),
        req("S37.23 getAIModel 404: an unknown model", "GET", unknown, **a,
            tests="N.status(404);\ntest('not_found', () => expect(N.json().code).to.eql('not_found'));"),
        req("S37.24 listAIModels 200: the refusals changed nothing", "GET", models, **a,
            tests="N.status(200);\ntest('one model, version 2', () => expect(N.json().items.map((m) => [m.id, m.version])).to.eql([[N.v('s37_model'), 2]]));"),
        req("S37.25 listAIModels 200: tenant B has none", "GET", models, auth="admin_b_token",
            tests="N.status(200);\ntest('empty', () => expect(N.json().items).to.eql([]));"),
        req("S37.26 getAISettings 200", "GET", settings, **a, tests="N.status(200);\n" + keep + "test('AI is off', () => expect(N.json().opt_in).to.eql(false));"),
        req("S37.27 putAISettings 200: switch AI on", "PUT", settings, **a, headers=head(now), body=choice(),
            tests="N.status(200);\n" + keep + "test('on, with the new version in the ETag', () => { expect(N.json().opt_in).to.eql(true); expect(res.getHeader('etag')).to.eql('W/\"' + N.json().version + '\"'); });"),
        problem_req("S37.28 putAISettings 422: an unknown region", "PUT", settings, "unknown_region", 422, **a, headers=head(now), body=choice(residency="not-a-region"),
                    extra=pointer("/residency")),
        problem_req("S37.29 putAISettings 400: a member is missing", "PUT", settings, "validation_failed", 400, **a, headers=head(now), body=json.dumps({"opt_in": True}),
                    extra=pointer("/residency")),
        problem_req("S37.30 putAISettings 412: another version", "PUT", settings, "version_conflict", 412, **a, headers=head(stale), body=choice()),
        problem_req("S37.31 putAISettings 428: no If-Match", "PUT", settings, "if_match_required", 428, **a, headers=head(), body=choice()),
        problem_req("S37.32 putAISettings 403: not a tenant admin", "PUT", settings, "forbidden", 403, auth="alice_token", headers=head(now), body=choice()),
        problem_req("S37.33 putAISettings 401: no token", "PUT", settings, "invalid_token", 401, headers=head(now), body=choice()),
    ]
    n = 34
    for op, url in (("listAIModels", models), ("getAIModel", model), ("getAIModelOptions", options), ("getAISettings", settings)):
        items.append(problem_req(f"S37.{n} {op} 403: not a tenant admin", "GET", url, "forbidden", 403, auth="alice_token"))
        items.append(problem_req(f"S37.{n + 1} {op} 401: no token", "GET", url, "invalid_token", 401))
        n += 2
    items.append(req(f"S37.{n} putAISettings 200: switch AI off again", "PUT", settings, **a, headers=head(now), body=choice(opt_in=False),
                     tests="N.status(200);\n" + keep + "test('off', () => expect(N.json().opt_in).to.eql(false));"))
    return {
        "dir": "S37", "name": "S37 AI models and settings",
        "desc": "Story S37, TICK-1330 (ADR-012 D7; TICK-1350): tenant A's admin sets the model for the triage job, changes it, and switches AI on and off. Tenant B sees none of it. No request goes to a model. Needs `tools/seed.sh`. Runs once per stack: a model can't be deleted yet.",
        "items": items,
    }
