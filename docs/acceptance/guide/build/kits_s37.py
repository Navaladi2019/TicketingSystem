"""Bruno folder for story S37 (TICK-1330), AI models and settings (TICK-1350;
ADR-012 D7). Imported by collection.py; the helpers req, token and problem_req
come from there. It expects the stack's deploy/compose/ai/ai.yaml. A model can't
be deleted yet (TICK-1671), so the folder runs once per stack: a second run fails
at "the refusals wrote nothing". "Check n" is a check of docs/acceptance/S37/README.md.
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

    def installed(name="standard", role="triage"):
        return json.dumps({"role": role, "installation_model": name})

    def choice(**changes):
        return json.dumps({"opt_in": True, "residency": None, "turn_text_retention_days": 30, **changes})

    def head(match=None):
        return {"Idempotency-Key": "{{$guid}}", **({"If-Match": match} if match else {})}

    def pointer(p):
        return f"test('the pointer', () => expect(N.json().errors[0].pointer).to.eql('{p}'));"

    now, stale = 'W/"{{s37_settings}}"', 'W/"99999"'
    keep = "bru.setVar('s37_settings', String(N.json().version));\n"
    a = {"auth": "admin_a_token"}
    no_404 = "N.status(404);\ntest('not_found', () => expect(N.json().code).to.eql('not_found'));"
    # Names carry no number here: they are numbered below, in order.
    items = [
        token("Sign in as admin@tenant-a (tenant A's admins group)", "admin_a_username", "admin_a_password", "admin_a_token"),
        token("Sign in as agent@tenant-a (Alice)", "alice_username", "alice_password", "alice_token"),
        token("Sign in as admin@tenant-b (tenant B's admins group)", "admin_b_username", "admin_b_password", "admin_b_token"),
        req("getAIModelOptions 200", "GET", options, **a, desc="Check 6. What a model can be set to, from the stack's `deploy/compose/ai/ai.yaml`.",
            tests="""N.status(200);
test('the jobs, regions, currency and models, and nothing else', () => expect(N.json()).to.eql({
  roles: ['triage'], regions: ['eu-central', 'us-east'], currency: 'EUR', max_price_micros: 1000000000,
  installation_models: [{ name: 'standard', region: 'eu-central' }, { name: 'large', region: 'us-east' }],
}));
test('no address and no name of the provider', () => expect(N.text()).to.not.match(/fake|http|8089/));"""),
        problem_req("createAIModel 422: a private address", "POST", models, "ai_model_url_refused", 422, **a, headers=head(),
                    desc="Check 2.", body=body(base_url="https://10.0.0.5/v1"), extra=pointer("/base_url")),
        problem_req("createAIModel 422: the metadata address", "POST", models, "ai_model_url_refused", 422, **a, headers=head(),
                    desc="Check 2.", body=body(base_url="https://169.254.169.254/v1"), extra=pointer("/base_url")),
        problem_req("createAIModel 422: a name with a private address", "POST", models, "ai_model_url_refused", 422, **a, headers=head(),
                    desc="Check 2. `fake-model` is the installation's model server: nava-core can look the name up, and a customer still can't enter it. No port here: any port but 443 and 8443 is refused before the name is looked up.",
                    body=body(base_url="https://fake-model/v1"), extra=pointer("/base_url")),
        problem_req("createAIModel 422: the installation model's own address", "POST", models, "ai_model_url_refused", 422, **a, headers=head(),
                    desc="Check 2.", body=body(base_url="http://fake-model:8089/v1"), extra=pointer("/base_url")),
        problem_req("createAIModel 422: a key", "POST", models, "secret_store_not_available", 422, **a, headers=head(), body=body(credential="example"),
                    desc="Check 3. Keys come with TICK-1671."),
        problem_req("createAIModel 422: an unknown job", "POST", models, "unknown_ai_role", 422, **a, headers=head(), body=installed(role="other"),
                    desc="Check 6.", extra=pointer("/role")),
        problem_req("createAIModel 422: an unknown region", "POST", models, "unknown_region", 422, **a, headers=head(), body=body(region="not-a-region"),
                    desc="Check 6.", extra=pointer("/region")),
        problem_req("createAIModel 422: an unknown installation model", "POST", models, "unknown_installation_model", 422, **a, headers=head(),
                    body=installed("not-a-model"), extra=pointer("/installation_model")),
        problem_req("createAIModel 400: a member that does not exist", "POST", models, "unknown_field", 400, **a, headers=head(), body=body(tenant_id="x")),
        problem_req("createAIModel 403: not a tenant admin", "POST", models, "forbidden", 403, auth="alice_token", headers=head(), body=body()),
        problem_req("createAIModel 401: no token", "POST", models, "invalid_token", 401, headers=head(), body=body()),
        req("listAIModels 200: the refusals wrote nothing", "GET", models, **a, desc="Checks 2, 3 and 6. A 200 with a model here means that the folder ran before on this stack.",
            tests="N.status(200);\ntest('no model', () => expect(N.json().items).to.eql([]));"),
        req("createAIModel 201: the installation model", "POST", models, **a, headers=head(), body=installed(),
            desc="Check 1.",
            tests="""N.status(201);
bru.setVar('s37_model', N.json().id);
test('version 1, by the admin, in the configured region, with no address and no price', () => {
  const m = N.json();
  expect(m.version).to.eql(1);
  expect(m.state).to.eql('active');
  expect(m.installation_model).to.eql('standard');
  expect(m.region).to.eql('eu-central');
  expect([m.base_url, m.model, m.price_input_micros, m.price_output_micros]).to.eql([null, null, null, null]);
  expect(Object.keys(m.created_by).sort()).to.eql(['display_name', 'id']);
  expect(res.getHeader('etag')).to.eql('W/"1"');
});"""),
        problem_req("createAIModel 409: the job has a model", "POST", models, "ai_role_taken", 409, **a, headers=head(), body=body()),
        req("putAIModel 200: version 2, at tenant A's own provider", "PUT", model, **a, headers=head('W/"1"'),
            body=body(region="us-east", price_input_micros=250000, price_output_micros=0),
            desc="Check 1. No request is sent to the address.",
            tests="""N.status(200);
test('version 2, with the price and region sent', () => {
  const m = N.json();
  expect(m.version).to.eql(2);
  expect(m.installation_model).to.eql(null);
  expect([m.region, m.price_input_micros, m.price_output_micros]).to.eql(['us-east', 250000, 0]);
  expect(res.getHeader('etag')).to.eql('W/"2"');
});"""),
        req("getAIModel 200: version 1 is kept", "GET", model, **a, desc="Check 1.",
            tests="""N.status(200);
test('both versions, the newest first', () => {
  const m = N.json();
  expect(m.model).to.eql('example-model');
  expect(m.versions.map((v) => [v.version, v.state, v.installation_model, v.model])).to.eql([[2, 'active', null, 'example-model'], [1, 'superseded', 'standard', null]]);
});"""),
        problem_req("putAIModel 412: another version", "PUT", model, "version_conflict", 412, **a, headers=head('W/"1"'), body=installed(),
                    desc="Check 1.", extra="test('the current ETag', () => expect(res.getHeader('etag')).to.eql('W/\"2\"'));"),
        problem_req("putAIModel 428: no If-Match", "PUT", model, "if_match_required", 428, **a, headers=head(), body=body()),
        problem_req("putAIModel 422: the metadata address", "PUT", model, "ai_model_url_refused", 422, **a, headers=head('W/"2"'),
                    desc="Check 2.", body=body(base_url="https://169.254.169.254/latest"), extra=pointer("/base_url")),
        problem_req("putAIModel 422: an unknown job", "PUT", model, "unknown_ai_role", 422, **a, headers=head('W/"2"'), body=body(role="other"), extra=pointer("/role")),
        problem_req("putAIModel 400: a member that does not exist", "PUT", model, "unknown_field", 400, **a, headers=head('W/"2"'), body=body(version=3)),
        problem_req("putAIModel 403: not a tenant admin", "PUT", model, "forbidden", 403, auth="alice_token", headers=head('W/"2"'), body=body()),
        problem_req("putAIModel 401: no token", "PUT", model, "invalid_token", 401, headers=head('W/"2"'), body=body()),
        # The 404 has no instance (D-3-10), so N.problem does not fit.
        req("putAIModel 404: tenant A's model, as tenant B", "PUT", model, auth="admin_b_token", headers=head('W/"2"'), body=body(),
            desc="Check 5.", tests=no_404),
        req("getAIModel 404: tenant A's model, as tenant B", "GET", model, auth="admin_b_token", desc="Check 5.", tests=no_404),
        req("getAIModel 404: an unknown model", "GET", unknown, **a, tests=no_404),
        req("listAIModels 200: tenant B has none", "GET", models, auth="admin_b_token", desc="Check 5.",
            tests="N.status(200);\ntest('empty', () => expect(N.json().items).to.eql([]));"),
        req("createAIModel 201: tenant B's own model for the same job", "POST", models, auth="admin_b_token", headers=head(), body=installed("large"),
            desc="Checks 1 and 5.",
            tests="""N.status(201);
bru.setVar('s37_model_b', N.json().id);
test('version 1, in the configured region', () => expect([N.json().version, N.json().region]).to.eql([1, 'us-east']));"""),
        req("getAIModel 404: tenant B's model, as tenant A", "GET", models + "/{{s37_model_b}}", **a, desc="Check 5.", tests=no_404),
        req("listAIModels 200: tenant A still has its own, at version 2", "GET", models, **a, desc="Checks 2 and 5.",
            tests="N.status(200);\ntest('one model, version 2', () => expect(N.json().items.map((m) => [m.id, m.version])).to.eql([[N.v('s37_model'), 2]]));"),
        req("getAISettings 200", "GET", settings, **a, desc="Check 4.", tests="N.status(200);\n" + keep + "test('AI is off', () => expect(N.json().opt_in).to.eql(false));"),
        req("putAISettings 200: switch AI on, in one region", "PUT", settings, **a, headers=head(now), body=choice(residency="eu-central"), desc="Checks 4 and 6.",
            tests="N.status(200);\n" + keep + "test('on, with the new version in the ETag', () => { expect([N.json().opt_in, N.json().residency]).to.eql([true, 'eu-central']); expect(res.getHeader('etag')).to.eql('W/\"' + N.json().version + '\"'); });"),
        problem_req("putAISettings 422: an unknown region", "PUT", settings, "unknown_region", 422, **a, headers=head(now), body=choice(residency="not-a-region"),
                    desc="Check 6.", extra=pointer("/residency")),
        problem_req("putAISettings 400: a member is missing", "PUT", settings, "validation_failed", 400, **a, headers=head(now), body=json.dumps({"opt_in": True}),
                    extra=pointer("/residency")),
        problem_req("putAISettings 412: another version", "PUT", settings, "version_conflict", 412, **a, headers=head(stale), body=choice()),
        problem_req("putAISettings 428: no If-Match", "PUT", settings, "if_match_required", 428, **a, headers=head(), body=choice()),
        problem_req("putAISettings 403: not a tenant admin", "PUT", settings, "forbidden", 403, auth="alice_token", headers=head(now), body=choice()),
        problem_req("putAISettings 401: no token", "PUT", settings, "invalid_token", 401, headers=head(now), body=choice()),
        req("getAISettings 200: tenant B's are unchanged", "GET", settings, auth="admin_b_token", desc="Check 5.",
            tests="N.status(200);\ntest('off, with no region', () => expect([N.json().opt_in, N.json().residency]).to.eql([false, null]));"),
    ]
    for op, url in (("listAIModels", models), ("getAIModel", model), ("getAIModelOptions", options), ("getAISettings", settings)):
        items.append(problem_req(f"{op} 403: not a tenant admin", "GET", url, "forbidden", 403, auth="alice_token"))
        items.append(problem_req(f"{op} 401: no token", "GET", url, "invalid_token", 401))
    items.append(req("putAISettings 200: switch AI off again", "PUT", settings, **a, headers=head(now), body=choice(opt_in=False),
                     tests="N.status(200);\n" + keep + "test('off', () => expect(N.json().opt_in).to.eql(false));"))
    for n, item in enumerate(items, 1):
        item["name"] = f"S37.{n} {item['name']}"
    return {
        "dir": "S37", "name": "S37 AI models and settings",
        "desc": "Story S37, TICK-1330 (ADR-012 D7; TICK-1350, TICK-1351): the admins of tenants A and B set the model for the triage job, tenant A's admin changes it and switches AI on and off, and neither sees the other's. No request goes to a model. Needs `tools/seed.sh` and tenant B's admin (`node docs/acceptance/S18/tools/kit.mjs admin-b`, then a group sync); `scripts/acceptance/s37.sh` does both and runs the folder. Runs once per stack: a model can't be deleted yet. To run it again, delete the volumes (`docs/acceptance/S37/README.md`).",
        "items": items,
    }
