-- TICK-1550 (ADR-010-A7): an ACL policy that grants write may hold fields, the
-- top-level properties it lets its subject write. acl_versions_rules_check
-- accepts it in a format-1 rule (acl_rules_valid) and in a format-2 policy
-- (acl2_problem), and refuses the malformed shapes of A7-5 with authz's code
-- and pointer (authz's fieldsProblem): fields on a policy without write, not
-- an array of strings, empty, or with a name twice. Whether a name is a
-- property of the entity type is the publish route's check, as a CHECK cannot
-- read another table.
--
-- Only the two function bodies change: the CHECK keeps its name, its call and
-- its validated state. No stored row can hold fields (an unknown key until
-- now), so every stored row still passes and nothing needs revalidating.
-- CREATE OR REPLACE FUNCTION takes no lock on acl_versions.
--
-- Down restores the bodies of 20261210130200. It is safe only while no stored
-- ACL has fields: such a row would then fail the CHECK on its next
-- re-validation (a dump and restore), and the binary of that version cannot
-- read it.

-- +goose Up

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION acl_rules_valid(rules jsonb) RETURNS boolean
    LANGUAGE plpgsql IMMUTABLE PARALLEL SAFE AS $$
DECLARE
    r jsonb;
    w jsonb;
BEGIN
    IF jsonb_typeof(rules) = 'object' THEN
        RETURN public.acl2_rules_valid(rules);
    END IF;
    IF jsonb_typeof(rules) IS DISTINCT FROM 'array' THEN
        RAISE EXCEPTION 'new row for relation "acl_versions" violates check constraint "acl_versions_rules_check"'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'acl_versions_rules_check',
                  SCHEMA = 'public', TABLE = 'acl_versions', COLUMN = 'rules',
                  DETAIL = '{"code": "type", "column": "rules", "pointer": ""}';
    END IF;
    FOR i IN 0 .. jsonb_array_length(rules) - 1 LOOP
        r := rules -> i;
        IF jsonb_typeof(r) <> 'object' THEN
            RETURN false;
        END IF;
        IF r - ARRAY['id', 'ops', 'to', 'fields', 'who', 'where'] <> '{}'::jsonb
           OR jsonb_typeof(r -> 'id') IS DISTINCT FROM 'string' OR r ->> 'id' = ''
           OR jsonb_typeof(r -> 'ops') IS DISTINCT FROM 'array' OR r -> 'ops' = '[]'::jsonb
           OR NOT (r -> 'ops') <@ '["read", "write", "internal", "transition"]'::jsonb
           -- A6-3: transition is a rule's only op and has a non-empty to of
           -- strings; no other rule has one.
           OR ((r -> 'ops') ? 'transition') <> (r ? 'to')
           OR ((r -> 'ops') ? 'transition' AND NOT (r -> 'ops') <@ '["transition"]'::jsonb)
           OR (r ? 'to' AND (jsonb_typeof(r -> 'to') <> 'array' OR r -> 'to' = '[]'::jsonb
               OR jsonb_path_exists(r -> 'to', '$[*].type() ? (@ != "string")')))
           -- A7-5: only a rule that grants write has fields, a non-empty
           -- array of strings.
           OR (r ? 'fields' AND (jsonb_typeof(r -> 'fields') <> 'array' OR r -> 'fields' = '[]'::jsonb
               OR NOT (r -> 'ops') ? 'write'
               OR jsonb_path_exists(r -> 'fields', '$[*].type() ? (@ != "string")')))
           OR NOT public.acl_subject_valid(r -> 'who') THEN
            RETURN false;
        END IF;
        -- No name twice, once the list is known to be one.
        IF r ? 'fields' AND (SELECT count(*) <> count(DISTINCT f) FROM jsonb_array_elements_text(r -> 'fields') AS t(f)) THEN
            RETURN false;
        END IF;
        w := coalesce(r -> 'where', '[]'::jsonb);
        IF jsonb_typeof(w) <> 'array' THEN
            RETURN false;
        END IF;
        FOR j IN 0 .. jsonb_array_length(w) - 1 LOOP
            IF NOT public.acl_cond_valid(w -> j) THEN
                RETURN false;
            END IF;
        END LOOP;
    END LOOP;
    RETURN true;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION acl2_problem(doc jsonb) RETURNS jsonb
    LANGUAGE plpgsql IMMUTABLE PARALLEL SAFE AS $$
DECLARE
    -- A1-1, not configurable: authz's MaxDepth, MaxPolicies,
    -- MaxPolicyLeaves, MaxDocumentLeaves (MaxChildren is in acl2_expr).
    max_depth         CONSTANT int := 8;
    max_policies      CONSTANT int := 64;
    max_policy_leaves CONSTANT int := 128;
    max_doc_leaves    CONSTANT int := 128;
    -- SP-1d change 5 (TICK-946): authz's MaxUnderSets, written once.
    max_under_sets    CONSTANT int := public.acl2_max_under_sets();
    sat               CONSTANT bigint := 1000000000;
    conds jsonb; pols jsonb; c jsonb; p jsonb; ptr text;
    nc int; np int; nto int;
    fs jsonb;                     -- a policy's fields
    idx jsonb;                    -- condition name -> 1-based index
    pnames text[] := '{}';        -- policy names so far (at most 64)
    w record;
    lv bigint[]; dp int[];        -- per condition: local counts, then totals
    outdeg int[];
    -- edges: condition efrom refs ename (index eto) at depth ed, pointer eptr
    efrom int[] := '{}'; ename text[] := '{}'; eto int[] := '{}'; ed int[] := '{}'; eptr text[] := '{}';
    ne int := 0;
    rstart int[]; rorder int[]; fill int[];
    q int[]; qh int := 1; qt int := 0;
    acc_l bigint[]; acc_d int[];
    j int; f int; e int;
    pl bigint; pd int; tot bigint := 0;
    nm text; dup bigint;
    us text[]; acc_u text[];     -- per condition: under keys, then with refs
    pu text;
BEGIN
    IF jsonb_typeof(doc) IS DISTINCT FROM 'object' THEN
        RETURN public.acl2_bad('type', '');
    END IF;
    IF doc - ARRAY['format', 'conditions', 'policies'] <> '{}'::jsonb THEN
        RETURN public.acl2_unknown_key(doc, '', ARRAY['format', 'conditions', 'policies']);
    END IF;
    IF NOT doc ? 'format' THEN RETURN public.acl2_bad('required', '/format'); END IF;
    IF jsonb_typeof(doc -> 'format') <> 'number' THEN RETURN public.acl2_bad('type', '/format'); END IF;
    IF doc -> 'format' <> '2'::jsonb THEN RETURN public.acl2_bad('value', '/format'); END IF;
    IF NOT doc ? 'conditions' THEN RETURN public.acl2_bad('required', '/conditions'); END IF;
    IF jsonb_typeof(doc -> 'conditions') <> 'array' THEN RETURN public.acl2_bad('type', '/conditions'); END IF;
    IF NOT doc ? 'policies' THEN RETURN public.acl2_bad('required', '/policies'); END IF;
    IF jsonb_typeof(doc -> 'policies') <> 'array' THEN RETURN public.acl2_bad('type', '/policies'); END IF;
    conds := doc -> 'conditions'; pols := doc -> 'policies';
    nc := jsonb_array_length(conds); np := jsonb_array_length(pols);
    IF np > max_policies THEN
        RETURN public.acl2_bad('policies_exceeded', '/policies');
    END IF;

    -- Each condition once: shape, name, its expression's local counts and
    -- its refs.
    lv := array_fill(0::bigint, ARRAY[nc]); dp := array_fill(0, ARRAY[nc]); outdeg := array_fill(0, ARRAY[nc]);
    us := array_fill(''::text, ARRAY[nc]);
    FOR i IN 1 .. nc LOOP
        c := conds -> (i - 1); ptr := '/conditions/' || (i - 1);
        IF jsonb_typeof(c) <> 'object' THEN RETURN public.acl2_bad('type', ptr); END IF;
        IF c - ARRAY['name', 'expr'] <> '{}'::jsonb THEN
            RETURN public.acl2_unknown_key(c, ptr, ARRAY['name', 'expr']);
        END IF;
        IF NOT c ? 'name' THEN RETURN public.acl2_bad('required', ptr || '/name'); END IF;
        IF jsonb_typeof(c -> 'name') <> 'string' THEN RETURN public.acl2_bad('type', ptr || '/name'); END IF;
        IF NOT public.acl2_name_ok(c ->> 'name') THEN RETURN public.acl2_bad('invalid_name', ptr || '/name'); END IF;
        IF NOT c ? 'expr' THEN RETURN public.acl2_bad('required', ptr || '/expr'); END IF;
        w := public.acl2_expr(c -> 'expr', ptr || '/expr');
        IF w.problem IS NOT NULL THEN RETURN w.problem; END IF;
        lv[i] := w.leaves; dp[i] := w.depth; us[i] := w.unders;
        FOR k IN 1 .. coalesce(array_length(w.refs, 1), 0) LOOP
            ne := ne + 1; efrom[ne] := i; ename[ne] := w.refs[k]; ed[ne] := w.ref_depths[k]; eptr[ne] := w.ref_ptrs[k];
            outdeg[i] := outdeg[i] + 1;
        END LOOP;
    END LOOP;

    -- Names unique (the second one is the duplicate, as authz reports it),
    -- then name -> index, each in one query: growing a jsonb object one name
    -- at a time copies it each time, and only bytes bound the conditions.
    IF nc > 0 THEN
        SELECT min(o) INTO dup FROM (
            SELECT o, row_number() OVER (PARTITION BY ce ->> 'name' ORDER BY o) rn
            FROM jsonb_array_elements(conds) WITH ORDINALITY AS t(ce, o)) s
        WHERE rn = 2;
        IF dup IS NOT NULL THEN
            RETURN public.acl2_bad('duplicate_name', '/conditions/' || (dup - 1) || '/name');
        END IF;
        SELECT jsonb_object_agg(ce ->> 'name', o) INTO idx
        FROM jsonb_array_elements(conds) WITH ORDINALITY AS t(ce, o);
    ELSE
        idx := '{}';
    END IF;
    FOR k IN 1 .. ne LOOP
        IF NOT idx ? ename[k] THEN RETURN public.acl2_bad('unresolved_ref', eptr[k]); END IF;
        eto[k] := (idx ->> ename[k])::int;
    END LOOP;

    -- Kahn: a condition is done when every condition it refs is done.
    IF nc > 0 THEN
        rstart := array_fill(0, ARRAY[nc + 1]); fill := array_fill(0, ARRAY[nc]);
        FOR k IN 1 .. ne LOOP rstart[eto[k]] := rstart[eto[k]] + 1; END LOOP;
        j := 1;
        FOR i IN 1 .. nc LOOP f := rstart[i]; rstart[i] := j; j := j + f; END LOOP;
        rstart[nc + 1] := j;
        rorder := array_fill(0, ARRAY[greatest(ne, 1)]);
        FOR k IN 1 .. ne LOOP
            rorder[rstart[eto[k]] + fill[eto[k]]] := k; fill[eto[k]] := fill[eto[k]] + 1;
        END LOOP;
        acc_l := array_fill(0::bigint, ARRAY[nc]); acc_d := array_fill(0, ARRAY[nc]);
        acc_u := array_fill(''::text, ARRAY[nc]);
        q := array_fill(0, ARRAY[nc]);
        FOR i IN 1 .. nc LOOP
            IF outdeg[i] = 0 THEN qt := qt + 1; q[qt] := i; END IF;
        END LOOP;
        WHILE qh <= qt LOOP
            j := q[qh]; qh := qh + 1;
            FOR k IN rstart[j] .. rstart[j + 1] - 1 LOOP
                e := rorder[k]; f := efrom[e];
                acc_l[f] := least(sat, acc_l[f] + lv[j]);
                acc_d[f] := greatest(acc_d[f], ed[e] + dp[j] - 1);
                acc_u[f] := public.acl2_under_union(acc_u[f], us[j]);
                outdeg[f] := outdeg[f] - 1;
                IF outdeg[f] = 0 THEN
                    lv[f] := least(sat, lv[f] + acc_l[f]); dp[f] := greatest(dp[f], acc_d[f]);
                    us[f] := public.acl2_under_union(us[f], acc_u[f]);
                    qt := qt + 1; q[qt] := f;
                END IF;
            END LOOP;
        END LOOP;
        IF qt < nc THEN
            -- The first ref, in document order, from a waiting condition to a
            -- waiting one: on the cycle, or on the way to it.
            FOR k IN 1 .. ne LOOP
                IF outdeg[efrom[k]] > 0 AND outdeg[eto[k]] > 0 THEN
                    RETURN public.acl2_bad('ref_cycle', eptr[k]);
                END IF;
            END LOOP;
        END IF;
    END IF;

    -- Policies: shape, then expanded counts against the caps.
    FOR i IN 1 .. np LOOP
        p := pols -> (i - 1); ptr := '/policies/' || (i - 1);
        IF jsonb_typeof(p) <> 'object' THEN RETURN public.acl2_bad('type', ptr); END IF;
        IF p - ARRAY['name', 'ops', 'to', 'fields', 'when'] <> '{}'::jsonb THEN
            RETURN public.acl2_unknown_key(p, ptr, ARRAY['name', 'ops', 'to', 'fields', 'when']);
        END IF;
        IF NOT p ? 'name' THEN RETURN public.acl2_bad('required', ptr || '/name'); END IF;
        IF jsonb_typeof(p -> 'name') <> 'string' THEN RETURN public.acl2_bad('type', ptr || '/name'); END IF;
        nm := p ->> 'name';
        IF NOT public.acl2_name_ok(nm) THEN RETURN public.acl2_bad('invalid_name', ptr || '/name'); END IF;
        IF nm = ANY (pnames) THEN RETURN public.acl2_bad('duplicate_name', ptr || '/name'); END IF;
        pnames := pnames || nm;
        IF NOT p ? 'ops' THEN RETURN public.acl2_bad('required', ptr || '/ops'); END IF;
        IF jsonb_typeof(p -> 'ops') <> 'array' THEN RETURN public.acl2_bad('type', ptr || '/ops'); END IF;
        IF p -> 'ops' = '[]'::jsonb THEN RETURN public.acl2_bad('empty', ptr || '/ops'); END IF;
        FOR k IN 0 .. jsonb_array_length(p -> 'ops') - 1 LOOP
            IF jsonb_typeof(p -> 'ops' -> k) <> 'string' THEN
                RETURN public.acl2_bad('type', ptr || '/ops/' || k);
            END IF;
            IF p -> 'ops' ->> k NOT IN ('read', 'write', 'internal', 'transition') THEN
                RETURN public.acl2_bad('value', ptr || '/ops/' || k);
            END IF;
        END LOOP;
        -- A6-3: transition is a policy's only op and has a non-empty to of
        -- strings; no other policy has one (authz's toProblem).
        nto := 0;
        IF p ? 'to' AND jsonb_typeof(p -> 'to') <> 'array' THEN
            RETURN public.acl2_bad('type', ptr || '/to');
        END IF;
        IF p -> 'ops' ? 'transition' THEN
            IF NOT (p -> 'ops') <@ '["transition"]'::jsonb THEN RETURN public.acl2_bad('value', ptr || '/ops'); END IF;
            IF NOT p ? 'to' THEN RETURN public.acl2_bad('required', ptr || '/to'); END IF;
            nto := jsonb_array_length(p -> 'to');
            IF nto = 0 THEN RETURN public.acl2_bad('empty', ptr || '/to'); END IF;
            FOR k IN 0 .. nto - 1 LOOP
                IF jsonb_typeof(p -> 'to' -> k) <> 'string' THEN
                    RETURN public.acl2_bad('type', ptr || '/to/' || k);
                END IF;
            END LOOP;
        ELSIF p ? 'to' THEN
            RETURN public.acl2_bad('value', ptr || '/to');
        END IF;
        -- A7-5: only a policy that grants write has fields, a non-empty array
        -- of strings with no repeat (authz's fieldsProblem).
        IF p ? 'fields' THEN
            fs := p -> 'fields';
            IF jsonb_typeof(fs) <> 'array' THEN RETURN public.acl2_bad('type', ptr || '/fields'); END IF;
            FOR k IN 0 .. jsonb_array_length(fs) - 1 LOOP
                IF jsonb_typeof(fs -> k) <> 'string' THEN
                    RETURN public.acl2_bad('type', ptr || '/fields/' || k);
                END IF;
            END LOOP;
            IF NOT (p -> 'ops') ? 'write' THEN RETURN public.acl2_bad('value', ptr || '/fields'); END IF;
            IF fs = '[]'::jsonb THEN RETURN public.acl2_bad('empty', ptr || '/fields'); END IF;
            SELECT min(s.o) INTO dup FROM (
                SELECT t.o, row_number() OVER (PARTITION BY t.v ORDER BY t.o) rn
                FROM jsonb_array_elements_text(fs) WITH ORDINALITY AS t(v, o)) s
            WHERE s.rn = 2;
            IF dup IS NOT NULL THEN
                RETURN public.acl2_bad('duplicate', ptr || '/fields/' || (dup - 1));
            END IF;
        END IF;
        IF NOT p ? 'when' THEN RETURN public.acl2_bad('required', ptr || '/when'); END IF;
        w := public.acl2_expr(p -> 'when', ptr || '/when');
        IF w.problem IS NOT NULL THEN RETURN w.problem; END IF;
        -- A policy's to entries count as leaves (A6-3).
        pl := w.leaves + nto; pd := w.depth; pu := w.unders;
        FOR k IN 1 .. coalesce(array_length(w.refs, 1), 0) LOOP
            IF NOT idx ? w.refs[k] THEN RETURN public.acl2_bad('unresolved_ref', w.ref_ptrs[k]); END IF;
            j := (idx ->> w.refs[k])::int;
            pl := least(sat, pl + lv[j]); pd := greatest(pd, w.ref_depths[k] + dp[j] - 1);
            pu := public.acl2_under_union(pu, us[j]);
        END LOOP;
        IF pd > max_depth THEN RETURN public.acl2_bad('depth_exceeded', ptr || '/when'); END IF;
        IF pl > max_policy_leaves THEN RETURN public.acl2_bad('policy_leaves_exceeded', ptr || '/when'); END IF;
        tot := tot + pl;
        IF tot > max_doc_leaves THEN RETURN public.acl2_bad('document_leaves_exceeded', '/policies'); END IF;
        IF cardinality(string_to_array(pu, ';')) > max_under_sets THEN
            RETURN public.acl2_bad('under_sets_exceeded', ptr);
        END IF;
    END LOOP;
    RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose Down

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION acl_rules_valid(rules jsonb) RETURNS boolean
    LANGUAGE plpgsql IMMUTABLE PARALLEL SAFE AS $$
DECLARE
    r jsonb;
    w jsonb;
BEGIN
    IF jsonb_typeof(rules) = 'object' THEN
        RETURN public.acl2_rules_valid(rules);
    END IF;
    IF jsonb_typeof(rules) IS DISTINCT FROM 'array' THEN
        RAISE EXCEPTION 'new row for relation "acl_versions" violates check constraint "acl_versions_rules_check"'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'acl_versions_rules_check',
                  SCHEMA = 'public', TABLE = 'acl_versions', COLUMN = 'rules',
                  DETAIL = '{"code": "type", "column": "rules", "pointer": ""}';
    END IF;
    FOR i IN 0 .. jsonb_array_length(rules) - 1 LOOP
        r := rules -> i;
        IF jsonb_typeof(r) <> 'object' THEN
            RETURN false;
        END IF;
        IF r - ARRAY['id', 'ops', 'to', 'who', 'where'] <> '{}'::jsonb
           OR jsonb_typeof(r -> 'id') IS DISTINCT FROM 'string' OR r ->> 'id' = ''
           OR jsonb_typeof(r -> 'ops') IS DISTINCT FROM 'array' OR r -> 'ops' = '[]'::jsonb
           OR NOT (r -> 'ops') <@ '["read", "write", "internal", "transition"]'::jsonb
           -- A6-3: transition is a rule's only op and has a non-empty to of
           -- strings; no other rule has one.
           OR ((r -> 'ops') ? 'transition') <> (r ? 'to')
           OR ((r -> 'ops') ? 'transition' AND NOT (r -> 'ops') <@ '["transition"]'::jsonb)
           OR (r ? 'to' AND (jsonb_typeof(r -> 'to') <> 'array' OR r -> 'to' = '[]'::jsonb
               OR jsonb_path_exists(r -> 'to', '$[*].type() ? (@ != "string")')))
           OR NOT public.acl_subject_valid(r -> 'who') THEN
            RETURN false;
        END IF;
        w := coalesce(r -> 'where', '[]'::jsonb);
        IF jsonb_typeof(w) <> 'array' THEN
            RETURN false;
        END IF;
        FOR j IN 0 .. jsonb_array_length(w) - 1 LOOP
            IF NOT public.acl_cond_valid(w -> j) THEN
                RETURN false;
            END IF;
        END LOOP;
    END LOOP;
    RETURN true;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION acl2_problem(doc jsonb) RETURNS jsonb
    LANGUAGE plpgsql IMMUTABLE PARALLEL SAFE AS $$
DECLARE
    -- A1-1, not configurable: authz's MaxDepth, MaxPolicies,
    -- MaxPolicyLeaves, MaxDocumentLeaves (MaxChildren is in acl2_expr).
    max_depth         CONSTANT int := 8;
    max_policies      CONSTANT int := 64;
    max_policy_leaves CONSTANT int := 128;
    max_doc_leaves    CONSTANT int := 128;
    -- SP-1d change 5 (TICK-946): authz's MaxUnderSets, written once.
    max_under_sets    CONSTANT int := public.acl2_max_under_sets();
    sat               CONSTANT bigint := 1000000000;
    conds jsonb; pols jsonb; c jsonb; p jsonb; ptr text;
    nc int; np int; nto int;
    idx jsonb;                    -- condition name -> 1-based index
    pnames text[] := '{}';        -- policy names so far (at most 64)
    w record;
    lv bigint[]; dp int[];        -- per condition: local counts, then totals
    outdeg int[];
    -- edges: condition efrom refs ename (index eto) at depth ed, pointer eptr
    efrom int[] := '{}'; ename text[] := '{}'; eto int[] := '{}'; ed int[] := '{}'; eptr text[] := '{}';
    ne int := 0;
    rstart int[]; rorder int[]; fill int[];
    q int[]; qh int := 1; qt int := 0;
    acc_l bigint[]; acc_d int[];
    j int; f int; e int;
    pl bigint; pd int; tot bigint := 0;
    nm text; dup bigint;
    us text[]; acc_u text[];     -- per condition: under keys, then with refs
    pu text;
BEGIN
    IF jsonb_typeof(doc) IS DISTINCT FROM 'object' THEN
        RETURN public.acl2_bad('type', '');
    END IF;
    IF doc - ARRAY['format', 'conditions', 'policies'] <> '{}'::jsonb THEN
        RETURN public.acl2_unknown_key(doc, '', ARRAY['format', 'conditions', 'policies']);
    END IF;
    IF NOT doc ? 'format' THEN RETURN public.acl2_bad('required', '/format'); END IF;
    IF jsonb_typeof(doc -> 'format') <> 'number' THEN RETURN public.acl2_bad('type', '/format'); END IF;
    IF doc -> 'format' <> '2'::jsonb THEN RETURN public.acl2_bad('value', '/format'); END IF;
    IF NOT doc ? 'conditions' THEN RETURN public.acl2_bad('required', '/conditions'); END IF;
    IF jsonb_typeof(doc -> 'conditions') <> 'array' THEN RETURN public.acl2_bad('type', '/conditions'); END IF;
    IF NOT doc ? 'policies' THEN RETURN public.acl2_bad('required', '/policies'); END IF;
    IF jsonb_typeof(doc -> 'policies') <> 'array' THEN RETURN public.acl2_bad('type', '/policies'); END IF;
    conds := doc -> 'conditions'; pols := doc -> 'policies';
    nc := jsonb_array_length(conds); np := jsonb_array_length(pols);
    IF np > max_policies THEN
        RETURN public.acl2_bad('policies_exceeded', '/policies');
    END IF;

    -- Each condition once: shape, name, its expression's local counts and
    -- its refs.
    lv := array_fill(0::bigint, ARRAY[nc]); dp := array_fill(0, ARRAY[nc]); outdeg := array_fill(0, ARRAY[nc]);
    us := array_fill(''::text, ARRAY[nc]);
    FOR i IN 1 .. nc LOOP
        c := conds -> (i - 1); ptr := '/conditions/' || (i - 1);
        IF jsonb_typeof(c) <> 'object' THEN RETURN public.acl2_bad('type', ptr); END IF;
        IF c - ARRAY['name', 'expr'] <> '{}'::jsonb THEN
            RETURN public.acl2_unknown_key(c, ptr, ARRAY['name', 'expr']);
        END IF;
        IF NOT c ? 'name' THEN RETURN public.acl2_bad('required', ptr || '/name'); END IF;
        IF jsonb_typeof(c -> 'name') <> 'string' THEN RETURN public.acl2_bad('type', ptr || '/name'); END IF;
        IF NOT public.acl2_name_ok(c ->> 'name') THEN RETURN public.acl2_bad('invalid_name', ptr || '/name'); END IF;
        IF NOT c ? 'expr' THEN RETURN public.acl2_bad('required', ptr || '/expr'); END IF;
        w := public.acl2_expr(c -> 'expr', ptr || '/expr');
        IF w.problem IS NOT NULL THEN RETURN w.problem; END IF;
        lv[i] := w.leaves; dp[i] := w.depth; us[i] := w.unders;
        FOR k IN 1 .. coalesce(array_length(w.refs, 1), 0) LOOP
            ne := ne + 1; efrom[ne] := i; ename[ne] := w.refs[k]; ed[ne] := w.ref_depths[k]; eptr[ne] := w.ref_ptrs[k];
            outdeg[i] := outdeg[i] + 1;
        END LOOP;
    END LOOP;

    -- Names unique (the second one is the duplicate, as authz reports it),
    -- then name -> index, each in one query: growing a jsonb object one name
    -- at a time copies it each time, and only bytes bound the conditions.
    IF nc > 0 THEN
        SELECT min(o) INTO dup FROM (
            SELECT o, row_number() OVER (PARTITION BY ce ->> 'name' ORDER BY o) rn
            FROM jsonb_array_elements(conds) WITH ORDINALITY AS t(ce, o)) s
        WHERE rn = 2;
        IF dup IS NOT NULL THEN
            RETURN public.acl2_bad('duplicate_name', '/conditions/' || (dup - 1) || '/name');
        END IF;
        SELECT jsonb_object_agg(ce ->> 'name', o) INTO idx
        FROM jsonb_array_elements(conds) WITH ORDINALITY AS t(ce, o);
    ELSE
        idx := '{}';
    END IF;
    FOR k IN 1 .. ne LOOP
        IF NOT idx ? ename[k] THEN RETURN public.acl2_bad('unresolved_ref', eptr[k]); END IF;
        eto[k] := (idx ->> ename[k])::int;
    END LOOP;

    -- Kahn: a condition is done when every condition it refs is done.
    IF nc > 0 THEN
        rstart := array_fill(0, ARRAY[nc + 1]); fill := array_fill(0, ARRAY[nc]);
        FOR k IN 1 .. ne LOOP rstart[eto[k]] := rstart[eto[k]] + 1; END LOOP;
        j := 1;
        FOR i IN 1 .. nc LOOP f := rstart[i]; rstart[i] := j; j := j + f; END LOOP;
        rstart[nc + 1] := j;
        rorder := array_fill(0, ARRAY[greatest(ne, 1)]);
        FOR k IN 1 .. ne LOOP
            rorder[rstart[eto[k]] + fill[eto[k]]] := k; fill[eto[k]] := fill[eto[k]] + 1;
        END LOOP;
        acc_l := array_fill(0::bigint, ARRAY[nc]); acc_d := array_fill(0, ARRAY[nc]);
        acc_u := array_fill(''::text, ARRAY[nc]);
        q := array_fill(0, ARRAY[nc]);
        FOR i IN 1 .. nc LOOP
            IF outdeg[i] = 0 THEN qt := qt + 1; q[qt] := i; END IF;
        END LOOP;
        WHILE qh <= qt LOOP
            j := q[qh]; qh := qh + 1;
            FOR k IN rstart[j] .. rstart[j + 1] - 1 LOOP
                e := rorder[k]; f := efrom[e];
                acc_l[f] := least(sat, acc_l[f] + lv[j]);
                acc_d[f] := greatest(acc_d[f], ed[e] + dp[j] - 1);
                acc_u[f] := public.acl2_under_union(acc_u[f], us[j]);
                outdeg[f] := outdeg[f] - 1;
                IF outdeg[f] = 0 THEN
                    lv[f] := least(sat, lv[f] + acc_l[f]); dp[f] := greatest(dp[f], acc_d[f]);
                    us[f] := public.acl2_under_union(us[f], acc_u[f]);
                    qt := qt + 1; q[qt] := f;
                END IF;
            END LOOP;
        END LOOP;
        IF qt < nc THEN
            -- The first ref, in document order, from a waiting condition to a
            -- waiting one: on the cycle, or on the way to it.
            FOR k IN 1 .. ne LOOP
                IF outdeg[efrom[k]] > 0 AND outdeg[eto[k]] > 0 THEN
                    RETURN public.acl2_bad('ref_cycle', eptr[k]);
                END IF;
            END LOOP;
        END IF;
    END IF;

    -- Policies: shape, then expanded counts against the caps.
    FOR i IN 1 .. np LOOP
        p := pols -> (i - 1); ptr := '/policies/' || (i - 1);
        IF jsonb_typeof(p) <> 'object' THEN RETURN public.acl2_bad('type', ptr); END IF;
        IF p - ARRAY['name', 'ops', 'to', 'when'] <> '{}'::jsonb THEN
            RETURN public.acl2_unknown_key(p, ptr, ARRAY['name', 'ops', 'to', 'when']);
        END IF;
        IF NOT p ? 'name' THEN RETURN public.acl2_bad('required', ptr || '/name'); END IF;
        IF jsonb_typeof(p -> 'name') <> 'string' THEN RETURN public.acl2_bad('type', ptr || '/name'); END IF;
        nm := p ->> 'name';
        IF NOT public.acl2_name_ok(nm) THEN RETURN public.acl2_bad('invalid_name', ptr || '/name'); END IF;
        IF nm = ANY (pnames) THEN RETURN public.acl2_bad('duplicate_name', ptr || '/name'); END IF;
        pnames := pnames || nm;
        IF NOT p ? 'ops' THEN RETURN public.acl2_bad('required', ptr || '/ops'); END IF;
        IF jsonb_typeof(p -> 'ops') <> 'array' THEN RETURN public.acl2_bad('type', ptr || '/ops'); END IF;
        IF p -> 'ops' = '[]'::jsonb THEN RETURN public.acl2_bad('empty', ptr || '/ops'); END IF;
        FOR k IN 0 .. jsonb_array_length(p -> 'ops') - 1 LOOP
            IF jsonb_typeof(p -> 'ops' -> k) <> 'string' THEN
                RETURN public.acl2_bad('type', ptr || '/ops/' || k);
            END IF;
            IF p -> 'ops' ->> k NOT IN ('read', 'write', 'internal', 'transition') THEN
                RETURN public.acl2_bad('value', ptr || '/ops/' || k);
            END IF;
        END LOOP;
        -- A6-3: transition is a policy's only op and has a non-empty to of
        -- strings; no other policy has one (authz's toProblem).
        nto := 0;
        IF p ? 'to' AND jsonb_typeof(p -> 'to') <> 'array' THEN
            RETURN public.acl2_bad('type', ptr || '/to');
        END IF;
        IF p -> 'ops' ? 'transition' THEN
            IF NOT (p -> 'ops') <@ '["transition"]'::jsonb THEN RETURN public.acl2_bad('value', ptr || '/ops'); END IF;
            IF NOT p ? 'to' THEN RETURN public.acl2_bad('required', ptr || '/to'); END IF;
            nto := jsonb_array_length(p -> 'to');
            IF nto = 0 THEN RETURN public.acl2_bad('empty', ptr || '/to'); END IF;
            FOR k IN 0 .. nto - 1 LOOP
                IF jsonb_typeof(p -> 'to' -> k) <> 'string' THEN
                    RETURN public.acl2_bad('type', ptr || '/to/' || k);
                END IF;
            END LOOP;
        ELSIF p ? 'to' THEN
            RETURN public.acl2_bad('value', ptr || '/to');
        END IF;
        IF NOT p ? 'when' THEN RETURN public.acl2_bad('required', ptr || '/when'); END IF;
        w := public.acl2_expr(p -> 'when', ptr || '/when');
        IF w.problem IS NOT NULL THEN RETURN w.problem; END IF;
        -- A policy's to entries count as leaves (A6-3).
        pl := w.leaves + nto; pd := w.depth; pu := w.unders;
        FOR k IN 1 .. coalesce(array_length(w.refs, 1), 0) LOOP
            IF NOT idx ? w.refs[k] THEN RETURN public.acl2_bad('unresolved_ref', w.ref_ptrs[k]); END IF;
            j := (idx ->> w.refs[k])::int;
            pl := least(sat, pl + lv[j]); pd := greatest(pd, w.ref_depths[k] + dp[j] - 1);
            pu := public.acl2_under_union(pu, us[j]);
        END LOOP;
        IF pd > max_depth THEN RETURN public.acl2_bad('depth_exceeded', ptr || '/when'); END IF;
        IF pl > max_policy_leaves THEN RETURN public.acl2_bad('policy_leaves_exceeded', ptr || '/when'); END IF;
        tot := tot + pl;
        IF tot > max_doc_leaves THEN RETURN public.acl2_bad('document_leaves_exceeded', '/policies'); END IF;
        IF cardinality(string_to_array(pu, ';')) > max_under_sets THEN
            RETURN public.acl2_bad('under_sets_exceeded', ptr);
        END IF;
    END LOOP;
    RETURN NULL;
END
$$;
-- +goose StatementEnd
