"""Bruno folder for story S85 (TICK-1661), connectors (TICK-1667; ADR-023 D16,
D17). Imported by collection.py; the helpers req, token and problem_req come
from there. It leaves tenant A's connector off, so it can run again on the same
stack.
"""

import json


def s85(req, token, problem_req):
    listing = "{{core_url}}/api/v1/adapters"
    hook = listing + "/webhook.generic"

    def body(**changes):
        return json.dumps({"enabled": True, "adapter_version": 1, "config": {}, **changes})

    def head(match=None):
        return {"Idempotency-Key": "{{$guid}}", **({"If-Match": match} if match else {})}

    now, stale = 'W/"{{s85_version}}"', 'W/"99999"'
    pick = "N.status(200);\nconst hook = N.json().items.find((i) => i.key === 'webhook.generic');\n"
    keep = "bru.setVar('s85_version', String(N.json().version));\n"
    return {
        "dir": "S85", "name": "S85 connectors",
        "desc": "Story S85, TICK-1661 (ADR-023 D16, D17; TICK-1667): tenant A's admin lists the built-in connectors and switches the webhook connector on and off with `PUT /api/v1/adapters/{key}`. Tenant B's list does not change. Needs `tools/seed.sh`.",
        "items": [
            token("S85.1 Sign in as admin@tenant-a (tenant A's admins group)", "admin_a_username", "admin_a_password", "admin_a_token"),
            token("S85.2 Sign in as agent@tenant-a (Alice)", "alice_username", "alice_password", "alice_token"),
            req("S85.3 listAdapters 200", "GET", listing, auth="admin_a_token",
                desc="Every connector of this release with tenant A's settings. A connector that the tenant never changed has version 0 and is off.",
                tests=pick + """bru.setVar('s85_version', String(hook.version));
test('the webhook connector, off', () => {
  expect(hook.name).to.eql('Webhook');
  expect(hook.description).to.eql('Receives signed messages from another system.');
  expect(hook.port).to.eql('inbound.webhook');
  expect(hook.enabled).to.eql(false);
  expect(hook.versions.map((v) => v.version)).to.eql([1]);
});"""),
            problem_req("S85.4 listAdapters 403: not a tenant admin", "GET", listing, "forbidden", 403, auth="alice_token"),
            problem_req("S85.5 listAdapters 401: no token", "GET", listing, "invalid_token", 401),
            req("S85.6 putAdapter 200: switch it on", "PUT", hook, auth="admin_a_token", headers=head(now), body=body(),
                desc="`If-Match` is the version the list showed, `W/\"0\"` for the first change.",
                tests="N.status(200);\n" + keep + """test('on, with the new version in the ETag', () => {
  expect(N.json().enabled).to.eql(true);
  expect(res.getHeader('etag')).to.eql('W/"' + N.json().version + '"');
});"""),
            problem_req("S85.7 putAdapter 412: another version", "PUT", hook, "version_conflict", 412, auth="admin_a_token", headers=head(stale), body=body(enabled=False),
                        extra="test('the current ETag', () => expect(res.getHeader('etag')).to.eql('W/\"' + N.v('s85_version') + '\"'));"),
            problem_req("S85.8 putAdapter 428: no If-Match", "PUT", hook, "if_match_required", 428, auth="admin_a_token", headers=head(), body=body()),
            problem_req("S85.9 putAdapter 422: a version this release does not have", "PUT", hook, "adapter_version_unsupported", 422, auth="admin_a_token",
                        headers=head(now), body=body(adapter_version=2)),
            problem_req("S85.10 putAdapter 422: a setting the connector does not have", "PUT", hook, "adapter_config_invalid", 422, auth="admin_a_token",
                        headers=head(now), body=body(config={"color": "red"}),
                        extra="test('the pointer', () => expect(N.json().errors[0].pointer).to.eql('/config/color'));"),
            problem_req("S85.11 putAdapter 400: a name", "PUT", hook, "unknown_field", 400, auth="admin_a_token", headers=head(now), body=body(name="Mine"),
                        desc="The name and the description come from the release."),
            problem_req("S85.12 putAdapter 404: an unknown connector", "PUT", listing + "/webhook.nope", "not_found", 404, auth="admin_a_token", headers=head(now), body=body()),
            problem_req("S85.13 putAdapter 403: not a tenant admin", "PUT", hook, "forbidden", 403, auth="alice_token", headers=head(now), body=body()),
            problem_req("S85.14 putAdapter 401: no token", "PUT", hook, "invalid_token", 401, headers=head(now), body=body()),
            req("S85.15 listAdapters 200: the refusals changed nothing", "GET", listing, auth="admin_a_token",
                tests=pick + "test('still on, same version', () => { expect(hook.enabled).to.eql(true); expect(String(hook.version)).to.eql(N.v('s85_version')); });"),
            token("S85.16 Sign in as admin@tenant-b (tenant B's admins group)", "admin_b_username", "admin_b_password", "admin_b_token"),
            req("S85.17 listAdapters 200: tenant B's connector is off", "GET", listing, auth="admin_b_token",
                tests=pick + "test('off, never changed', () => { expect(hook.enabled).to.eql(false); expect(hook.version).to.eql(0); });"),
            req("S85.18 putAdapter 200: switch it off again", "PUT", hook, auth="admin_a_token", headers=head(now), body=body(enabled=False),
                tests="N.status(200);\n" + keep + "test('off', () => expect(N.json().enabled).to.eql(false));"),
        ],
    }
