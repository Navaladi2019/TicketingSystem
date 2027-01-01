"""Bruno folder S72: the API suite of story S72's operations on a guest's code
(TICK-1726, ADR-017-E1 E1-5, ADR-017-E4 E4-4). Imported by collection.py; the
helpers req, token and problem_req come from there.

The kit has no outside user: nava-portal makes a guest, and its cookie works on
a portal address only. So this folder asserts what staff meet. Codes that work
are asserted in CI (internal/server/external_guest_codes_integration_test.go).
"""

from kits_s12 import NO404  # a record 404 leaves `instance` out on purpose

UNKNOWN = "00000000-0000-4000-8000-000000000000"


def s72(req, token, problem_req):
    records = "{{core_url}}/api/v1/records/incident"
    ticket = records + "/{{s72_ticket}}/guest-code"
    claim = "{{core_url}}/api/v1/guest-tickets:claim"
    key = {"Idempotency-Key": "{{$guid}}"}
    body = '{"code":"0123456789AB"}'
    staff = "alice_token"
    items = [
        token("S72.1 Sign in as agent@tenant-a (Alice)", "alice_username", "alice_password", staff),
        req("S72.2 Create a ticket of Alice's: 201", "POST", records, auth=staff, headers=key,
            body='{"data":{"short_description":"S72: not a guest\'s"}}',
            tests="N.status(201);\nbru.setVar('s72_ticket', N.json().id);"),
    ]
    n = 3
    for op, suffix in (("reissueGuestCode", ""), ("revokeGuestCode", "/revoke")):
        for what, url, code, status, kw in (
                ("no token", ticket + suffix, "invalid_token", 401, {"headers": key}),
                ("no Idempotency-Key", ticket + suffix, "validation_failed", 400, {"auth": staff}),
                ("an unknown ticket", f"{records}/{UNKNOWN}/guest-code{suffix}", "not_found", 404, {"auth": staff, "headers": key}),
                ("the ticket is not a guest's", ticket + suffix, "not_a_guest_ticket", 409, {"auth": staff, "headers": key})):
            label = f"S72.{n} {op} {status}: {what}"
            items.append(req(label, "POST", url, tests=NO404, **kw) if status == 404 else problem_req(label, "POST", url, code, status, **kw))
            n += 1
    for what, code, status, kw in (
            ("no token", "invalid_token", 401, {"headers": key, "body": body}),
            ("staff cannot claim", "forbidden", 403, {"auth": staff, "headers": key, "body": body}),
            ("no code", "validation_failed", 400, {"auth": staff, "headers": key, "body": "{}"}),
            ("the code twice", "record_invalid", 422, {"auth": staff, "headers": key, "body": '{"code":"A","code":"B"}'})):
        items.append(problem_req(f"S72.{n} claimGuestTicket {status}: {what}", "POST", claim, code, status, **kw))
        n += 1
    return {
        "dir": "S72", "name": "S72 a guest's code: replace, cancel, claim",
        "desc": "Story S72, TICK-1507 (ADR-017 D12, ADR-017-E1 E1-5, ADR-017-E4 E4-4; API TICK-1726). Needs `tools/seed.sh`. "
                "What staff meet: every refusal of the two operations on a ticket and of a claim. The kit has no outside user, so a code that "
                "is replaced, cancelled or claimed is asserted in CI (`internal/server/external_guest_codes_integration_test.go`). "
                "It leaves one ticket, so it can run again.",
        "items": items,
    }
