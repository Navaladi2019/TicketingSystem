"""Story S12 acceptance criteria (TICK-338), kit TICK-907 (PLAN-003 P3-54).

The folder "S12 comments" is collection.py's s12(): S12.1 to S12.33 are the
route requests TICK-905 (PR #1024) wrote. They sign in Alice (alice_token),
the requester (the seeded auditor@tenant-a.test, auditor_token) and Bob
(bob_token), create incident A for the requester and incident B (s12_a,
s12_b), and add on A: Alice's public comment (S12.7), her work note (S12.8),
the requester's public reply (S12.9) and Alice's "S12 once" (S12.15); the
requester's work note (S12.10), the empty body (S12.11) and the reused key
(S12.16) write nothing. S12.24 links A to B.

criteria() appends S12.34 on: what the story's criteria need beyond the route
checks, asserted exactly on that state:
  C1/C2  the exact comment list per caller, paged (the note is filtered
         before paging), the record by id with nothing of the note;
  C3     each end lists exactly the one link, with the other end's number;
  C4     each action exactly once in the history; neither incident's version
         moves (D-3-24);
  isolation  Bob's 404 on tenant A's comments and links is byte-identical to
         a made-up id's on the same route.

History entries of a comment or link carry `subject` (`comment`,
`record_link`) and `after` is the object the entry created
(api/paths/records.yaml, RecordChange).
"""

A = "00000000-0000-4000-8000-0000000000a1"

MISSING = "00000000-0000-4000-8000-00000000dead"

NO404 = """N.status(404);
test('problem+json, code not_found, no instance', () => {
  expect(N.header('Content-Type') || '').to.include('application/problem+json');
  expect(N.json().code).to.eql('not_found');
  expect(N.json()).to.not.have.property('instance');
});"""


def _same(ref):
    return NO404 + (
        "\ntest('body byte-identical to the made-up id\\'s 404 on this route', () => expect(N.text()).to.eql(bru.getVar('%s')));" % ref
        + "\nN.noLeak(bru.getVar('s12_a'), 'S12 public comment', 'S12 work note');")


# The four comments S12.7, S12.8, S12.9 and S12.15 wrote on A, in order.
IDS = "const want = JSON.parse(bru.getVar('s12_comment_ids'));\n"

HIST = r"""
const items = N.json().items || [];
const comments = items.filter(e => e.subject === 'comment');
const links = items.filter(e => e.subject === 'record_link');
const own = items.filter(e => !e.subject);
"""


def criteria(req, token, problem_req):
    inc = "{{core_url}}/api/v1/records/incident"
    a = inc + "/{{s12_a}}"
    b = inc + "/{{s12_b}}"
    key = lambda k: {"Idempotency-Key": "tick907-s12-{{s12_run}}-" + k}
    return [
        req("S12.34 Alice's principal id", "GET", "{{core_url}}/api/v1/me", auth="alice_token",
            tests="N.me('" + A + "');\nbru.setVar('s12_alice', N.json().user_id);"),
        # ---- C1: the comment and the work note, exactly
        req("S12.35 C1: Alice lists A's comments: exactly the four written, oldest first", "GET", a + "/comments?limit=50",
            auth="alice_token",
            desc="S12.7 (Alice, public), S12.8 (Alice, work note), S12.9 (the requester, public), S12.15 (Alice, public). The refused requester note (S12.10), the empty body (S12.11) and the reused key (S12.16) wrote nothing.",
            tests="""N.status(200);
const it = N.json().items;
test('four comments', () => expect(it).to.have.length(4));
test('visibilities: public, internal, public, public', () => expect(it.map(c => c.visibility)).to.eql(['public', 'internal', 'public', 'public']));
test('bodies in order', () => expect(it.map(c => c.body)).to.eql(['S12 public comment', 'S12 work note', 'S12 public comment', 'S12 once']));
test('authors: Alice, Alice, the requester, Alice', () => expect(it.map(c => c.author_id)).to.eql(
  [bru.getVar('s12_alice'), bru.getVar('s12_alice'), bru.getVar('s12_aud'), bru.getVar('s12_alice')]));
test('every comment is of A', () => it.forEach(c => expect(c.record_id).to.eql(bru.getVar('s12_a'))));
test('one page', () => expect(N.json().next_cursor || '').to.eql(''));
bru.setVar('s12_comment_ids', JSON.stringify(it.map(c => c.id)));
bru.setVar('s12_note_id', it[1] ? it[1].id : 'none');"""),
        # ---- C2: the requester never sees the work note
        req("S12.36 C2: the requester's first page of two: the two public comments, a next page", "GET",
            a + "/comments?limit=2", auth="auditor_token",
            desc="The work note is filtered before paging: the first page is the 1st and 3rd comment, not a page with a hole.",
            tests=IDS + """N.status(200);
test('the 1st and 3rd comment', () => expect(N.json().items.map(c => c.id)).to.eql([want[0], want[2]]));
test('a next page', () => expect(N.json().next_cursor).to.be.a('string').and.not.empty);
bru.setVar('s12_cursor', encodeURIComponent(N.json().next_cursor || ''));
N.noLeak(bru.getVar('s12_note_id'), 'S12 work note');"""),
        req("S12.37 C2: the requester's second page: the last public comment, no further page", "GET",
            a + "/comments?limit=2&cursor={{s12_cursor}}", auth="auditor_token",
            tests=IDS + """N.status(200);
test('the 4th comment only', () => expect(N.json().items.map(c => c.id)).to.eql([want[3]]));
test('no further page', () => expect(N.json().next_cursor || '').to.eql(''));
N.noLeak(bru.getVar('s12_note_id'), 'S12 work note');"""),
        req("S12.38 C2: the requester opens A by id: 200, nothing of the work note", "GET", a, auth="auditor_token",
            tests="""N.status(200);
test('incident A', () => expect(N.json().id).to.eql(bru.getVar('s12_a')));
N.noLeak(bru.getVar('s12_note_id'), 'S12 work note');"""),
        req("S12.39 C2: the requester's history of A: three public comment entries, no work-note entry", "GET", a + "/history",
            auth="auditor_token",
            tests="N.status(200);\n" + HIST + """
test('three comment entries, all public', () => {
  expect(comments).to.have.length(3);
  comments.forEach(e => expect(e.after.visibility).to.eql('public'));
});
N.noLeak(bru.getVar('s12_note_id'), 'S12 work note');"""),
        # ---- C3: one link, shown on both ends
        req("S12.40 C3: A's links: exactly one, to B, with B's number", "GET", a + "/links", auth="alice_token",
            tests="""N.status(200);
const it = N.json().items;
test('one link', () => expect(it).to.have.length(1));
test('relates_to; other is incident B with its number', () => {
  expect(it[0].link_type).to.eql('relates_to');
  expect(it[0].other.entity).to.eql('incident');
  expect(it[0].other.id).to.eql(bru.getVar('s12_b'));
  expect(it[0].other.number).to.be.a('string').and.not.empty;
});
test('created by Alice', () => expect(it[0].created_by).to.eql(bru.getVar('s12_alice')));
bru.setVar('s12_link', it[0] ? it[0].id : 'none');"""),
        req("S12.41 C3: B's links: exactly the same link, to A", "GET", b + "/links", auth="alice_token",
            desc="The reverse link (S12.25) was refused, so B shows the one link, not two.",
            tests="""N.status(200);
const it = N.json().items;
test('one link, the same id', () => expect(it.map(l => l.id)).to.eql([bru.getVar('s12_link')]));
test('other is incident A with its number', () => {
  expect(it[0].other.id).to.eql(bru.getVar('s12_a'));
  expect(it[0].other.number).to.be.a('string').and.not.empty;
});"""),
        # ---- C4: each action once in the history
        req("S12.42 C4: Alice's history of A: each comment once, the link once, one create, no update", "GET", a + "/history",
            auth="alice_token",
            desc="Alice holds `internal`, so the work note's entry is listed. The refused writes (S12.10, S12.11, S12.16, S12.25 to S12.30) added none.",
            tests=IDS + "N.status(200);\n" + HIST + """
test('four comment entries: three public, one internal', () => {
  expect(comments).to.have.length(4);
  expect(comments.filter(e => e.after.visibility === 'internal')).to.have.length(1);
});
test('each comment id exactly once (when after carries the id)', () => {
  if (comments.every(e => e.after.id)) expect(comments.map(e => e.after.id).sort()).to.eql([...want].sort());
});
test('one link entry', () => expect(links).to.have.length(1));
test("the record's own entries: one create, no update", () => {
  expect(own.filter(e => e.action === 'create')).to.have.length(1);
  expect(own.filter(e => e.action === 'update')).to.have.length(0);
});
test('every entry by a user', () => items.forEach(e => expect(e.source).to.eql('user')));"""),
        req("S12.43 C4: Alice's history of B: its create and the link, once each", "GET", b + "/history", auth="alice_token",
            tests="N.status(200);\n" + HIST + """
test('one link entry', () => expect(links).to.have.length(1));
test('no comment entry', () => expect(comments).to.have.length(0));
test('one create of B, nothing else', () => expect(own.map(e => e.action)).to.eql(['create']));"""),
        req("S12.44 C4: A is still version 1 (comments and links do not change the record)", "GET", a, auth="alice_token",
            desc="D-3-24: no `records.version` bump, no `If-Match`.",
            tests="""N.status(200);
test('version 1', () => expect(N.json().version).to.eql(1));
test('ETag W/"1"', () => expect(N.header('ETag')).to.eql('W/"1"'));"""),
        req("S12.45 C4: B is still version 1", "GET", b, auth="alice_token",
            tests="""N.status(200);
test('version 1', () => expect(N.json().version).to.eql(1));"""),
        # ---- isolation: Bob gets a made-up id's 404, byte for byte
        req("S12.46 Isolation: Bob lists the comments of a made-up id: 404", "GET", inc + "/" + MISSING + "/comments",
            auth="bob_token", desc="The reference 404 for S12.47 and S12.48.",
            tests=NO404 + "\nbru.setVar('s12_ref404_c', N.text());"),
        req("S12.47 Isolation: Bob lists A's comments: the same 404, byte for byte", "GET", a + "/comments", auth="bob_token",
            tests=_same("s12_ref404_c")),
        req("S12.48 Isolation: Bob comments on A: the same 404, byte for byte", "POST", a + "/comments", auth="bob_token",
            headers=key("bob-c"), body={"visibility": "public", "body": "S12 from tenant B"}, tests=_same("s12_ref404_c")),
        req("S12.49 Isolation: Bob lists the links of a made-up id: 404", "GET", inc + "/" + MISSING + "/links",
            auth="bob_token", desc="The reference 404 for S12.50.",
            tests=NO404 + "\nbru.setVar('s12_ref404_l', N.text());"),
        req("S12.50 Isolation: Bob lists A's links: the same 404, byte for byte", "GET", a + "/links", auth="bob_token",
            tests=_same("s12_ref404_l")),
        req("S12.51 Isolation: A's comments are unchanged after Bob", "GET", a + "/comments?limit=50", auth="alice_token",
            tests=IDS + """N.status(200);
test('still the four comments', () => expect(N.json().items.map(c => c.id)).to.eql(want));
test('nothing from tenant B', () => expect(N.text()).to.not.include('from tenant B'));"""),
        problem_req("S12.52 D-3-23: the requester links its new ticket A to B, which it cannot read: S12.26's answer",
                    "POST", a + "/links", "link_target_not_found", 422, auth="auditor_token", headers=key("req-link"),
                    body={"target_entity": "incident", "target_id": "{{s12_b}}", "link_type": "relates_to"},
                    desc="The requester holds `write` on its own ticket while it is `new` (S10 A3), so the source check passes. B is assigned to /service-desk and unreadable to the requester: the answer is that of a target that does not exist (S12.26), so a link attempt is no oracle on B. Runs last: it writes nothing, so C1 to C4 above are unchanged.",
                    extra="""test('the same detail as a target that does not exist (S12.26)', () => expect(N.json().detail).to.eql(bru.getVar('s12_tgt404_detail')));
N.noLeak('S12 ' + bru.getVar('s12_run') + ' B');"""),
    ]
