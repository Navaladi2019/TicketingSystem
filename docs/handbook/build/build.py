#!/usr/bin/env python3
"""Product handbook generator (TICK-719, contract C-HB-1).

Builds docs/handbook/src/**/*.md into docs/handbook/**/*.html: pages that open
from file:// with no network request. Standard library only.

    python -I docs/handbook/build/build.py            # write the handbook
    python -I docs/handbook/build/build.py --check    # fail when it is stale
    python -I docs/handbook/build/build.py --completeness  # print the two percentages, write nothing

The footer stamp is an input: --sha / --date, else $HANDBOOK_SHA /
$HANDBOOK_DATE, else `git merge-base HEAD origin/main` and that commit's date.
--check rebuilds in memory and compares with the committed files, ignoring the
stamp (so a moving main never makes the handbook stale); it then requires the
stamped sha to be an ancestor of HEAD and mermaid.min.js to match the sha256
pinned in docs/pins.md. See docs/handbook/README.md.
"""

import argparse
import datetime
import hashlib
import html
import json
import os
import posixpath
import re
import subprocess
import sys
import xml.etree.ElementTree as ET
from fractions import Fraction
from urllib.parse import urlparse

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", "..", ".."))
HANDBOOK = "docs/handbook"
SECTIONS = ["vision", "tour", "system", "adr", "stories", "workflows", "database",
            "security", "benchmarks", "operations", "glossary"]
HOME = "home"

LIST_KEYS = ["sources", "adrs", "stories", "operations", "tables", "workflows",
             "activities", "tests", "packages", "invariants", "evidence"]
SCALAR_KEYS = ["title", "section", "status", "normative", "build"]
BUILDS = ("production", "interptest")


class BuildError(Exception):
    def __init__(self, problems):
        self.problems = problems
        super().__init__("handbook build failed:\n  " + "\n  ".join(problems))


# ---------------------------------------------------------------- mini YAML

def _strip_comment(line):
    out, quote = [], None
    for i, ch in enumerate(line):
        if quote:
            if ch == quote:
                quote = None
        elif ch in "\"'":
            quote = ch
        elif ch == "#" and (i == 0 or line[i - 1] in " \t"):
            break
        out.append(ch)
    return "".join(out).rstrip()


def _unquote(s):
    s = s.strip()
    if len(s) >= 2 and s[0] == s[-1] == '"':
        return json.loads(s) if "\\" in s else s[1:-1]
    if len(s) >= 2 and s[0] == s[-1] == "'":
        return s[1:-1].replace("''", "'")
    return s


def _split_top(inner):
    """Split a flow collection's inside on top-level commas (outside quotes and brackets)."""
    items, cur, quote, depth = [], [], None, 0
    for ch in inner:
        if quote:
            cur.append(ch)
            if ch == quote:
                quote = None
            continue
        if ch in "\"'":
            quote = ch
        elif ch in "[{":
            depth += 1
        elif ch in "]}":
            depth -= 1
        elif ch == "," and depth == 0:
            items.append("".join(cur))
            cur = []
            continue
        cur.append(ch)
    if "".join(cur).strip():
        items.append("".join(cur))
    return items


def _split_flow(inner):
    return [_scalar(x) for x in _split_top(inner)]


def _flow_map(inner):
    out = {}
    for item in _split_top(inner):
        key, sep, rest = _split_key(item.strip())
        if not sep:
            raise ValueError("not a key: value pair in a flow mapping: " + item.strip())
        if key in out:
            raise ValueError("duplicate key " + key)
        out[key] = _scalar(rest) if rest.strip() else ""
    return out


def _split_key(text):
    """key, ':', rest; the key may be double- or single-quoted."""
    if text[:1] in "\"'":
        end = text.find(text[0], 1)
        if end > 0 and text[end + 1:end + 2] == ":":
            return _unquote(text[:end + 1]), ":", text[end + 2:]
    key, sep, rest = text.partition(":")
    return _unquote(key), sep, rest


def _scalar(v):
    v = v.strip()
    if v.startswith("[") and v.endswith("]"):
        return _split_flow(v[1:-1])
    if v.startswith("{") and v.endswith("}"):
        return _flow_map(v[1:-1])
    return _unquote(v)


def _depth(s):
    d, quote = 0, None
    for ch in s:
        if quote:
            if ch == quote:
                quote = None
        elif ch in "\"'":
            quote = ch
        elif ch in "[{":
            d += 1
        elif ch in "]}":
            d -= 1
    return d


def parse_yaml(text):
    """A strict subset: block mappings, block lists, flow lists, scalars.

    Every scalar is a string. Duplicate keys are an error."""
    lines = []
    for raw in text.replace("\r\n", "\n").split("\n"):
        s = _strip_comment(raw)
        if not s.strip():
            continue
        if lines and _depth(lines[-1][1]) > 0:
            # a flow collection continued on the next line
            lines[-1] = (lines[-1][0], lines[-1][1] + " " + s.strip())
            continue
        lines.append((len(s) - len(s.lstrip(" ")), s.strip()))
    if not lines or [l[1] for l in lines] == ["{}"]:
        return {}
    value, pos = _block(lines, 0, lines[0][0])
    if pos != len(lines):
        raise ValueError("unexpected content: " + lines[pos][1])
    return value


def _block(lines, pos, indent):
    if lines[pos][1].startswith("- ") or lines[pos][1] == "-":
        return _list(lines, pos, indent)
    return _mapping(lines, pos, indent)


def _mapping(lines, pos, indent):
    out = {}
    while pos < len(lines) and lines[pos][0] == indent and not lines[pos][1].startswith("- "):
        text = lines[pos][1]
        key, sep, rest = _split_key(text)
        if not sep:
            raise ValueError("not a key: value line: " + text)
        if key in out:
            raise ValueError("duplicate key " + key)
        rest = rest.strip()
        pos += 1
        if rest in (">", ">-", "|", "|-"):
            # a block scalar: folded (>) joins its lines with spaces, literal (|) with newlines
            body = []
            while pos < len(lines) and lines[pos][0] > indent:
                body.append(lines[pos][1])
                pos += 1
            out[key] = (" " if rest[0] == ">" else "\n").join(body)
        elif rest:
            out[key] = _scalar(rest)
        elif pos < len(lines) and (lines[pos][0] > indent or
                                   (lines[pos][0] == indent and lines[pos][1].startswith("- "))):
            out[key], pos = _block(lines, pos, lines[pos][0])
        else:
            out[key] = ""
    return out, pos


def _list(lines, pos, indent):
    out = []
    while pos < len(lines) and lines[pos][0] == indent and lines[pos][1].startswith("-"):
        text = lines[pos][1][1:].strip()
        if not text:
            pos += 1
            if pos < len(lines) and lines[pos][0] > indent:
                item, pos = _block(lines, pos, lines[pos][0])
                out.append(item)
            continue
        if re.match(r"^[A-Za-z_][\w-]*\s*:(\s|$)", text):
            # a mapping that starts on the dash line; its other keys sit at indent+2
            inner = [(indent + 2, text)]
            pos += 1
            while pos < len(lines) and lines[pos][0] > indent:
                inner.append(lines[pos])
                pos += 1
            item, _ = _mapping(inner, 0, indent + 2)
            out.append(item)
        else:
            out.append(_scalar(text))
            pos += 1
    return out, pos


# ------------------------------------------------------------------- pages

def read_text(path):
    with open(path, "rb") as f:
        return f.read().decode("utf-8").replace("\r\n", "\n")


def split_front_matter(src):
    src = src.replace("\r\n", "\n")
    if not src.startswith("---\n"):
        raise ValueError("no front matter: the file must start with a --- line")
    rest = src[4:]
    end = rest.find("\n---\n")
    if end < 0:
        if rest.endswith("\n---"):
            return rest[:-4], ""
        raise ValueError("front matter is not closed by a --- line")
    return rest[:end], rest[end + 5:]


class Page:
    def __init__(self, src, front, body):
        self.src = src
        self.front = front
        self.body = body
        self.section = front["section"]
        self.slug = ""

    def out(self):
        if self.section == HOME:
            return "index.html"
        return "%s/%s.html" % (self.section, self.slug)

    def src_rel(self):
        if self.section == HOME:
            return "index.md"
        return "%s/%s.md" % (self.section, self.slug)


def parse_page(src_path, text):
    head, body = split_front_matter(text)
    try:
        raw = parse_yaml(head)
    except ValueError as e:
        raise ValueError("front matter: %s" % e)
    if not isinstance(raw, dict):
        raise ValueError("front matter: not a mapping")
    front = {k: [] for k in LIST_KEYS}
    front.update({k: "" for k in SCALAR_KEYS})
    for k, v in raw.items():
        if k in LIST_KEYS:
            if isinstance(v, str):
                raise ValueError("front matter: %s must be a list, like [a, b]" % k)
            if not isinstance(v, list) or any(not isinstance(x, str) for x in v):
                raise ValueError("front matter: %s must be a list of strings" % k)
            front[k] = v
        elif k in SCALAR_KEYS:
            if not isinstance(v, str):
                raise ValueError("front matter: %s must be a string" % k)
            front[k] = v
        else:
            raise ValueError("front matter: unknown key %r" % k)
    if not front["title"].strip():
        raise ValueError("front matter: title is required")
    if front["status"] == "":
        raise ValueError("front matter: status is required (delivered or in-progress)")
    if front["status"] not in ("delivered", "in-progress"):
        raise ValueError("front matter: status %r is not delivered or in-progress" % front["status"])
    if front["build"] and front["build"] not in BUILDS:
        raise ValueError("front matter: build %r is not production or interptest" % front["build"])
    if front["section"] == "workflows" and front["workflows"] and not front["build"]:
        raise ValueError("front matter: a workflows page that names workflows says which build registers them "
                         "(build: production or build: interptest)")
    return Page(src_path, front, body)


def load_pages(root):
    pages, problems = [], []
    src_root = os.path.join(root, HANDBOOK, "src")
    for dirpath, _dirs, files in os.walk(src_root):
        for name in files:
            if not name.endswith(".md"):
                continue
            full = os.path.join(dirpath, name)
            rel = os.path.relpath(full, root).replace(os.sep, "/")
            in_src = rel[len(HANDBOOK + "/src/"):]
            try:
                page = parse_page(rel, read_text(full))
            except (ValueError, UnicodeDecodeError) as e:
                problems.append("%s: %s" % (rel, e))
                continue
            d, _, f = in_src.rpartition("/")
            page.slug = f[:-3]
            if d == "" and page.slug == "index":
                if page.section != HOME:
                    problems.append("%s: section must be %r for src/index.md, got %r" % (rel, HOME, page.section))
                    continue
            elif d == "" or "/" in d:
                problems.append("%s: a page lives at src/<section>/<slug>.md" % rel)
                continue
            elif d not in SECTIONS:
                problems.append("%s: %r is not a handbook section" % (rel, d))
                continue
            elif page.section != d:
                problems.append("%s: front matter section %r differs from its directory %r" % (rel, page.section, d))
                continue
            pages.append(page)
    pages.sort(key=lambda p: p.src)
    return pages, problems


# ------------------------------------------------------------------- facts

class Unwired:
    """A registry that knows nothing: every workflows: or activities: reference fails."""

    def workflows(self):
        return None

    def activities(self):
        return None


# Where GoRegistry reads names. The alias is the qualifier the Register
# functions' constants use (outbox.SealKind, workerguard.DirectiveWorkflow).
GO_PACKAGES = {
    "outbox": "internal/outbox",
    "workerguard": "internal/workerguard",
    "seal": "internal/audit/seal",
    "datesweep": "internal/datesweep",
    "runcheck": "internal/runcheck",
    "interp": "internal/workflow/interp",
    "backfill": "internal/fieldindex/backfill",
    "fieldindex": "internal/fieldindex",
    "schemabackfill": "internal/schemabackfill",
    "adkhost": "internal/ai/agent/adkhost",
}
# The closed kind list: notOwnEntryPointStart's array of {kind, Enqueue* entry point}.
GO_KIND_FILE = "internal/outbox/outbox.go"
GO_KIND_ROW = re.compile(r'\{\s*([A-Za-z_][\w.]*)\s*,\s*"(Enqueue\w+)"\s*\}')
# The functions cmd/nava-worker registers through: (package, signature, what it registers).
GO_REGISTER_FUNCS = [
    ("seal", "func RegisterWorkflow(", "workflow"),
    ("seal", "func (a *Activities) Register(", "activity"),
    ("datesweep", "func RegisterWorkflow(", "workflow"),
    ("datesweep", "func (a *Activities) Register(", "activity"),
    ("runcheck", "func (a *Activities) Register(", "activity"),
    ("runcheck", "func RegisterWorkflow(", "workflow"),
    ("interp", "func RegisterWorkflow(", "workflow"),
    ("interp", "func (a *Activities) Register(", "activity"),
    ("workerguard", "func (a *Activities) Register(", "activity"),
    ("backfill", "func RegisterWorkflow(", "workflow"),
    ("backfill", "func (a *Activities) Register(", "activity"),
    ("schemabackfill", "func (w *Workflow) Register(", "workflow"),
    ("schemabackfill", "func (a *Activities) Register(", "activity"),
    ("adkhost", "func (h *Host) RegisterWorkflow(", "workflow"),
    ("adkhost", "func (h *Host) Register(", "activity"),
]
# Workflow types that no outbox kind starts directly, with how they start
# (TICK-745). Every other registered type must be a kind of GO_KIND_FILE. The
# relay signal-with-starts the field-index coordinator for a
# field_index.backfill, field_index.remove, field_index.promote or
# field_index.demote row, which are outbox kinds but not workflow types, and
# only the coordinator starts the backfill, the removal, the promotion and
# the demotion, as children (PLAN-007 D-7-12, TICK-750, TICK-1220,
# temporal-server/authz childOnlyWorkflowTypes). An entry that no
# RegisterWorkflow registers fails the build, so the list cannot go stale.
GO_NON_KIND_WORKFLOWS = {
    "field_index.coordinator": "the relay's SignalWithStart of a field_index.backfill or field_index.remove outbox row",
    "field_index.backfill.run": "a child of field_index.coordinator only",
    "field_index.remove.run": "a child of field_index.coordinator only",
    "field_index.promote.run": "a child of field_index.coordinator only (a field_index.promote outbox row)",
    "field_index.demote.run": "a child of field_index.coordinator only (a field_index.demote outbox row)",
    "nava.agent": "a child of nava.interpreter only, one for each AI step a run reaches",
}
# The worker's package main, scanned so no registration bypasses GO_REGISTER_FUNCS.
GO_WORKER_DIR = "cmd/nava-worker"
GO_WORKER_CALL = re.compile(r"(\(&[\w.]+\{[^{}]*\}\)|[A-Za-z_][\w.]*)\.(Register|RegisterWorkflow)\(\s*\w+\s*\)")


def worker_receiver_package(text, pos, recv):
    """The package alias and type of a Register call's receiver: (&pkg.T{...}),
    or a variable declared as `name *pkg.T`, `name := &pkg.T{` or
    `name := pkg.T{` in the enclosing function, T Activities, Workflow or Host
    (TICK-920: a workflow with settings registers through its own Register).
    (None, None) if it cannot tell."""
    m = re.match(r"^\(&(\w+)\.(Activities|Workflow|Host)\{", recv)
    if m:
        return m.group(1), m.group(2)
    if not re.match(r"^\w+$", recv):
        return None, None
    start = text.rfind("\nfunc ", 0, pos)
    scope = text[start if start >= 0 else 0:pos]
    m = (re.search(r"\b%s\s+\*?(\w+)\.(Activities|Workflow|Host)\b" % re.escape(recv), scope)
         or re.search(r"\b%s\s*:?=\s*&?(\w+)\.(Activities|Workflow|Host)\{" % re.escape(recv), scope))
    return (m.group(1), m.group(2)) if m else (None, None)


GO_REGISTER_CALL = re.compile(
    r"Register(Workflow|Activity)WithOptions\(\s*[\w.]+\s*,\s*\w+\.RegisterOptions\{\s*Name:\s*([^},]+?)\s*,?\s*\}\s*\)")
GO_CONST_IN_BLOCK = re.compile(r"^\s*([A-Za-z_]\w*)(?:\s+[\w.]+)?\s*=\s*(.+?)\s*(?://.*)?$")
GO_CONST_SINGLE = re.compile(r"^const\s+([A-Za-z_]\w*)(?:\s+[\w.]+)?\s*=\s*(.+?)\s*(?://.*)?$")
GO_STRING = re.compile(r'^"((?:[^"\\]|\\.)*)"$|^`([^`]*)`$')


class GoRegistry:
    """The workflow and activity names, parsed from the Go source with the
    standard library (TICK-727: docs only, no Go code is added or run).

    workflows() is the closed kind list in internal/outbox/outbox.go (each kind
    with the Enqueue* function that alone may start it), plus the types of
    GO_NON_KIND_WORKFLOWS, which another workflow or the relay starts. activities() is every
    name the Register functions of seal, interp, workerguard and backfill register. Each
    name is resolved through the packages' const declarations, so it is the
    string the worker registers. load() fails when it finds nothing, when a
    name does not resolve, or when a registered workflow type is not a kind (or
    a kind is registered by no RegisterWorkflow), so a parser that drifted from
    the code cannot pass silently. Which build registers what is decided in
    package main; the pages carry it as build: front matter."""

    def __init__(self, root):
        self.root = root
        self.kinds = {}  # kind -> the Enqueue* function that alone may start it
        self._consts = {}
        self._workflows = None
        self._activities = None

    def workflows(self):
        return self._workflows

    def activities(self):
        return self._activities

    def _files(self, alias):
        rel = GO_PACKAGES[alias]
        d = os.path.join(self.root, *rel.split("/"))
        if not os.path.isdir(d):
            raise ValueError("workflow registry: %s is not a directory" % rel)
        return [(rel + "/" + name, read_text(os.path.join(d, name)))
                for name in sorted(os.listdir(d)) if name.endswith(".go") and not name.endswith("_test.go")]

    def _const_table(self, alias):
        if alias not in self._consts:
            table, block = {}, False
            for _rel, text in self._files(alias):
                for line in text.split("\n"):
                    if re.match(r"^const\s*\(\s*$", line):
                        block = True
                        continue
                    if block and line.strip() == ")":
                        block = False
                        continue
                    m = GO_CONST_IN_BLOCK.match(line) if block else GO_CONST_SINGLE.match(line)
                    if m:
                        table[m.group(1)] = m.group(2)
            self._consts[alias] = table
        return self._consts[alias]

    def resolve(self, alias, expr, depth=0):
        """The string value of a Go constant expression in package alias:
        string literals and constants (Name or pkg.Name) joined with +."""
        if depth > 10:
            raise ValueError("workflow registry: %s: constant chain too deep at %r" % (GO_PACKAGES[alias], expr))
        out = []
        for term in expr.split("+"):
            term = term.strip()
            m = GO_STRING.match(term)
            if m:
                out.append(m.group(2) if m.group(1) is None else json.loads('"%s"' % m.group(1)))
                continue
            pkg, _, name = term.rpartition(".")
            pkg = pkg or alias
            if pkg not in GO_PACKAGES or not re.match(r"^[A-Za-z_]\w*$", name):
                raise ValueError("workflow registry: %s: cannot resolve %r" % (GO_PACKAGES[alias], term))
            value = self._const_table(pkg).get(name)
            if value is None:
                raise ValueError("workflow registry: %s has no constant %s" % (GO_PACKAGES[pkg], name))
            out.append(self.resolve(pkg, value, depth + 1))
        return "".join(out)

    def _register_body(self, alias, sig):
        for rel, text in self._files(alias):
            i = text.find("\n" + sig)
            if i < 0:
                continue
            end = text.find("\n}", i)
            if end < 0:
                raise ValueError("workflow registry: %s: %s...) has no closing brace" % (rel, sig))
            return rel, text[i:end]
        raise ValueError("workflow registry: %s has no %s...) function" % (GO_PACKAGES[alias], sig))

    def check_worker_calls(self):
        """Every .Register(w) / RegisterWorkflow(w) call in the worker's package
        main must go through a function of GO_REGISTER_FUNCS, so a registration
        added there cannot bypass the parsed names. Returns the problems."""
        known = {(alias, what) for alias, _sig, what in GO_REGISTER_FUNCS}
        d = os.path.join(self.root, *GO_WORKER_DIR.split("/"))
        if not os.path.isdir(d):
            return ["workflow registry: %s is not a directory" % GO_WORKER_DIR]
        problems, found = [], 0
        for name in sorted(os.listdir(d)):
            if not name.endswith(".go") or name.endswith("_test.go"):
                continue
            rel = GO_WORKER_DIR + "/" + name
            text = read_text(os.path.join(d, name))
            for m in GO_WORKER_CALL.finditer(text):
                found += 1
                line = text.count("\n", 0, m.start()) + 1
                recv, fn = m.group(1), m.group(2)
                where = "%s:%d: %s.%s(...)" % (rel, line, recv, fn)
                if fn == "RegisterWorkflow":
                    # A package's function, or the method of a Host.
                    pkg, typ = worker_receiver_package(text, m.start(), recv)
                    key = (pkg if typ == "Host" else recv, "workflow")
                else:
                    pkg, typ = worker_receiver_package(text, m.start(), recv)
                    if pkg is None:
                        problems.append("workflow registry: %s: cannot tell the receiver's type; register through "
                                        "a function the handbook build parses" % where)
                        continue
                    key = (pkg, "workflow" if typ == "Workflow" else "activity")
                if key not in known:
                    problems.append("workflow registry: %s is not one of the Register functions the handbook build "
                                    "parses (GO_REGISTER_FUNCS)" % where)
        if not found:
            problems.append("workflow registry: %s: no .Register(w) or RegisterWorkflow(w) call found; "
                            "the parser no longer matches the code" % GO_WORKER_DIR)
        return problems

    def load(self):
        rel = GO_KIND_FILE
        try:
            text = read_text(os.path.join(self.root, *rel.split("/")))
        except OSError:
            raise ValueError("workflow registry: %s is missing" % rel)
        for ident, via in GO_KIND_ROW.findall(text):
            self.kinds[self.resolve("outbox", ident)] = via
        if not self.kinds:
            raise ValueError('workflow registry: %s: no {Kind, "Enqueue..."} rows found; '
                             "the parser no longer matches the code" % rel)
        registered = {"workflow": set(), "activity": set()}
        for alias, sig, what in GO_REGISTER_FUNCS:
            frel, body = self._register_body(alias, sig)
            calls = GO_REGISTER_CALL.findall(body)
            if not calls:
                raise ValueError("workflow registry: %s: %s...) registers nothing the parser can read" % (frel, sig))
            for kind, expr in calls:
                if kind.lower() != what:
                    raise ValueError("workflow registry: %s: %s...) registers a %s" % (frel, sig, kind.lower()))
                registered[what].add(self.resolve(alias, expr))
        problems = self.check_worker_calls()
        for wf in sorted(registered["workflow"] - set(self.kinds) - set(GO_NON_KIND_WORKFLOWS)):
            problems.append("workflow registry: workflow type %r is registered but is not a kind in %s" % (wf, rel))
        for wf in sorted(set(GO_NON_KIND_WORKFLOWS) - registered["workflow"]):
            problems.append("workflow registry: GO_NON_KIND_WORKFLOWS lists %r, which no RegisterWorkflow registers" % wf)
        for k in sorted(set(self.kinds) - registered["workflow"]):
            problems.append("workflow registry: kind %r is registered by no RegisterWorkflow" % k)
        if problems:
            raise ValueError("\n".join(problems))
        self._workflows = sorted(set(self.kinds) | set(GO_NON_KIND_WORKFLOWS))
        self._activities = sorted(registered["activity"])


def valid_date(d):
    try:
        return isinstance(d, str) and bool(DATE_RE.match(d)) and bool(datetime.date.fromisoformat(d))
    except ValueError:
        return False


class Facts:
    def __init__(self, root, registry, only=None):
        """only: names of the loaders to run, in order; every loader when None."""
        self.root = root
        self.registry = registry
        self.adrs, self.adr_list = {}, []
        self.stories, self.story_list, self.unassigned = {}, [], []
        self.operations, self.op_list = {}, []
        self.tables, self.table_list = {}, []
        self.areas = {}
        self.area_of = {}
        self.grants, self.audited = None, None
        self.data_notes = {}
        self.invariants = {}
        self.tests = set()
        self.completeness = None
        self.problems = []
        for load in only or ("load_adrs", "load_stories", "load_completeness", "load_operations",
                             "load_schema", "load_db_manifests", "load_data_notes",
                             "load_invariants", "load_tests", "load_registry"):
            try:
                getattr(self, load)()
            except (OSError, ValueError) as e:
                self.problems.append(str(e))

    def path(self, *parts):
        return os.path.join(self.root, *parts)

    def load_registry(self):
        load = getattr(self.registry, "load", None)
        if load is not None:
            load()

    # ADRs: file records plus inline "### E1" headings under "## Errata".
    def load_adrs(self):
        d = self.path("docs", "adr")
        name_re = re.compile(r"^(ADR-\d{3}(?:-[AE]\d+)?)-.+\.md$")
        errs = []
        for name in sorted(os.listdir(d)):
            full = os.path.join(d, name)
            m = name_re.match(name)
            if not os.path.isfile(full) or not m or name.endswith("-explained.md"):
                continue
            rel = "docs/adr/" + name
            try:
                head, body = split_front_matter(read_text(full))
            except ValueError as e:
                errs.append("%s: %s" % (rel, e))
                continue
            meta = adr_meta(head)
            ident = meta.get("id") or m.group(1)
            if ident != m.group(1):
                errs.append("%s: front matter id %r differs from the file name's %r" % (rel, ident, m.group(1)))
                continue
            if not meta.get("status", "").strip():
                errs.append("%s: ADR record %s has no status" % (rel, ident))
                continue
            rec = {"id": ident, "title": meta.get("title", ""), "status": short_status(meta["status"]),
                   "date": meta.get("date", ""), "path": rel}
            self.adrs[ident] = rec
            for inl in inline_records(ident, rel, rec, body):
                if inl["id"] in self.adrs:
                    errs.append("%s: inline record %s duplicates another record" % (rel, inl["id"]))
                else:
                    self.adrs[inl["id"]] = inl
        self.adr_list = [self.adrs[k] for k in sorted(self.adrs)]
        if errs:
            raise ValueError("\n".join(errs))

    def load_completeness(self):
        if os.path.exists(self.path(*COMPLETENESS.split("/"))):
            self.completeness = load_completeness(self)

    def find_story(self, ref):
        """The stories.yaml entry a reference names, by its id (S37) or its issue (TICK-1330), else None."""
        return self.stories.get(ref) or next((s for s in self.story_list if s.get("issue") == ref), None)

    def is_delivered(self, ref):
        s = self.find_story(ref)
        return s is not None and s["status"] == "delivered"

    def load_stories(self):
        p = self.path(HANDBOOK, "src", "stories", "stories.yaml")
        if not os.path.exists(p):
            return
        try:
            doc = parse_yaml(read_text(p))
        except ValueError as e:
            raise ValueError("stories.yaml: %s" % e)
        if not isinstance(doc, dict) or set(doc) - {"stories", "unassigned"}:
            raise ValueError("stories.yaml: the only top-level keys are stories and unassigned")
        items = doc.get("stories", [])
        if items == "":
            items = []
        allowed = {"id", "issue", "title", "status", "verdict", "date", "verdict_comment", "bruno", "evidence"}
        errs = []

        def repo_path(what, rel):
            if not isinstance(rel, str) or not rel or os.path.isabs(rel) or ".." in rel.split("/"):
                errs.append("stories.yaml: %s %r is not a path inside the repository" % (what, rel))
            elif not os.path.exists(self.path(*rel.split("/"))):
                errs.append("stories.yaml: %s %r does not exist" % (what, rel))

        for s in items:
            if not isinstance(s, dict):
                errs.append("stories.yaml: an entry is not a mapping")
                continue
            unknown = set(s) - allowed
            sid = s.get("id", "")
            if unknown:
                errs.append("stories.yaml: story %s has unknown keys %s" % (sid, sorted(unknown)))
            elif not sid:
                errs.append("stories.yaml: an entry has no id")
            elif sid in self.stories:
                errs.append("stories.yaml: duplicate story %s" % sid)
            elif s.get("status") not in ("delivered", "withdrawn", "in-progress", "planned"):
                errs.append("stories.yaml: story %s has status %r, want delivered, withdrawn, in-progress or planned" % (sid, s.get("status")))
            else:
                self.stories[sid] = s
                self.story_list.append(s)
                evidence = s.get("evidence", []) or []
                bruno = s.get("bruno", []) or []
                if isinstance(evidence, str):
                    evidence = [evidence]
                if isinstance(bruno, str):
                    bruno = [bruno]
                if not isinstance(evidence, list) or any(not isinstance(x, str) for x in evidence):
                    errs.append("stories.yaml: story %s evidence must be a list of repo paths" % sid)
                    evidence = []
                if not isinstance(bruno, list) or any(not isinstance(x, str) for x in bruno):
                    errs.append("stories.yaml: story %s bruno must be a list of folder names" % sid)
                    bruno = []
                s["evidence"], s["bruno"] = evidence, bruno
                for ev in evidence:
                    repo_path("story %s evidence" % sid, ev)
                for br in bruno:
                    if not br or "/" in br or br.startswith("."):
                        errs.append("stories.yaml: story %s bruno %r is not a folder name" % (sid, br))
                    elif not os.path.isdir(self.path("docs", "acceptance", "guide", "bruno", br)):
                        errs.append("stories.yaml: story %s bruno folder %r does not exist under docs/acceptance/guide/bruno" % (sid, br))
                if s["status"] in ("delivered", "withdrawn"):
                    if not s.get("verdict"):
                        errs.append("stories.yaml: %s story %s needs a verdict" % (s["status"], sid))
                    if not evidence:
                        errs.append("stories.yaml: %s story %s needs at least one evidence path" % (s["status"], sid))
                    if not valid_date(s.get("date", "")):
                        errs.append("stories.yaml: %s story %s needs an ISO date (YYYY-MM-DD)" % (s["status"], sid))
                elif s.get("date") and not valid_date(s["date"]):
                    errs.append("stories.yaml: story %s date %r is not an ISO date" % (sid, s["date"]))
        un = doc.get("unassigned", [])
        if un == "":
            un = []
        if not isinstance(un, list):
            errs.append("stories.yaml: unassigned must be a list of {path, reason}")
            un = []
        for u in un:
            if not isinstance(u, dict) or set(u) - {"path", "reason"}:
                errs.append("stories.yaml: an unassigned entry must be {path, reason}")
                continue
            if not u.get("reason"):
                errs.append("stories.yaml: unassigned %r needs a reason" % u.get("path", ""))
            repo_path("unassigned path", u.get("path", ""))
        self.unassigned = [u for u in un if isinstance(u, dict)]
        if errs:
            raise ValueError("\n".join(errs))

    # OpenAPI: the bundle is generated (tools/openapibundle), so its layout is fixed:
    # paths at two spaces, methods at four, operation keys at six.
    def load_operations(self):
        lines = read_text(self.path("api", "openapi.bundled.yaml")).split("\n")
        in_paths, path, op, in_resp = False, None, None, False
        methods = ("get", "put", "post", "delete", "patch", "head", "options")

        def finish():
            if op and op.get("id"):
                op["responses"].sort()
                self.operations[op["id"]] = op
                self.op_list.append(op)

        for line in lines:
            if line.startswith("paths:"):
                in_paths = True
                continue
            if not in_paths:
                continue
            if line and not line.startswith(" "):
                break
            m = re.match(r"^  (\S.*?):\s*$", line)
            if m:
                finish()
                op, in_resp = None, False
                path = _unquote(m.group(1))
                continue
            m = re.match(r"^    (%s):\s*$" % "|".join(methods), line)
            if m:
                finish()
                op = {"id": "", "method": m.group(1).upper(), "path": path, "tag": path_tag(path),
                      "summary": "", "responses": []}
                in_resp = False
                continue
            if op is None:
                continue
            m = re.match(r"^      operationId:\s*(.+?)\s*$", line)
            if m:
                op["id"] = _unquote(m.group(1))
                continue
            m = re.match(r"^      summary:\s*(.*?)\s*$", line)
            if m:
                op["summary"] = _unquote(m.group(1))
                continue
            if re.match(r"^      responses:\s*$", line):
                in_resp = True
                continue
            if in_resp:
                m = re.match(r"^        [\"']?([0-9A-Za-z]+)[\"']?:", line)
                if m:
                    op["responses"].append(m.group(1))
                elif line.strip() and not line.startswith("         ") and not line.startswith("        "):
                    in_resp = False
        finish()
        self.op_list.sort(key=lambda o: (o["path"], o["method"]))

    def load_schema(self):
        d = self.path(HANDBOOK, "src", "database")
        p = os.path.join(d, "schema.json")
        if not os.path.exists(p):
            raise ValueError("docs/handbook/src/database/schema.json: missing (a stub "
                             '{"version": 1, "tables": []} is accepted until TICK-733 lands)')
        try:
            doc = json.loads(read_text(p))
        except ValueError as e:
            raise ValueError("schema.json: %s" % e)
        if doc.get("version") != 1:
            raise ValueError("schema.json: version %r, this generator reads version 1" % doc.get("version"))
        for n, t in enumerate(doc.get("tables", [])):
            if not isinstance(t, dict) or not t.get("name"):
                raise ValueError("schema.json: tables[%d] has no name" % n)
            self.tables[t["name"]] = t
            self.table_list.append(t)
        self.table_list.sort(key=lambda t: t["name"])
        ap = os.path.join(d, "areas.yaml")
        if not os.path.exists(ap):
            return
        try:
            areas = parse_yaml(read_text(ap))
        except ValueError as e:
            raise ValueError("areas.yaml: %s" % e)
        errs = []
        for a, names in (areas or {}).items():
            if not isinstance(names, list):
                errs.append("areas.yaml: area %s must be a list of table names" % a)
                continue
            self.areas[a] = names
            for n in names:
                if n not in self.tables:
                    errs.append("areas.yaml: area %s names table %r, which is not in schema.json" % (a, n))
                elif n in self.area_of:
                    errs.append("areas.yaml: table %s is in area %s and area %s; a table belongs to exactly one"
                                % (n, self.area_of[n], a))
                else:
                    self.area_of[n] = a
        # TICK-729: a new table cannot drift into the schema without an area.
        for t in self.table_list:
            if t["name"] not in self.area_of:
                errs.append("areas.yaml: table %s (schema.json) is in no area; add it to "
                            "docs/handbook/src/database/areas.yaml" % t["name"])
        if errs:
            raise ValueError("\n".join(sorted(errs)))

    def load_db_manifests(self):
        """db/grants.yaml and db/audited-tables.yaml, when the repository has them."""
        for attr, rel in (("grants", "db/grants.yaml"), ("audited", "db/audited-tables.yaml")):
            p = self.path(*rel.split("/"))
            if not os.path.exists(p):
                continue
            try:
                setattr(self, attr, parse_yaml(read_text(p)))
            except ValueError as e:
                raise ValueError("%s: %s" % (rel, e))

    def load_data_notes(self):
        """docs/data/*.md: index name -> the design notes that name it."""
        d = self.path("docs", "data")
        if not os.path.isdir(d):
            return
        texts = {}
        for name in sorted(os.listdir(d)):
            if name.endswith(".md"):
                texts["docs/data/" + name] = read_text(os.path.join(d, name))
        for t in self.table_list:
            for i in t.get("indexes", []):
                pat = re.compile(r"(?<![\w])" + re.escape(i["name"]) + r"(?![\w])")
                hits = [rel for rel, text in texts.items() if pat.search(text)]
                if hits:
                    self.data_notes[i["name"]] = hits

    def load_invariants(self):
        text = read_text(self.path("docs", "adr", "ADR-001-platform-blueprint.md"))
        inside = False
        row = re.compile(r"^\|\s*\*\*(I\d+)\*\*\s*\|\s*\*\*([^*]+)\*\*")
        for line in text.split("\n"):
            if line.startswith("## "):
                inside = line.startswith("## 1.")
                continue
            m = row.match(line) if inside else None
            if m:
                self.invariants[m.group(1)] = m.group(2).strip().rstrip(".")
        if not self.invariants:
            raise ValueError("ADR-001 section 1: no invariant rows (| **I1** | **Name.** ...) found")

    def load_tests(self):
        decl = re.compile(r"^func (Test|Benchmark|Fuzz|Example)\w*\(", re.M)
        name = re.compile(r"^func (\w+)\(", re.M)
        for dirpath, dirs, files in os.walk(self.root):
            dirs[:] = [x for x in dirs if x not in (".git", "node_modules", "vendor", "scratch")]
            rel = os.path.relpath(dirpath, self.root).replace(os.sep, "/")
            for f in files:
                if not f.endswith("_test.go"):
                    continue
                try:
                    with open(os.path.join(dirpath, f), "rb") as fh:
                        text = fh.read().decode("utf-8", "replace")
                except OSError:
                    continue
                for m in decl.finditer(text):
                    n = name.match(text, m.start()).group(1)
                    self.tests.add(n)
                    self.tests.add(rel + "." + n)


def path_tag(p):
    """The spec carries no tags, so the first path segment after /api/v1/ is the tag."""
    p = p[len("/api/v1/"):] if p.startswith("/api/v1/") else p
    return p.lstrip("/").split("/")[0]


def adr_meta(head):
    out = {}
    for line in head.split("\n"):
        m = re.match(r"^([a-z_]+):[ \t]*(.*)$", line)
        if m:
            v = m.group(2).strip()
            if len(v) >= 2 and v[0] in "\"'" and v[-1] == v[0]:
                v = v[1:-1]
            out[m.group(1)] = v
    return out


def short_status(s):
    s = s.strip()
    i = s.find(" (")
    return (s[:i] if i > 0 else s).strip()


def inline_records(parent, rel, parent_rec, body):
    """### E1 (date): title headings under ## Errata or ## Amendments. An inline
    record without a Status: line of its own shows its parent's status."""
    out, section, cur, text = [], False, None, []

    def flush():
        nonlocal cur, text
        if cur is not None:
            m = re.search(r"(?im)^\**\s*status\s*:\**\s*([A-Za-z][A-Za-z -]*[A-Za-z])", "\n".join(text))
            if m:
                cur["status"] = short_status(m.group(1))
            out.append(cur)
        cur, text = None, []

    for line in body.split("\n"):
        if line.startswith("## "):
            flush()
            section = line[3:].strip() in ("Errata", "Amendments")
        elif section and line.startswith("### "):
            flush()
            m = re.match(r"^###\s+([AE]\d+)\b\s*(?:\(([^)]*)\))?\s*:?\s*(.*)$", line)
            if m:
                cur = {"id": parent + "-" + m.group(1), "title": m.group(3).strip(), "date": m.group(2) or "",
                       "path": rel, "status": parent_rec["status"] + " (inherited)"}
        elif cur is not None:
            text.append(line)
    flush()
    return out


# -------------------------------------------------------------- references

def check_refs(f, p):
    out = []
    fm = p.front

    def bad(kind, ref, why):
        out.append("%s: %s %r %s" % (p.src, kind, ref, why))

    for r in fm["adrs"]:
        if r not in f.adrs:
            bad("adrs", r, "is not an ADR, amendment or erratum under docs/adr")
    for r in fm["stories"]:
        if r not in f.stories:
            bad("stories", r, "is not in docs/handbook/src/stories/stories.yaml")
    for r in fm["operations"]:
        if r not in f.operations:
            bad("operations", r, "is not an operationId in api/openapi.bundled.yaml")
    for r in fm["tables"]:
        if r not in f.tables:
            bad("tables", r, "is not a table in docs/handbook/src/database/schema.json")
    for kind, getter in (("workflows", f.registry.workflows), ("activities", f.registry.activities)):
        refs = fm[kind]
        if not refs:
            continue
        names = getter()
        for r in refs:
            if names is None:
                bad(kind, r, "cannot be checked: the workflow registry did not load")
            elif r not in names:
                bad(kind, r, "is not in the registry")
    for r in fm["tests"]:
        if r not in f.tests:
            bad("tests", r, "is not a Test, Benchmark, Fuzz or Example function in any _test.go file")
    for r in fm["packages"]:
        if not r or os.path.isabs(r) or ".." in r.split("/"):
            bad("packages", r, "is not a path inside the repository")
        elif not os.path.isdir(f.path(*r.split("/"))):
            bad("packages", r, "is not a directory in the repository")
    for r in fm["invariants"]:
        if r not in f.invariants:
            bad("invariants", r, "is not an invariant of the ADR-001 section 1 table")
    for r in fm["evidence"]:
        check_path(f, r, "evidence", bad)
    for r in fm["sources"]:
        m = SOURCE_LINES.match(r)
        if m:
            check_source_lines(f, r, m.group(1), m.group(2), bad)
            continue
        r2 = r[:-3] if r.endswith("...") else r
        check_path(f, r2.rstrip("/"), "sources", bad)
    if fm["normative"]:
        check_path(f, fm["normative"], "normative", bad)
    return out


# A source with lines: path:N, path:N-M or path:N,M,... . The build checks the
# file exists and has those lines; a reviewer checks what they say against the
# footer sha (numbers quoted by hand, TICK-727).
SOURCE_LINES = re.compile(r"^([^:]+):(\d+(?:-\d+)?(?:,\d+(?:-\d+)?)*)$")


def check_source_lines(f, ref, path, spec, bad):
    check_path(f, path, "sources", bad)
    full = f.path(*path.split("/")) if path and not os.path.isabs(path) and ".." not in path.split("/") else ""
    if not full or not os.path.isfile(full):
        return
    count = read_text(full).count("\n") + 1
    for part in spec.split(","):
        lo, _, hi = part.partition("-")
        lo, hi = int(lo), int(hi or lo)
        if lo < 1 or hi < lo or hi > count:
            bad("sources", ref, "names line %s, but %s has %d lines" % (part, path, count))
            return


def check_path(f, r, kind, bad):
    if not r or os.path.isabs(r) or ".." in r.split("/"):
        bad(kind, r, "is not a path inside the repository")
    elif not os.path.exists(f.path(*r.split("/"))):
        bad(kind, r, "does not exist in the repository")


def backlinks(p, pages):
    kinds = [("Table", "tables"), ("Workflow", "workflows"), ("Story", "stories"),
             ("ADR", "adrs"), ("Operation", "operations"), ("Invariant", "invariants")]
    out = []
    for label, key in kinds:
        for name in sorted(p.front[key]):
            others = [q for q in pages if q is not p and name in q.front[key]]
            if others:
                out.append(("%s %s" % (label, name), others))
    return out


# ------------------------------------------------------------ gen: blocks

GEN_LINE = re.compile(r"^<!--\s*gen:([a-z-]+)((?:\s+[a-z]+=\S+)*)\s*-->\s*$")


def expand_gen(f, body):
    problems, out, fenced = [], [], False
    for line in body.split("\n"):
        if line.startswith("```"):
            fenced = not fenced
        if fenced or not line.strip().startswith("<!-- gen:"):
            out.append(line)
            continue
        m = GEN_LINE.match(line.strip())
        if not m:
            problems.append("malformed generated block %r" % line.strip())
            continue
        args = dict(kv.partition("=")[::2] for kv in m.group(2).split())
        try:
            out.append(gen_block(f, m.group(1), args))
        except ValueError as e:
            problems.append("gen:%s: %s" % (m.group(1), e))
    return "\n".join(out), problems


def gen_block(f, kind, args):
    allow = {"operations": ("tag", "ids"), "tables": ("area",), "er": ("area",),
             "migrations": (), "adr-index": (), "budgets": (),
             "areas": (), "rls": (), "grants": (), "audited": (), "stories": (), "benchmarks": (),
             "completeness": (), "accepted-risks": ("ids",)}
    if kind not in allow:
        raise ValueError("unknown block kind")
    for k in args:
        if k not in allow[kind]:
            raise ValueError("unknown argument %r" % k)
    if kind == "operations":
        return gen_operations(f, args)
    if kind == "tables":
        return gen_tables(f, args.get("area", ""))
    if kind == "er":
        return gen_er(f, args.get("area", ""))
    if kind == "migrations":
        return gen_migrations(f)
    if kind == "areas":
        return gen_areas(f)
    if kind == "rls":
        return gen_rls(f)
    if kind == "grants":
        return gen_grants(f)
    if kind == "audited":
        return gen_audited(f)
    if kind == "adr-index":
        return gen_adr_index(f)
    if kind == "stories":
        return gen_stories(f)
    if kind == "completeness":
        return gen_completeness(f)
    if kind == "benchmarks":
        return gen_benchmarks(f)
    if kind == "accepted-risks":
        return gen_accepted_risks(f, args.get("ids", ""))
    return gen_budgets(f)


def cell(s):
    return str(s).replace("\r", "").replace("\n", " ").replace("|", "\\|").strip()


def gen_operations(f, args):
    tag, ids = args.get("tag", ""), args.get("ids", "")
    if tag and ids:
        raise ValueError("give tag or ids, not both")
    if tag:
        ops = [o for o in f.op_list if o["tag"] == tag]
        if not ops:
            raise ValueError("no operation has tag %r" % tag)
    elif ids:
        ops = []
        for i in ids.split(","):
            if i not in f.operations:
                raise ValueError("operationId %r is not in api/openapi.bundled.yaml" % i)
            ops.append(f.operations[i])
    else:
        raise ValueError("needs tag=<tag> or ids=a,b")
    rows = ["| Operation | Method and path | Summary | Responses |", "|---|---|---|---|"]
    for o in ops:
        rows.append("| `%s` | `%s %s` | %s | %s |" % (o["id"], o["method"], cell(o["path"]), cell(o["summary"]),
                                                      ", ".join(o["responses"])))
    return "\n".join(rows) + "\n"


def area_tables(f, area):
    if not area:
        raise ValueError("needs area=<area>")
    if area not in f.areas:
        raise ValueError("area %r is not in docs/handbook/src/database/areas.yaml" % area)
    return [f.tables[n] for n in sorted(f.areas[area])]


def md_list(items):
    return ", ".join("`%s`" % i for i in items) if items else "none"


def code_or_dash(s):
    return "-" if not str(s).strip() else "`%s`" % cell(s).replace("`", "'")


def mm_type(t):
    return re.sub(r"[^A-Za-z0-9_]", "_", t).strip("_") or "type"


def tenant_pred(col):
    """The deparsed tenant predicate; must equal catalog.TenantPred (internal/db/catalog/policy.go)."""
    return "(" + col + " = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)"


def tenant_key(table):
    return "id" if table == "tenants" else "tenant_id"


def policy_class(table, p):
    """canonical: exactly the tenant predicate on every clause its command uses (catalog.testsTenant).
    pinned: the tenant predicate plus a further condition (catalog.PinnedTenantPolicies).
    allow-list: no tenant test at all (catalog.AllowList)."""
    want = tenant_pred(tenant_key(table))
    cmd, using, check = p.get("command", ""), p.get("using", ""), p.get("check", "")
    if p.get("permissive", True):
        if cmd in ("SELECT", "DELETE") and using == want and check == "":
            return "canonical"
        if cmd == "INSERT" and using == "" and check == want:
            return "canonical"
        if cmd == "UPDATE" and using == want and check == want:
            return "canonical"
    if want in using or want in check:
        return "pinned"
    return "allow-list"


def area_link(f, table, here):
    a = f.area_of.get(table, "")
    if not a or a == here:
        return "`%s`" % table
    return "`%s` ([%s](../database/%s.md))" % (table, a, a)


def grants_by_table(f):
    """table -> [(role, privilege, columns)] from db/grants.yaml."""
    out = {}
    roles = (f.grants or {}).get("roles", {}) or {}
    for role in sorted(roles):
        for table, privs in sorted(((roles[role] or {}).get("tables", {}) or {}).items()):
            for priv in ("SELECT", "INSERT", "UPDATE", "DELETE"):
                if priv in (privs or {}):
                    out.setdefault(table, []).append((role, priv, privs[priv] or []))
    return out


def audit_status(f, table):
    if not f.audited:
        return ""
    if table in (f.audited.get("audited") or {}):
        a = f.audited["audited"][table]
        st = "audited (subject `%s`, writers %s)" % (cell(a.get("subject_type", "")), md_list(a.get("writer_roles", [])))
        d = (f.audited.get("derived") or {}).get(table)
        if d:
            # TICK-1225: derived columns (TICK-1216) are updatable with no audit entry.
            st += "; derived, not audited: %s" % md_list(d.get("columns", []))
        return st
    if table in (f.audited.get("exempt") or {}):
        return "exempt from the audit log: %s" % cell((f.audited["exempt"][table] or {}).get("reason", "")).rstrip(".")
    return ""


def notes_for(f, index):
    links = []
    for rel in f.data_notes.get(index, []):
        links.append("[%s](../../../%s)" % (rel.rsplit("/", 1)[-1][:-3], rel[len("docs/"):]))
    return ", ".join(links) if links else "-"


def gen_tables(f, area):
    out = []
    by_table = grants_by_table(f)
    for t in area_tables(f, area):
        out.append("#### `%s`\n" % t["name"])
        kind = t.get("kind", "")
        if t.get("partition_of"):
            kind += " of " + t["partition_of"]
        rls = t.get("rls", {})
        part = ""
        if t.get("partition_by"):
            part += " Partitioned by `%s`." % cell(t["partition_by"]).replace("`", "'")
        if t.get("partition_bound"):
            part += " Partition bound: `%s`." % cell(t["partition_bound"]).replace("`", "'")
        out.append("Kind: %s. Row-level security: enabled %s, forced %s. Primary key: %s.%s\n" % (
            cell(kind), str(bool(rls.get("enabled"))).lower(), str(bool(rls.get("forced"))).lower(),
            md_list(t.get("primary_key", [])), part))
        status = audit_status(f, t["name"])
        if status:
            out.append("Audit: %s.\n" % status)
        out.append("| Column | Type | Null | Default |\n|---|---|---|---|")
        for c in t.get("columns", []):
            out.append("| `%s` | `%s` | %s | %s |" % (c["name"], cell(c["type"]), "yes" if c.get("nullable") else "no",
                                                      code_or_dash(c.get("default", ""))))
        out.append("")
        if t.get("foreign_keys"):
            out.append("| Foreign key | Columns | References | On delete |\n|---|---|---|---|")
            for fk in t["foreign_keys"]:
                out.append("| `%s` | %s | %s (%s) | %s |" % (fk["name"], md_list(fk.get("columns", [])),
                                                           area_link(f, fk["ref_table"], area),
                                                           md_list(fk.get("ref_columns", [])), cell(fk.get("on_delete", ""))))
            out.append("")
        if t.get("indexes"):
            out.append("| Index | Method | Columns | Include | Predicate | Design note |\n|---|---|---|---|---|---|")
            for i in t["indexes"]:
                name = "`%s`%s" % (i["name"], " (unique)" if i.get("unique") else "")
                inc = md_list(i["include"]) if i.get("include") else "-"
                out.append("| %s | %s | %s | %s | %s | %s |" % (name, cell(i.get("method", "")), md_list(i.get("columns", [])),
                                                               inc, code_or_dash(i.get("predicate", "")), notes_for(f, i["name"])))
            out.append("")
        pols = t.get("policies", [])
        canon = [p for p in pols if policy_class(t["name"], p) == "canonical"]
        other = [p for p in pols if policy_class(t["name"], p) != "canonical"]
        if canon:
            out.append("Policies with exactly the tenant predicate on `%s` ([RLS](../database/rls.md)): %s.\n" % (
                tenant_key(t["name"]), ", ".join("`%s` (%s, %s)" % (p["name"], p.get("command", ""), ", ".join(p.get("roles", [])))
                                               for p in canon)))
        if other:
            out.append("| Policy | Kind | Type | Command | Roles | Using | Check |\n|---|---|---|---|---|---|---|")
            for p in other:
                # A RESTRICTIVE policy narrows what the permissive ones grant, so it must stand out.
                ptype = "permissive" if p.get("permissive", True) else "**RESTRICTIVE**"
                out.append("| `%s` | %s | %s | %s | %s | %s | %s |" % (
                    p["name"], policy_class(t["name"], p), ptype, cell(p.get("command", "")), md_list(p.get("roles", [])),
                    code_or_dash(p.get("using", "")), code_or_dash(p.get("check", ""))))
            out.append("")
        if not pols and t.get("kind") == "partition":
            out.append("A partition has no policies of its own: a query through `%s` uses the parent's.\n" % t["partition_of"])
        grants = by_table.get(t["name"], [])
        if grants:
            out.append("Grants (`db/grants.yaml`, [roles and grants](../database/roles-and-grants.md)): %s.\n" % "; ".join(
                "%s %s%s" % (role, priv, " (" + ", ".join(cols) + ")" if cols else "") for role, priv, cols in grants))
    return "\n".join(out) + "\n"


def gen_er(f, area):
    tables = [t for t in area_tables(f, area) if t.get("kind") != "partition"]
    names = {t["name"] for t in tables}
    out = ["```mermaid", "erDiagram"]
    stubs = {}
    for t in tables:
        out.append("    %s {" % t["name"])
        pk = set(t.get("primary_key", []))
        fkcols = {c for fk in t.get("foreign_keys", []) for c in fk.get("columns", [])}
        for c in t.get("columns", []):
            keys = ",".join(k for k, on in (("PK", c["name"] in pk), ("FK", c["name"] in fkcols)) if on)
            out.append("        %s %s%s" % (mm_type(c["type"]), c["name"], " " + keys if keys else ""))
        out.append("    }")
    rels = set()
    for t in tables:
        for fk in t.get("foreign_keys", []):
            ref = fk["ref_table"]
            if ref not in names:
                stubs[ref] = f.area_of.get(ref, "")
            label = ",".join(fk["columns"])
            cols = {c["name"]: c for c in t.get("columns", [])}
            # A nullable referencing column means the row may point at nothing: zero or one.
            optional = any(cols.get(c, {}).get("nullable") for c in fk["columns"])
            rel = '    %s }o--%s %s : "%s"' % (t["name"], "o|" if optional else "||", ref, label)
            if rel not in rels:
                rels.add(rel)
                out.append(rel)
    for ref in sorted(stubs):
        # A cross-area target is a stub: its name only, its columns are on its own page.
        out.append("    %s {" % ref)
        out.append("        stub other_area")
        out.append("    }")
    out.append("```")
    if stubs:
        out.append("")
        out.append("Stub entities (`stub other_area`) belong to another area: %s." % ", ".join(
            "`%s` on [%s](%s.md)" % (r, a, a) if a else "`%s`" % r for r, a in sorted(stubs.items())))
    parts = [t["name"] for t in area_tables(f, area) if t.get("kind") == "partition"]
    if parts:
        out.append("")
        out.append("Partitions are left out of the diagram: %s." % md_list(parts))
    return "\n".join(out) + "\n"


def gen_areas(f):
    rows = ["| Area | Tables |", "|---|---|"]
    for a in f.areas:
        rows.append("| [%s](%s.md) | %s |" % (a, a, md_list(f.areas[a])))
    return "\n".join(rows) + "\n"


def gen_rls(f):
    if not f.table_list:
        raise ValueError("schema.json has no tables")
    out = ["The tenant predicate, written once (`catalog.TenantPred`, `internal/db/catalog/policy.go`), "
           "on the tenant key column `<col>` (`id` for `tenants`, `tenant_id` everywhere else):", "",
           "```sql", tenant_pred("<col>"), "```", "",
           "| Table | Area | RLS enabled | RLS forced | Tenant key | Policies with exactly the tenant predicate | Other policies |",
           "|---|---|---|---|---|---|---|"]
    others = []
    for t in f.table_list:
        rls = t.get("rls", {})
        pols = t.get("policies", [])
        canon = [p for p in pols if policy_class(t["name"], p) == "canonical"]
        other = [p for p in pols if policy_class(t["name"], p) != "canonical"]
        others += [(t["name"], p) for p in other]
        if t.get("kind") == "partition":
            canon_txt = "parent's (`%s`)" % t["partition_of"]
        else:
            canon_txt = ", ".join("`%s` %s (%s)" % (p["name"], p.get("command", ""), ", ".join(p.get("roles", [])))
                                  for p in canon) or "none"
        out.append("| `%s` | [%s](%s.md) | %s | %s | `%s` | %s | %d |" % (
            t["name"], f.area_of.get(t["name"], "-"), f.area_of.get(t["name"], "index"),
            str(bool(rls.get("enabled"))).lower(), str(bool(rls.get("forced"))).lower(),
            tenant_key(t["name"]), canon_txt, len(other)))
    out += ["", "### Policies that differ from the tenant predicate", "",
            "`allow-list`: no tenant test at all (`catalog.AllowList`, ADR-001 A.3). "
            "`pinned`: the tenant predicate and one more condition (`catalog.PinnedTenantPolicies`). "
            "The catalogue gate fails the migrator run when any of them differs from its pinned text.", "",
            "| Table | Policy | Kind | Type | Command | Roles | Using | Check |", "|---|---|---|---|---|---|---|---|"]
    for table, p in sorted(others, key=lambda x: (policy_class(x[0], x[1]), x[0], x[1]["name"])):
        ptype = "permissive" if p.get("permissive", True) else "**RESTRICTIVE**"
        out.append("| `%s` | `%s` | %s | %s | %s | %s | %s | %s |" % (
            table, p["name"], policy_class(table, p), ptype, cell(p.get("command", "")), md_list(p.get("roles", [])),
            code_or_dash(p.get("using", "")), code_or_dash(p.get("check", ""))))
    return "\n".join(out) + "\n"


def gen_grants(f):
    if not f.grants:
        raise ValueError("db/grants.yaml is missing")
    g = f.grants
    roles = g.get("roles", {}) or {}
    out = ["| Role | Attributes | PgBouncer login | Platform database | Schemas | Settings |",
           "|---|---|---|---|---|---|"]
    for r in sorted(roles):
        v = roles[r] or {}
        sch = "; ".join("%s: %s" % (k, ", ".join(x)) for k, x in sorted((v.get("schemas") or {}).items()))
        sets = "; ".join("`%s = %s`" % (k, x) for k, x in sorted((v.get("settings") or {}).items()))
        out.append("| `%s` | %s | %s | %s | %s | %s |" % (
            r, ", ".join(v.get("attributes", [])) or "-", "yes" if v.get("pgbouncer_login") == "true" else "no",
            ", ".join(v.get("database", [])) or "-", cell(sch) or "-", sets or "-"))
    out.append("")
    writers = {}
    for table, a in sorted(((f.audited or {}).get("audited") or {}).items()):
        for r in a.get("writer_roles", []):
            writers.setdefault(r, []).append(table)
    for r in sorted(roles):
        v = roles[r] or {}
        tables, funcs = v.get("tables") or {}, v.get("functions") or {}
        if not tables and not funcs and r not in writers:
            continue
        out.append("#### `%s`\n" % r)
        if tables:
            out.append("| Table | Area | SELECT | INSERT | UPDATE | DELETE |\n|---|---|---|---|---|---|")
            for t in sorted(tables):
                privs = tables[t] or {}

                def show(priv):
                    if priv not in privs:
                        return "-"
                    return "all columns" if not privs[priv] else md_list(privs[priv])
                a = f.area_of.get(t, "")
                out.append("| `%s` | %s | %s | %s | %s | %s |" % (t, "[%s](%s.md)" % (a, a) if a else "-",
                                                               show("SELECT"), show("INSERT"), show("UPDATE"), show("DELETE")))
            out.append("")
        if funcs:
            out.append("Functions: %s.\n" % ", ".join("`%s` (%s)" % (k, ", ".join(x)) for k, x in sorted(funcs.items())))
        if r in writers:
            out.append("Writes audited tables %s, so `nava-db migrate` also grants it INSERT on the R10 `audit_log` columns "
                       "and SELECT on the commit-check columns, generated from `db/audited-tables.yaml`.\n" % md_list(writers[r]))
    ex = g.get("infrastructure_exceptions") or {}
    if ex:
        out.append("#### Infrastructure exceptions\n")
        out.append("| Name | Object | Security definer | Granted to | Reason |\n|---|---|---|---|---|")
        for k in sorted(ex):
            v = ex[k] or {}
            out.append("| `%s` | `%s` | %s | %s | %s |" % (k, cell(v.get("function", "")), v.get("security_definer", "false"),
                                                        md_list(v.get("granted_to", [])), cell(v.get("reason", ""))))
        out.append("")
    return "\n".join(out) + "\n"


def gen_audited(f):
    if not f.audited:
        raise ValueError("db/audited-tables.yaml is missing")
    out = ["| Table | Status | Writer roles or reason | Subject type | Trigger attached |", "|---|---|---|---|---|"]
    for t, a in sorted((f.audited.get("audited") or {}).items()):
        out.append("| `%s` | audited | %s | `%s` | %s |" % (t, md_list(a.get("writer_roles", [])),
                                                        cell(a.get("subject_type", "")), a.get("attached", "false")))
    for t, a in sorted((f.audited.get("exempt") or {}).items()):
        out.append("| `%s` | exempt | %s | - | - |" % (t, cell((a or {}).get("reason", ""))))
    derived = sorted((f.audited.get("derived") or {}).items())
    if derived:
        # TICK-1225: the derived class of db/audited-tables.yaml (TICK-1216).
        out += ["", "Derived columns of audited tables: a role may update them with no audit entry, and they are "
                    "never in the audit diff or the record payload.", "",
                "| Table | Columns | Reason |", "|---|---|---|"]
        for t, d in derived:
            out.append("| `%s` | %s | %s |" % (t, md_list((d or {}).get("columns", [])), cell((d or {}).get("reason", ""))))
    return "\n".join(out) + "\n"


# ------------------------------------------------------------ migration history
# The history is captured from git once (`build.py --capture-migrations`) into a
# committed file, so a build needs no git history and gives the same output on any clone.

MIGRATION_HISTORY = HANDBOOK + "/src/database/migration-history.json"
SQL_COMMENT = re.compile(r"--[^\n]*")


def migration_files(f_or_root):
    root = f_or_root.root if hasattr(f_or_root, "root") else f_or_root
    d = os.path.join(root, "db", "migrations")
    return sorted(n for n in os.listdir(d) if n.endswith(".sql"))


def migration_summary(text):
    """The header comment's first sentence."""
    words = []
    for line in text.split("\n"):
        if not line.startswith("--") or "+goose" in line:
            if words:
                break
            continue
        body = line[2:].strip()
        if not body:
            if words:
                break
            continue
        words.append(body)
    para = " ".join(words)
    m = re.search(r"^(.+?\.)(\s|$)", para)
    first = m.group(1) if m else para
    return first if len(first) <= 240 else first[:237].rstrip() + "..."


def migration_up(text):
    """The Up section's SQL with comments removed (a Down section is not history)."""
    up = re.split(r"(?m)^--\s*\+goose\s+Down\b", text)[0]
    return SQL_COMMENT.sub("", up)


CREATED = re.compile(r"(?i)\b(?:CREATE\s+(?:UNIQUE\s+)?INDEX\s+(?:CONCURRENTLY\s+)?(?:IF\s+NOT\s+EXISTS\s+)?|"
                     r"CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?|CREATE\s+POLICY\s+|ADD\s+CONSTRAINT\s+|"
                     r"CREATE\s+(?:OR\s+REPLACE\s+)?FUNCTION\s+|CREATE\s+(?:CONSTRAINT\s+)?TRIGGER\s+)(?:public\.)?(\w+)")
DROPPED = re.compile(r"(?i)\bDROP\s+(TABLE|INDEX|POLICY|CONSTRAINT|COLUMN|FUNCTION|TRIGGER)\s+(?:CONCURRENTLY\s+)?"
                     r"(?:IF\s+EXISTS\s+)?(?:public\.)?(\w+)")


def migration_facts(text):
    """(constraints added NOT VALID, constraints validated,
    builds an index CONCURRENTLY, [(kind, name)] dropped)."""
    code = migration_up(text)
    created = {m.group(1).lower() for m in CREATED.finditer(code)}
    not_valid = set()
    for stmt in code.split(";"):
        if re.search(r"(?i)\bNOT\s+VALID\b", stmt):
            not_valid |= {m.lower() for m in re.findall(r"(?i)\bADD\s+CONSTRAINT\s+(\w+)", stmt)}
    validated = {m.lower() for m in re.findall(r"(?i)\bVALIDATE\s+CONSTRAINT\s+(\w+)", code)}
    concurrently = bool(re.search(r"(?i)\bCREATE\s+(?:UNIQUE\s+)?INDEX\s+CONCURRENTLY\b", code))
    drops = []
    for m in DROPPED.finditer(code):
        item = (m.group(1).lower(), m.group(2).lower())
        # DROP and CREATE of one name in one file is a rebuild (an invalid concurrent index), not a drop.
        if item[1] not in created and item not in drops:
            drops.append(item)
    return not_valid, validated, concurrently, drops


def gen_migrations(f):
    p = f.path(*MIGRATION_HISTORY.split("/"))
    if not os.path.exists(p):
        raise ValueError("%s is missing; run `python -I docs/handbook/build/build.py --capture-migrations`" % MIGRATION_HISTORY)
    try:
        hist = json.loads(read_text(p))
    except ValueError as e:
        raise ValueError("%s: %s" % (MIGRATION_HISTORY, e))
    if hist.get("version") != 1:
        raise ValueError("%s: version %r, this generator reads version 1" % (MIGRATION_HISTORY, hist.get("version")))
    by_file = {m["file"]: m for m in hist.get("migrations", [])}
    files = migration_files(f)
    missing = [n for n in files if n not in by_file]
    extra = [n for n in by_file if n not in files]
    if missing or extra:
        raise ValueError("%s is stale (not captured: %s; no longer in db/migrations: %s); run "
                         "`python -I docs/handbook/build/build.py --capture-migrations`"
                         % (MIGRATION_HISTORY, ", ".join(missing) or "none", ", ".join(extra) or "none"))
    texts = {n: read_text(f.path("db", "migrations", n)) for n in files}
    facts = {n: migration_facts(texts[n]) for n in files}
    version = {n: n.split("_", 1)[0] for n in files}
    added_in, validated_in = {}, {}
    for n in files:
        for c in facts[n][0]:
            added_in.setdefault(c, n)
        for c in facts[n][1]:
            validated_in.setdefault(c, n)
    rows = ["| Version | File | Summary | Introduced by | Online steps and drops |", "|---|---|---|---|---|"]
    for n in files:
        m = by_file[n]
        nv, val, conc, drops = facts[n]
        marks = []
        for c in sorted(nv):
            later = validated_in.get(c)
            if later == n:
                marks.append("`%s` NOT VALID, validated in the same file" % c)
            else:
                marks.append("`%s` NOT VALID%s" % (c, ", validated in `%s`" % version[later] if later else ""))
        for c in sorted(val - nv):
            first = added_in.get(c)
            marks.append("VALIDATE `%s`%s" % (c, " (added in `%s`)" % version[first] if first else ""))
        if conc:
            marks.append("CREATE INDEX CONCURRENTLY")
        for kind, name in drops:
            marks.append("drops %s `%s`" % (kind, name))
        if not m.get("on_main", True):
            who = "in progress (not on main)"
        else:
            bits = [m["story"]] if m.get("story") else []
            bits += m.get("tickets", [])
            if m.get("pr"):
                bits.append("PR #%s" % m["pr"])
            who = ", ".join(bits) or "-"
            if m.get("date"):
                who += " (%s)" % m["date"]
        rows.append("| `%s` | `%s` | %s | %s | %s |" % (version[n], n, cell(migration_summary(texts[n])) or "-",
                                                       cell(who), "; ".join(marks) or "-"))
    return "\n".join(rows) + "\n"


def _git_out(root, *args):
    r = subprocess.run(["git"] + list(args), cwd=root, capture_output=True, check=True)
    return r.stdout.decode("utf-8", "replace").replace("\r\n", "\n")


def _added(root, rev, first_parent):
    """file -> (short sha, date, subject) of the commit on rev's history that added it (oldest wins)."""
    args = ["log", rev, "--diff-filter=A", "--name-only", "--format=@@%h|%cs|%s"]
    if first_parent:
        args.insert(2, "--first-parent")
    out, cur = {}, None
    for line in _git_out(root, *(args + ["--", "db/migrations"])).split("\n"):
        if line.startswith("@@"):
            cur = tuple(line[2:].split("|", 2))
        elif line.strip().endswith(".sql") and cur:
            out[line.strip().rsplit("/", 1)[-1]] = cur   # git log is newest first: the oldest add wins
    return out


def capture_migrations(root, git=None):
    """Write MIGRATION_HISTORY from `git log --diff-filter=A` on origin/main. Branch and author names are not kept."""
    merged = _added(root, "origin/main", True)
    authored = _added(root, "origin/main", False)
    rows = []
    for n in migration_files(root):
        if n not in merged:
            rows.append({"file": n, "on_main": False})
            continue
        sha, date, subject = merged[n]
        inner = authored.get(n, merged[n])[2]
        pr = re.search(r"#(\d+)", subject)
        story = re.search(r"\b(S\d{1,2})\b", subject)
        tickets = sorted(set(re.findall(r"\bTICK-\d+\b", subject + " " + inner)), key=lambda x: int(x[5:]))
        rows.append({"file": n, "on_main": True, "commit": sha, "date": date, "pr": pr.group(1) if pr else "",
                     "story": story.group(1) if story else "", "tickets": tickets})
    data = json.dumps({"version": 1, "migrations": rows}, indent=2, ensure_ascii=False) + "\n"
    with open(os.path.join(root, *MIGRATION_HISTORY.split("/")), "w", encoding="utf-8", newline="\n") as fh:
        fh.write(data)
    return len(rows)


def gen_stories(f):
    def table(items):
        rows = ["| Story | Issue | Title | Status | Verdict | Date |", "|---|---|---|---|---|---|"]
        for st in items:
            rows.append("| %s | %s | %s | %s | %s | %s |" % tuple(
                cell(st.get(k, "")) or "-" for k in ("id", "issue", "title", "status", "verdict", "date")))
        return "\n".join(rows) + "\n"
    done = [st for st in f.story_list if st["status"] == "delivered"]
    withdrawn = [st for st in f.story_list if st["status"] == "withdrawn"]
    todo = [st for st in f.story_list if st["status"] not in ("delivered", "withdrawn")]
    out = "**Delivered (on `main`)**\n\n" + table(done)
    if withdrawn:
        out += ("\n**Withdrawn.** Delivered once and removed since. The verdict and its date are the original "
                "ones; the story's page says what replaced it.\n\n" + table(withdrawn))
    if todo:
        out += ("\n**Not delivered: in progress or planned.** These are not on `main` and "
                "have no handbook page.\n\n" + table(todo))
    if f.unassigned:
        out += "\nKits and folders that belong to no single story:\n\n| Path | Reason |\n|---|---|\n"
        for u in f.unassigned:
            out += "| `%s` | %s |\n" % (cell(u["path"]).replace("`", "'"), cell(u.get("reason", "")))
    return out


# Product completeness (TICK-1996): completeness.yaml lists the capabilities,
# their weights and pieces; stories.yaml says which stories are delivered.

COMPLETENESS = HANDBOOK + "/src/vision/completeness.yaml"


def load_completeness(f):
    """completeness.yaml, checked. Every problem is raised together, each naming its entry."""
    try:
        doc = parse_yaml(read_text(f.path(*COMPLETENESS.split("/"))))
    except ValueError as e:
        raise ValueError("completeness.yaml: %s" % e)
    if not isinstance(doc, dict):
        raise ValueError("completeness.yaml: the file must be a mapping of capabilities, go_live and not_counted")
    errs = []

    def bad(name, why):
        errs.append("completeness.yaml: %s %s" % (name, why))

    def keys(name, entry, required, optional=()):
        """Check an entry's keys; every value but pieces is a non-empty string."""
        unknown = sorted(set(entry) - set(required) - set(optional))
        if unknown:
            bad(name, "has unknown keys %s" % unknown)
        for k in required:
            if k not in entry or (k != "pieces" and not entry[k]):
                bad(name, "needs %s" % k)
        for k, v in entry.items():
            if k != "pieces" and not isinstance(v, str):
                bad(name, "%s must be a single value" % k)

    def entries(items, label, key):
        """(display name, entry) for each mapping of a list; anything else is an error."""
        for i, e in enumerate(items, 1):
            if isinstance(e, dict):
                yield "%s %s" % (label, e.get(key) or i), e
            else:
                bad("%s %d" % (label, i), "is not a mapping")

    lists = ("capabilities", "go_live", "not_counted")
    unknown = sorted(set(doc) - set(lists))
    if unknown:
        bad("the file", "has unknown keys %s" % unknown)
    for k in lists:
        if k not in doc:
            bad(k, "is missing")
        elif doc[k] in ("", []):
            doc[k] = []
            if k != "not_counted":
                bad(k, "is empty")
        elif not isinstance(doc[k], list):
            bad(k, "must be a list")
            doc[k] = []

    ids = set()
    for name, c in entries(doc.get("capabilities", []), "capability", "id"):
        keys(name, c, ("id", "name", "epic", "weight", "pieces"))
        cid, weight, pieces = c.get("id"), c.get("weight"), c.get("pieces")
        if isinstance(cid, str) and cid:
            if cid in ids:
                bad(name, "is repeated")
            ids.add(cid)
        if weight and isinstance(weight, str):
            if re.match(r"^[1-5]$", weight):
                c["weight"] = int(weight)
            else:
                bad(name, "has weight %r, want a whole number from 1 to 5" % weight)
        if pieces in ("", []):
            bad(name, "has no pieces")
        elif pieces is not None and not isinstance(pieces, list):
            bad(name, "pieces must be a list")
        else:
            for pname, p in entries(pieces or [], name + ", piece", "name"):
                keys(pname, p, ("name", "story"))

    for name, g in entries(doc.get("go_live", []), "go_live item", "name"):
        keys(name, g, ("name",), ("story", "issue", "done", "evidence"))
        if bool(g.get("story")) == bool(g.get("issue")):
            bad(name, "needs exactly one of story and issue")
        elif g.get("story"):
            for k in ("done", "evidence"):
                if k in g:
                    bad(name, "names a story, so it cannot set %s: it is done when the story is delivered" % k)
        elif "done" in g or "evidence" in g:
            if not g.get("done") or not g.get("evidence"):
                bad(name, "needs both done and evidence, or neither")
            if g.get("done") and not valid_date(g["done"]):
                bad(name, "done %r is not a date (YYYY-MM-DD)" % g["done"])
            if g.get("evidence") and isinstance(g["evidence"], str):
                check_path(f, g["evidence"], "evidence", lambda kind, ref, why: bad(name, "%s %r %s" % (kind, ref, why)))

    for name, n in entries(doc.get("not_counted", []), "not_counted entry", "story"):
        keys(name, n, ("story", "reason"))

    if not errs:
        # only a well-formed list can say which delivered stories it covers
        in_pieces = [f.find_story(p["story"]) for c in doc["capabilities"] for p in c["pieces"]]
        skipped = [f.find_story(n["story"]) for n in doc["not_counted"]]
        for s in f.story_list:
            if s["status"] != "delivered":
                continue
            name = "story %s (%s)" % (s["id"], s.get("issue", "no issue"))
            if s in in_pieces and s in skipped:
                bad(name, "is both in a piece and in not_counted")
            elif s not in in_pieces and s not in skipped:
                bad(name, "is delivered but in no piece and not in not_counted")
    if errs:
        raise ValueError("\n".join(errs))
    return doc


def share(done):
    """The part of a list of booleans that is true."""
    return Fraction(sum(done), len(done))


def percent(x):
    """One decimal, rounded down, so 100.0% means everything is done."""
    tenths = x * 1000 // 1
    return "%d.%d%%" % divmod(tenths, 10)


def product_share(doc, is_done):
    """sum(weight x capability share) / sum(weight); is_done takes a piece's story reference."""
    caps = doc["capabilities"]
    return (sum(c["weight"] * share([is_done(p["story"]) for p in c["pieces"]]) for c in caps) /
            sum(c["weight"] for c in caps))


def go_live_done(f, item):
    return f.is_delivered(item["story"]) if item.get("story") else bool(item.get("done"))


def completeness_totals(f):
    """(full product, go-live) as printed."""
    doc = f.completeness
    return (percent(product_share(doc, f.is_delivered)),
            percent(share([go_live_done(f, g) for g in doc["go_live"]])))


def open_stories(f, pieces):
    """The stories a capability still waits for, each once, then how many pieces have no story."""
    names, without = [], 0
    for p in pieces:
        if p["story"] == "none":
            without += 1
        elif not f.is_delivered(p["story"]):
            s = f.find_story(p["story"])
            name = s["id"] if s else p["story"]
            if name not in names:
                names.append(name)
    return ", ".join(names + (["%d with no story yet" % without] if without else [])) or "-"


def completeness_history(f):
    """One row per delivery date, newest first, each counted against today's list."""
    skipped = [f.find_story(n["story"]) for n in f.completeness["not_counted"]]
    by_date = {}
    for s in f.story_list:
        # load_stories already reported a delivered story without a real date
        if s["status"] == "delivered" and s not in skipped and valid_date(s.get("date")):
            by_date.setdefault(s["date"], []).append(s["id"])
    rows = []
    for day in sorted(by_date, reverse=True):
        so_far = [sid for d in by_date if d <= day for sid in by_date[d]]  # ISO dates sort as text
        x = product_share(f.completeness, lambda ref: (f.find_story(ref) or {}).get("id") in so_far)
        rows.append("| %s | %s | %s |" % (day, cell(", ".join(by_date[day])), percent(x)))
    return rows


def gen_completeness(f):
    doc = f.completeness
    if doc is None:
        if not os.path.exists(f.path(*COMPLETENESS.split("/"))):
            raise ValueError(COMPLETENESS + " does not exist")
        return ""  # the file is invalid: loading it already reported why
    product, go_live = completeness_totals(f)
    out = ["- **Full product: %s**" % product, "- **Ready for live customers: %s**" % go_live, "",
           "## Capabilities", "",
           "| Capability | Weight | Pieces done | Share | Stories still open |", "|---|---|---|---|---|"]
    rows = []
    for c in doc["capabilities"]:
        done = [f.is_delivered(p["story"]) for p in c["pieces"]]
        rows.append((all(done), -c["weight"], share(done), "| %s | %d | %d of %d | %s | %s |" % (
            cell(c["name"]), c["weight"], sum(done), len(done), percent(share(done)),
            cell(open_stories(f, c["pieces"])))))
    out += [r[3] for r in sorted(rows, key=lambda r: r[:3])]  # a stable sort keeps the file order of ties
    out += ["", "## Ready for live customers", "", "| Item | Story or issue | State |", "|---|---|---|"]
    for g in doc["go_live"]:
        state = "Not done"
        if go_live_done(f, g):
            state = "Done"
            if g.get("evidence"):
                state += " %s, `%s`" % (g["done"], cell(g["evidence"]))
        out.append("| %s | %s | %s |" % (cell(g["name"]), cell(g.get("story") or g["issue"]), state))
    out += ["", "## History", "",
            "Full product only. Recalculated with today's list, so an old row changes when the list does.", "",
            "| Date | Stories delivered | Full product |", "|---|---|---|"]
    return "\n".join(out + completeness_history(f)) + "\n"


def print_completeness(root):
    """The --completeness command: two lines, no git, no file written."""
    f = Facts(root, Unwired(), only=("load_stories", "load_completeness"))
    if not f.problems and f.completeness is None:
        f.problems.append(COMPLETENESS + " does not exist")
    if f.problems:
        raise BuildError(f.problems)
    print("Product completeness: %s\nGo-live: %s" % completeness_totals(f))


def gen_adr_index(f):
    rows = ["| Record | Title | Status | Date |", "|---|---|---|---|"]
    for r in f.adr_list:
        rows.append("| `%s` | %s | %s | %s |" % (r["id"], cell(r["title"]), cell(r["status"]), cell(r["date"])))
    return "\n".join(rows) + "\n"


def split_row(line):
    line = line.strip()
    if line.startswith("|"):
        line = line[1:]
    if line.endswith("|") and not line.endswith("\\|"):
        line = line[:-1]
    cols, cur, i = [], [], 0
    while i < len(line):
        if line[i] == "\\" and i + 1 < len(line) and line[i + 1] == "|":
            cur.append("|")
            i += 2
            continue
        if line[i] == "|":
            cols.append("".join(cur).strip())
            cur = []
        else:
            cur.append(line[i])
        i += 1
    cols.append("".join(cur).strip())
    return cols


def gen_budgets(f):
    """Each budget of docs/budgets.md under its section, with its owner; the
    numbers stay in the source."""
    rows = ["| Section | Budget | Owner |", "|---|---|---|"]
    section = ""
    for line in read_text(f.path("docs", "budgets.md")).split("\n"):
        if line.startswith("## "):
            section = line[3:].strip()
            continue
        if not line.startswith("|") or line.startswith("|---") or line.startswith("| Budget"):
            continue
        cols = split_row(line)
        if len(cols) >= 2:
            rows.append("| %s | %s | %s |" % (cell(section), cell(cols[0]), cell(cols[-1])))
    return "\n".join(rows) + "\n"


# --------------------------------------------------------- accepted risks
# docs/security/accepted-risks.md is the register; the handbook never
# paraphrases it. Each row is copied as written. The only change is to
# relative link targets, which are rebased from docs/security/ so they still
# resolve from a page at docs/handbook/src/<section>/. An id that is not in the
# register fails the build.

RISKS_MD = "docs/security/accepted-risks.md"
RISK_LINK = re.compile(r"\]\(([^)\s]+)\)")


def risk_id(line):
    return split_row(line)[0].split()[0] if line.startswith("| AR-") else ""


def rebase_risk_links(line):
    def sub(m):
        dest = m.group(1)
        if dest.startswith("#") or SCHEME.match(dest):
            return m.group(0)
        file_, sep, frag = dest.partition("#")
        rel = posixpath.normpath(posixpath.join("security", file_))
        return "](%s%s%s%s)" % ("../../../", rel, sep, frag)
    return RISK_LINK.sub(sub, line)


def gen_accepted_risks(f, ids):
    path = f.path(*RISKS_MD.split("/"))
    if not os.path.exists(path):
        raise ValueError("%s does not exist" % RISKS_MD)
    # Only the register table counts: its header, its separator, then every
    # row up to the first line that is not a table row. An AR line anywhere
    # else in the file (a summary table, a list) is never picked up, and a
    # row inside the register that is not an AR row fails the build.
    header, rows, end = [], [], None
    lines = read_text(path).split("\n")
    for n, line in enumerate(lines):
        if not header:
            if line.startswith("| ID |"):
                header = [line]
        elif len(header) == 1:
            if not line.startswith("| ---"):
                raise ValueError("%s: the register header is not followed by its separator row" % RISKS_MD)
            header.append(line)
        elif line.startswith("|"):
            if not risk_id(line):
                raise ValueError("%s: register row %r is not an AR row" % (RISKS_MD, line[:40]))
            rows.append(line)
        else:
            end = n
            break
    if len(header) != 2:
        raise ValueError("%s has no register table" % RISKS_MD)
    seen = set()
    for r in rows:
        if risk_id(r) in seen:
            raise ValueError("%s: %s is in the register twice" % (RISKS_MD, risk_id(r)))
        seen.add(risk_id(r))
    # After the register, an AR row is allowed only inside a table of its own
    # (a header row, then its separator). A bare AR row, for example one a
    # merge appended under "Maintaining this register", is a register row in
    # the wrong place: it would silently be an unknown id, so it fails the
    # build instead (TICK-1013).
    in_table = False
    for n in range(end if end is not None else len(lines), len(lines)):
        line = lines[n]
        if not line.startswith("|"):
            in_table = False
        elif line.startswith("| ---") and n > 0 and lines[n - 1].startswith("|"):
            in_table = True
        elif risk_id(line) and not in_table:
            raise ValueError("%s line %d: %s is outside the register table; move it into the table under "
                             "## Register" % (RISKS_MD, n + 1, risk_id(line)))
    want = [i for i in ids.split(",") if i] if ids else []
    if want:
        known = {risk_id(r) for r in rows}
        unknown = [i for i in want if i not in known]
        if unknown:
            raise ValueError("unknown accepted-risk id %s (not in %s)" % (", ".join(unknown), RISKS_MD))
        rows = [r for i in want for r in rows if risk_id(r) == i]
    return "\n".join(header + [rebase_risk_links(r) for r in rows]) + "\n"


# ------------------------------------------------------------- benchmarks
# src/benchmarks/benchmarks.yaml says, for each budget, which measured result
# is the latest one of record. The generator never guesses "latest" and never
# fetches anything: every figure is written in the manifest with its date,
# commit, host class and source, and the build checks what it can check
# offline (every docs/budgets.md row is covered, every source path and
# heading anchor exists, the verdict is one of the agreed words).

BENCH_VERDICTS = ("met", "warn", "waived", "known miss", "no result yet")
BENCH_KEYS = {"group", "budget", "budgets_md", "threshold", "result", "date", "commit", "host",
              "verdict", "source", "run", "decision", "decision_label", "note"}
BENCH_RUN = re.compile(r"^https://github\.com/Navaladi2019/TicketingSystem/actions/runs/\d+(/job/\d+)?$")
NOT_RECORDED = "not recorded"
NO_RESULT = "no recorded result"


def budget_rows(f):
    """The first column of every budget table row in docs/budgets.md."""
    out = []
    for line in read_text(f.path("docs", "budgets.md")).split("\n"):
        if not line.startswith("|") or line.startswith("|---") or line.startswith("| Budget"):
            continue
        cols = split_row(line)
        if len(cols) >= 2 and cols[0]:
            out.append(cols[0])
    return out


def md_anchors(text):
    """GitHub's heading ids for a Markdown file: lower case, punctuation other
    than - and _ dropped, spaces to -, then -1, -2 ... for repeats."""
    seen, out, fenced = {}, set(), False
    for line in text.split("\n"):
        if line.startswith("```"):
            fenced = not fenced
        m = None if fenced else re.match(r"^#{1,6}\s+(.*?)\s*#*\s*$", line)
        if not m:
            continue
        slug = re.sub(r"[^\w\- ]", "", m.group(1).strip().lower()).replace(" ", "-")
        n = seen.get(slug, 0)
        seen[slug] = n + 1
        out.add(slug if n == 0 else "%s-%d" % (slug, n))
    return out


def bench_path(f, what, ref, errs):
    """Check path#anchor: the path is a file inside the repository and, for a
    Markdown file, the anchor is one of its headings."""
    path, _, anchor = ref.partition("#")
    if not path or os.path.isabs(path) or ".." in path.split("/"):
        errs.append("%s %r is not a path inside the repository" % (what, ref))
        return
    full = f.path(*path.split("/"))
    if not os.path.isfile(full):
        errs.append("%s %r: %s does not exist" % (what, ref, path))
        return
    if anchor and path.endswith(".md") and anchor not in md_anchors(read_text(full)):
        errs.append("%s %r: %s has no heading with the id %r" % (what, ref, path, anchor))


def load_benchmarks(f):
    p = f.path(HANDBOOK, "src", "benchmarks", "benchmarks.yaml")
    if not os.path.exists(p):
        raise ValueError("docs/handbook/src/benchmarks/benchmarks.yaml does not exist")
    try:
        doc = parse_yaml(read_text(p))
    except ValueError as e:
        raise ValueError("benchmarks.yaml: %s" % e)
    if not isinstance(doc, dict) or set(doc) != {"rows"} or not isinstance(doc["rows"], list):
        raise ValueError("benchmarks.yaml: the only top-level key is rows, a list")
    rows, errs, covered = doc["rows"], [], set()
    if not rows:
        raise ValueError("benchmarks.yaml: rows is empty")
    for i, r in enumerate(rows, 1):
        if not isinstance(r, dict):
            errs.append("benchmarks.yaml: row %d is not a mapping" % i)
            continue
        name = "benchmarks.yaml: row %d (%s)" % (i, r.get("budget", "?"))
        unknown = set(r) - BENCH_KEYS
        if unknown:
            errs.append("%s has unknown keys %s" % (name, sorted(unknown)))
        for k in ("group", "budget", "threshold", "host", "verdict", "source"):
            if not r.get(k):
                errs.append("%s needs %s" % (name, k))
        v = r.get("verdict", "")
        if v and v not in BENCH_VERDICTS:
            errs.append("%s verdict %r, want one of: %s" % (name, v, ", ".join(BENCH_VERDICTS)))
        if v == "no result yet":
            for k in ("result", "date", "commit", "run"):
                if r.get(k):
                    errs.append("%s has no result yet but sets %s" % (name, k))
        elif v:
            if not r.get("result"):
                errs.append("%s needs a result (or verdict: no result yet)" % name)
            if not re.match(r"^\d{4}-\d{2}-\d{2}(/\d{2})?$", r.get("date", "")):
                errs.append("%s date %r is not YYYY-MM-DD or a range YYYY-MM-DD/DD" % (name, r.get("date", "")))
            c = r.get("commit", "")
            if c != NOT_RECORDED and not re.match(r"^[0-9a-f]{7,40}$", c):
                errs.append("%s commit %r: a 7-40 digit hex sha, or %r, never a guess" % (name, c, NOT_RECORDED))
        if v in ("waived", "known miss") and not r.get("decision"):
            errs.append("%s is %s and needs the decision or accepted-risk row it rests on" % (name, v))
        if r.get("decision") and not r.get("decision_label"):
            errs.append("%s needs a decision_label for its decision link" % name)
        if r.get("run") and not BENCH_RUN.match(r["run"]):
            errs.append("%s run %r is not a GitHub Actions run link of this repository" % (name, r["run"]))
        for k in ("source", "decision"):
            if r.get(k):
                bench_path(f, "%s %s" % (name, k), r[k], errs)
        if r.get("budgets_md"):
            covered.add(r["budgets_md"])
    present = budget_rows(f)
    if not present:
        errs.append("docs/budgets.md: no budget rows found")
    for b in present:
        if b not in covered:
            errs.append("benchmarks.yaml: the docs/budgets.md row %r has no entry (add one with budgets_md set to it)" % b)
    for b in sorted(covered - set(present)):
        errs.append("benchmarks.yaml: budgets_md %r is not a row of docs/budgets.md" % b)
    if errs:
        raise ValueError("\n".join(errs))
    return rows


def gen_benchmarks(f):
    """One table per group: each budget next to its latest result of record."""
    rows = load_benchmarks(f)
    up = "../../../../"  # a section page sits at docs/handbook/src/<section>/
    groups, order = {}, []
    for r in rows:
        if r["group"] not in groups:
            groups[r["group"]] = []
            order.append(r["group"])
        groups[r["group"]].append(r)
    out = []
    for g in order:
        out.append("### %s\n" % g)
        out.append("| Budget | Threshold | Latest result | Verdict | Date | Commit | Host class | Evidence |")
        out.append("|---|---|---|---|---|---|---|---|")
        for r in groups[g]:
            v = r["verdict"]
            result = cell(r.get("result", "")) or NO_RESULT
            if r.get("note"):
                result += ". " + cell(r["note"])
            commit = r.get("commit", "")
            commit = "-" if v == "no result yet" else ("`%s`" % commit if commit != NOT_RECORDED else NOT_RECORDED)
            ev = ["[source](%s%s)" % (up, r["source"])]
            if r.get("run"):
                ev.append("[run](%s)" % r["run"])
            if r.get("decision"):
                ev.append("[%s](%s%s)" % (cell(r["decision_label"]), up, r["decision"]))
            out.append("| %s | %s | %s | **%s** | %s | %s | %s | %s |" % (
                cell(r["budget"]), cell(r["threshold"]), result, v,
                cell(r.get("date", "")) or "-", commit, cell(r["host"]), " · ".join(ev)))
        out.append("")
    return "\n".join(out)


# ---------------------------------------------------------------- Markdown
# A small CommonMark subset: headings, paragraphs, lists, tables, block quotes,
# fenced code, links, images, code spans, emphasis. Raw HTML in the source is
# never passed through: block HTML is dropped and inline "<" is escaped. The
# only embeds are a mermaid fence and an Excalidraw image, handled below.

class Ctx:
    def __init__(self, facts, page, by_rel, prefix, diagrams):
        self.facts, self.page, self.by_rel = facts, page, by_rel
        self.prefix, self.diagrams = prefix, diagrams
        self.problems, self.mermaid, self.ids = [], False, {}

    def bad(self, msg):
        self.problems.append("%s: %s" % (self.page.src, msg))

    def up_to_root(self):
        return "../.." if self.page.section == HOME else "../../.."

    def repo_path(self, rel):
        p = os.path.normpath(os.path.join(os.path.dirname(self.page.src), rel)).replace(os.sep, "/")
        if p == ".." or p.startswith("../") or os.path.isabs(p):
            return ""
        return p


SCHEME = re.compile(r"^[A-Za-z][A-Za-z0-9+.-]*:")


def check_external(dest):
    """http(s) URLs are plain anchors; every other scheme (javascript:, data:,
    file:, ...) is rejected. Returns True for an allowed external URL, False for
    a relative one."""
    if not SCHEME.match(dest):
        return False
    scheme = urlparse(dest).scheme.lower()
    if scheme in ("http", "https"):
        return True
    raise ValueError("%r: the %s: scheme is not allowed, use a relative link or an https URL" % (dest, scheme))


def link_dest(ctx, dest):
    if dest == "":
        ctx.bad("link with an empty target")
        return "#"
    if dest.startswith("#"):
        return dest
    try:
        if check_external(dest):
            return dest
    except ValueError as e:
        ctx.bad("link: %s" % e)
        return "#"
    file_, _, frag = dest.partition("#")
    frag = "#" + frag if frag else ""
    repo = ctx.repo_path(file_)
    if not repo:
        ctx.bad("link %r leaves the repository" % dest)
        return "#"
    pre = HANDBOOK + "/src/"
    if repo.startswith(pre) and repo.endswith(".md"):
        target = ctx.by_rel.get(repo[len(pre):])
        if target is None:
            ctx.bad("link %r names a handbook page that does not exist" % dest)
            return "#"
        return ctx.prefix + target.out() + frag
    if not os.path.exists(ctx.facts.path(*repo.split("/"))):
        ctx.bad("link %r: %s does not exist in the repository" % (dest, repo))
        return "#"
    return ctx.up_to_root() + "/" + repo + frag


SVG_NS = "http://www.w3.org/2000/svg"
XLINK_NS = "http://www.w3.org/1999/xlink"
# The only elements an embedded diagram may hold, all in the SVG namespace.
SVG_ELEMENTS = frozenset(["svg", "g", "path", "rect", "ellipse", "line", "polyline", "polygon", "text", "tspan",
                          "defs", "style", "symbol", "use", "mask", "clipPath", "metadata"])
SVG_REMOTE_CSS = re.compile(r"(?is)@import|url\(\s*[\"']?\s*(?!#)")


def check_excalidraw_svg(data):
    """An allowlist, not a denylist: the SVG is parsed (entities decoded by the
    parser), every element must be a listed SVG element, no attribute may be an
    on* handler, and href / xlink:href may only point at "#id"."""
    out = []
    if "payload-start" not in data:
        out.append('has no embedded scene: export from Excalidraw with "Embed scene"')
    if re.search(r"(?i)<!DOCTYPE|<!ENTITY", data):
        return out + ["declares a DOCTYPE or entity"]
    try:
        root = ET.fromstring(data)
    except ET.ParseError as e:
        return out + ["is not well-formed XML: %s" % e]
    bad_elements, bad_attrs = set(), set()
    for el in root.iter():
        if not isinstance(el.tag, str):
            continue
        ns, _, local = el.tag[1:].partition("}") if el.tag.startswith("{") else ("", "", el.tag)
        if (ns, local) not in {(SVG_NS, n) for n in SVG_ELEMENTS} and (ns != "" or local not in SVG_ELEMENTS):
            bad_elements.add(el.tag)
        for name, value in el.attrib.items():
            local_attr = name.rpartition("}")[2].lower()
            if local_attr.startswith("on"):
                bad_attrs.add(name)
            elif local_attr == "href" and not value.strip().startswith("#"):
                bad_attrs.add("%s=%s" % (name, value[:40]))
            elif local_attr == "style" and SVG_REMOTE_CSS.search(value):
                bad_attrs.add("style=%s" % value[:40])
        if el.tag.endswith("style") and el.text and SVG_REMOTE_CSS.search(el.text):
            bad_attrs.add("a <style> with @import or url()")
    if bad_elements:
        out.append("contains elements outside the allowed SVG set: %s" % ", ".join(sorted(bad_elements)))
    if bad_attrs:
        out.append("contains an event handler, an external href or a remote style: %s" % ", ".join(sorted(bad_attrs)))
    return out


def render_image(ctx, alt, dest):
    try:
        if check_external(dest):
            ctx.bad("image %r: only images stored in the repository are allowed (nothing is loaded over the network)" % dest)
            return ""
    except ValueError:
        ctx.bad("image %r: only images stored in the repository are allowed (nothing is loaded over the network)" % dest)
        return ""
    if not dest.endswith(".excalidraw.svg"):
        ctx.bad("image %r: embed Excalidraw diagrams as <name>.excalidraw.svg under docs/handbook/src/diagrams; "
                "Mermaid goes in a mermaid fence" % dest)
        return ""
    repo = ctx.repo_path(dest)
    pre = HANDBOOK + "/src/diagrams/"
    if not repo.startswith(pre) or "/" in repo[len(pre):]:
        ctx.bad("image %r must be a file directly under docs/handbook/src/diagrams" % dest)
        return ""
    full = ctx.facts.path(*repo.split("/"))
    if not os.path.isfile(full):
        ctx.bad("image %r does not exist" % dest)
        return ""
    data = read_text(full)
    for p in check_excalidraw_svg(data):
        ctx.bad("image %r: %s" % (dest, p))
    name = repo[len(pre):]
    ctx.diagrams[name] = data.encode("utf-8")
    return ('<figure class="diagram" data-kind="excalidraw"><div class="dz-wrap"><img class="dz-img" src="%sdiagrams/%s" '
            'alt="%s"></div></figure>' % (ctx.prefix, html.escape(name), html.escape(alt)))


def parse_link_tail(s, i):
    """s[i] is just after "]". Parse "(dest "title")"; return (dest, end) or None."""
    if i >= len(s) or s[i] != "(":
        return None
    j = i + 1
    while j < len(s) and s[j] in " \t":
        j += 1
    if j < len(s) and s[j] == "<":
        k = s.find(">", j)
        if k < 0:
            return None
        dest, j = s[j + 1:k], k + 1
    else:
        depth, k = 0, j
        while k < len(s):
            c = s[k]
            if c == "\\" and k + 1 < len(s):
                k += 2
                continue
            if c == "(":
                depth += 1
            elif c == ")":
                if depth == 0:
                    break
                depth -= 1
            elif c in " \t":
                break
            k += 1
        dest, j = s[j:k], k
    while j < len(s) and s[j] in " \t":
        j += 1
    if j < len(s) and s[j] in "\"'":
        q = s[j]
        k = s.find(q, j + 1)
        if k < 0:
            return None
        j = k + 1
        while j < len(s) and s[j] in " \t":
            j += 1
    if j >= len(s) or s[j] != ")":
        return None
    return re.sub(r"\\([!-/:-@\[-`{-~])", r"\1", dest), j + 1


def inline(ctx, text):
    holes = []

    def hole(h):
        holes.append(h)
        return "\x00%d\x00" % (len(holes) - 1)

    out, i, n = [], 0, len(text)
    while i < n:
        c = text[i]
        if c == "\\" and i + 1 < n and text[i + 1] in "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~":
            out.append(hole(html.escape(text[i + 1])))
            i += 2
        elif c == "`":
            m = re.match(r"`+", text[i:])
            run = m.group(0)
            k = text.find(run, i + len(run))
            while k >= 0 and text[k + len(run):k + len(run) + 1] == "`":
                k = text.find(run, k + len(run) + 1)
            if k < 0:
                out.append(run)
                i += len(run)
            else:
                code = text[i + len(run):k].replace("\n", " ")
                if len(code) > 2 and code[0] == " " and code[-1] == " " and code.strip():
                    code = code[1:-1]
                out.append(hole("<code>%s</code>" % html.escape(code)))
                i = k + len(run)
        elif c == "!" and text[i + 1:i + 2] == "[" or c == "[":
            is_img = c == "!"
            start = i + (2 if is_img else 1)
            depth, k = 1, start
            while k < n and depth:
                if text[k] == "\\":
                    k += 2
                    continue
                if text[k] == "[":
                    depth += 1
                elif text[k] == "]":
                    depth -= 1
                k += 1
            tail = parse_link_tail(text, k) if depth == 0 else None
            if tail is None:
                out.append(c)
                i += 1
                continue
            label, (dest, end) = text[start:k - 1], tail
            if is_img:
                alt = re.sub(r"[*_`]", "", label)
                out.append(hole(render_image(ctx, alt, dest)))
            else:
                out.append(hole('<a href="%s">%s</a>' % (html.escape(link_dest(ctx, dest)), inline(ctx, label))))
            i = end
        elif c == "<":
            m = re.match(r"<([A-Za-z][A-Za-z0-9+.-]*:[^\s<>]*)>", text[i:])
            if m:
                url = m.group(1)
                try:
                    check_external(url)
                    out.append(hole('<a href="%s">%s</a>' % (html.escape(url), html.escape(url))))
                except ValueError as e:
                    ctx.bad("link: %s" % e)
                i += m.end()
            else:
                out.append("&lt;")
                i += 1
        else:
            out.append(html.escape(c, quote=False))
            i += 1
    s = "".join(out)
    s = re.sub(r"\*\*(?=\S)(.+?)(?<=\S)\*\*", r"<strong>\1</strong>", s)
    s = re.sub(r"(?<![\w])__(?=\S)(.+?)(?<=\S)__(?![\w])", r"<strong>\1</strong>", s)
    s = re.sub(r"(?<![\w*])\*(?=[^\s*])(.+?)(?<=[^\s*])\*(?![\w*])", r"<em>\1</em>", s)
    s = re.sub(r"(?<![\w])_(?=[^\s_])(.+?)(?<=[^\s_])_(?![\w])", r"<em>\1</em>", s)
    s = re.sub(r"~~(?=\S)(.+?)(?<=\S)~~", r"<del>\1</del>", s)
    return re.sub("\x00(\\d+)\x00", lambda m: holes[int(m.group(1))], s)


def plain_inline(text):
    return re.sub(r"[*_`~]|\[|\]\([^)]*\)", "", text)


def heading_id(ctx, text):
    base = re.sub(r"[^\w\s-]", "", plain_inline(text).lower()).strip()
    base = re.sub(r"\s+", "-", base) or "section"
    n = ctx.ids.get(base, 0)
    ctx.ids[base] = n + 1
    return base if n == 0 else "%s-%d" % (base, n)


FENCE = re.compile(r"^( {0,3})(`{3,}|~{3,})\s*([^`\s]*)[^`]*$")
HEADING = re.compile(r"^ {0,3}(#{1,6})\s+(.*?)(?:\s+#+)?\s*$")
HR = re.compile(r"^ {0,3}([-*_])(?:\s*\1){2,}\s*$")
LIST_ITEM = re.compile(r"^( *)([-*+]|\d{1,9}[.)])( +|$)(.*)$")
TABLE_DELIM = re.compile(r"^\s*\|?\s*:?-{1,}:?\s*(\|\s*:?-{1,}:?\s*)*\|?\s*$")


def render_blocks(ctx, lines):
    out, i, n = [], 0, len(lines)

    def starts_block(k):
        s = lines[k]
        return bool(FENCE.match(s) or HEADING.match(s) or HR.match(s) or s.lstrip().startswith(">")
                    or (LIST_ITEM.match(s) and LIST_ITEM.match(s).group(4).strip()))

    while i < n:
        line = lines[i]
        if not line.strip():
            i += 1
            continue
        m = FENCE.match(line)
        if m:
            ind, fence, lang = len(m.group(1)), m.group(2), m.group(3)
            body, i = [], i + 1
            while i < n and not (lines[i].strip().startswith(fence[0] * len(fence))
                                 and set(lines[i].strip()) == {fence[0]}):
                body.append(lines[i][ind:] if lines[i][:ind].strip() == "" else lines[i])
                i += 1
            i += 1
            code = "\n".join(body) + ("\n" if body else "")
            if lang == "mermaid":
                ctx.mermaid = True
                out.append('<figure class="diagram" data-kind="mermaid"><div class="dz-wrap"><pre class="mermaid-src">%s'
                           '</pre></div></figure>' % html.escape(code))
            else:
                cls = ' class="language-%s"' % html.escape(lang) if lang else ""
                out.append("<pre><code%s>%s</code></pre>" % (cls, html.escape(code)))
            continue
        m = HEADING.match(line)
        if m:
            level, text = len(m.group(1)), m.group(2)
            out.append('<h%d id="%s">%s</h%d>' % (level, html.escape(heading_id(ctx, text)), inline(ctx, text), level))
            i += 1
            continue
        if HR.match(line):
            out.append("<hr>")
            i += 1
            continue
        if line.lstrip().startswith(">"):
            quote = []
            while i < n and lines[i].lstrip().startswith(">"):
                quote.append(re.sub(r"^\s*> ?", "", lines[i]))
                i += 1
            out.append("<blockquote>\n%s\n</blockquote>" % render_blocks(ctx, quote))
            continue
        if "|" in line and i + 1 < n and TABLE_DELIM.match(lines[i + 1]) and "-" in lines[i + 1]:
            head = split_row(line)
            if len(head) == len(split_row(lines[i + 1])):
                aligns = []
                for d in split_row(lines[i + 1]):
                    aligns.append("left" if d.startswith(":") and not d.endswith(":") else
                                  "right" if d.endswith(":") and not d.startswith(":") else
                                  "center" if d.startswith(":") and d.endswith(":") else "")
                i += 2
                rows = []
                while i < n and lines[i].strip() and "|" in lines[i]:
                    rows.append(split_row(lines[i]))
                    i += 1

                def td(tag, k, text):
                    a = ' align="%s"' % aligns[k] if k < len(aligns) and aligns[k] else ""
                    return "<%s%s>%s</%s>" % (tag, a, inline(ctx, text), tag)

                t = ["<table>", "<thead>", "<tr>"] + [td("th", k, c) for k, c in enumerate(head)] + ["</tr>", "</thead>"]
                if rows:
                    t.append("<tbody>")
                    for r in rows:
                        r = (r + [""] * len(head))[:len(head)]
                        t += ["<tr>"] + [td("td", k, c) for k, c in enumerate(r)] + ["</tr>"]
                    t.append("</tbody>")
                t.append("</table>")
                out.append("\n".join(t))
                continue
        m = LIST_ITEM.match(line)
        if m and (m.group(4).strip() or m.group(3) == ""):
            i = render_list(ctx, lines, i, out)
            continue
        if line.lstrip().startswith("<") and re.match(r"^\s*<(/?[A-Za-z][A-Za-z0-9-]*(\s|/?>|$)|!--)", line):
            while i < n and lines[i].strip():
                i += 1
            out.append("<!-- raw HTML omitted -->")
            continue
        para = [line.strip()]
        i += 1
        while i < n and lines[i].strip() and not starts_block(i) and not (
                "|" in lines[i] and i + 1 < n and TABLE_DELIM.match(lines[i + 1])):
            para.append(lines[i].strip())
            i += 1
        rendered = inline(ctx, "\n".join(para))
        if rendered.startswith("<figure") and rendered.endswith("</figure>") and rendered.count("<figure") == 1:
            out.append(rendered)  # a block element must not sit inside <p>
        else:
            out.append("<p>%s</p>" % rendered)
    return "\n".join(out)


def render_list(ctx, lines, i, out):
    n = len(lines)
    m = LIST_ITEM.match(lines[i])
    base, ordered = len(m.group(1)), m.group(2)[0].isdigit()
    start = int(re.match(r"\d+", m.group(2)).group(0)) if ordered else 1
    items, loose = [], False
    while i < n:
        m = LIST_ITEM.match(lines[i])
        if not m or len(m.group(1)) != base or m.group(2)[0].isdigit() != ordered:
            break
        content_indent = len(m.group(1)) + len(m.group(2)) + max(1, len(m.group(3)))
        body = [m.group(4)]
        i += 1
        blank = False
        while i < n:
            s = lines[i]
            if not s.strip():
                blank = True
                body.append("")
                i += 1
                continue
            indent = len(s) - len(s.lstrip(" "))
            nxt = LIST_ITEM.match(s)
            if indent >= content_indent:
                body.append(s[content_indent:])
            elif nxt and len(nxt.group(1)) <= indent and indent < content_indent:
                break
            elif not blank and not (FENCE.match(s) or HEADING.match(s) or HR.match(s)):
                body.append(s.strip())  # lazy continuation of the paragraph
            else:
                break
            blank = False
            i += 1
        while body and not body[-1].strip():
            body.pop()
        if "" in body[:-1] and any(b.strip() for b in body[body.index("") + 1:]) and \
                not any(LIST_ITEM.match(b) for b in body[body.index("") + 1:body.index("") + 2]):
            loose = True
        items.append(body)
        j = i
        while j < n and not lines[j].strip():
            j += 1
        if j < n and j != i:
            nm = LIST_ITEM.match(lines[j])
            if nm and len(nm.group(1)) == base and nm.group(2)[0].isdigit() == ordered:
                loose = True
                i = j
            else:
                break
    tag = "ol" if ordered else "ul"
    attr = ' start="%d"' % start if ordered and start != 1 else ""
    parts = ["<%s%s>" % (tag, attr)]
    for body in items:
        inner = render_blocks(ctx, body)
        if not loose:
            inner = re.sub(r"^<p>(.*?)</p>(\n|$)", r"\1\2", inner, count=1, flags=re.S) if inner.startswith("<p>") else inner
        parts.append("<li>%s</li>" % inner)
    parts.append("</%s>" % tag)
    out.append("\n".join(parts))
    return i


def plain_text(body_html):
    s = re.sub(r'(?s)<figure class="diagram" data-kind="mermaid">.*?</figure>', " ", body_html)
    s = re.sub(r"(?s)<[^>]*>", " ", s)
    return " ".join(html.unescape(s).split())


# -------------------------------------------------------------- page layout

NAV_FILE = "nav.yaml"


def load_nav(root, pages):
    """Read src/nav.yaml: [{group, pages: [{page, label?, children?}]}]. Returns
    (groups, order, problems). groups is [(name, [node])], node = (page, label, [node]);
    order is every page in sidebar order, for previous/next. A page missing from the
    file, listed twice, or named but absent is an error: nothing is dropped silently."""
    path = os.path.join(root, HANDBOOK, "src", NAV_FILE)
    rel = "%s/src/%s" % (HANDBOOK, NAV_FILE)
    try:
        raw = parse_yaml(read_text(path))
    except (OSError, ValueError, UnicodeDecodeError) as e:
        return [], [], ["%s: %s" % (rel, e)]
    problems, seen, order = [], set(), []
    by_rel = {p.src_rel(): p for p in pages}

    def node(item, where):
        if not isinstance(item, dict) or not isinstance(item.get("page"), str):
            problems.append("%s: %s needs a page: <path>" % (rel, where))
            return None
        for k in item:
            if k not in ("page", "label", "children"):
                problems.append("%s: %s: unknown key %r" % (rel, item["page"], k))
        pg = item["page"]
        if pg not in by_rel:
            problems.append("%s: %s is not a handbook page" % (rel, pg))
            return None
        if pg in seen:
            problems.append("%s: %s is listed more than once" % (rel, pg))
            return None
        seen.add(pg)
        order.append(by_rel[pg])
        label = item.get("label") or by_rel[pg].front["title"]
        kids = item.get("children", [])
        if kids == "":
            kids = []
        if not isinstance(kids, list):
            problems.append("%s: %s: children must be a list" % (rel, pg))
            kids = []
        return (pg, label, [n for n in (node(k, "child of " + pg) for k in kids) if n])

    groups = []
    if not isinstance(raw, list):
        return [], [], ["%s: must be a list of groups" % rel]
    for g in raw:
        if not isinstance(g, dict) or not isinstance(g.get("group"), str) or not isinstance(g.get("pages"), list):
            problems.append("%s: each entry needs group: <name> and pages: [...]" % rel)
            continue
        groups.append((g["group"], [n for n in (node(i, "group " + g["group"]) for i in g["pages"]) if n]))
    for p in pages:
        if p.src_rel() not in seen:
            problems.append("%s: %s has no place in the sidebar" % (rel, p.src_rel()))
    return groups, order, problems


def nav_html(groups, current, prefix, by_rel):
    """Collapsible sidebar. A group or parent holding the current page is open."""
    def has(n):
        return n[0] == current or any(has(k) for k in n[2])

    def link(n):
        cur = n[0] == current
        return '<a href="%s"%s>%s</a>' % (esc(prefix + by_rel[n[0]].out()),
                                          ' aria-current="page"' if cur else "", esc(n[1]))

    def render(n):
        if not n[2]:
            return '<li%s>%s</li>' % (' class="current"' if n[0] == current else "", link(n))
        return '<li%s><details%s><summary>%s</summary><ul>%s</ul></details></li>' % (
            ' class="current"' if n[0] == current else "", " open" if has(n) else "", link(n),
            "".join(render(k) for k in n[2]))

    o = []
    for name, nodes in groups:
        o.append('<details class="nav-group"%s><summary>%s</summary><ul>%s</ul></details>' % (
            " open" if any(has(n) for n in nodes) else "", esc(name), "".join(render(n) for n in nodes)))
    return "".join(o)


def esc(s):
    return html.escape(s, quote=True)


def render_page(p, pages, nav, order, body, has_mermaid, stamp):
    prefix = "" if p.section == HOME else "../"
    o = ["<!DOCTYPE html>", '<html lang="en">', "<head>", '<meta charset="utf-8">',
         "<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'self'; script-src 'self'; "
         "style-src 'self' 'unsafe-inline'; img-src 'self'; object-src 'none'\">",
         '<meta name="viewport" content="width=device-width, initial-scale=1">',
         "<title>%s - Nava handbook</title>" % esc(p.front["title"]),
         '<link rel="stylesheet" href="%sassets/handbook.css">' % prefix, "</head>",
         '<body data-root="%s">' % prefix, '<aside class="sidebar">',
         '<a class="brand" href="%sindex.html">Nava handbook</a>' % prefix,
         '<div class="search"><input id="hb-q" type="search" placeholder="Search the handbook" autocomplete="off" '
         'aria-label="Search"><ul id="hb-results" hidden></ul></div>', '<nav aria-label="Sections">']
    o.append(nav_html(nav, p.src_rel(), prefix, {q.src_rel(): q for q in pages}))
    o += ["</nav>", "</aside>", "<main>"]
    if p.section != HOME:
        o.append('<nav class="crumbs" aria-label="Breadcrumb"><a href="%sindex.html">Handbook</a> / '
                 '<a href="%s%s/index.html">%s</a> / <span>%s</span></nav>' % (
                     prefix, prefix, p.section, esc(p.section), esc(p.front["title"])))
    if p.front["normative"]:
        href = prefix + "../../" + p.front["normative"]
        o.append('<p class="banner">Summary. The normative text is the linked <a href="%s"><code>%s</code></a>.</p>' % (
            esc(href), esc(p.front["normative"])))
    if p.front["status"] == "in-progress":
        o.append('<p class="badge">In progress: not on main yet</p>')
    if p.front["build"] == "interptest":
        o.append('<p class="badge">Registered only in the <code>interptest</code> build; not running in the stack</p>')
    o += ["<article>", '<h1 class="page-title">%s</h1>' % esc(p.front["title"]), body, "</article>"]
    if p in order:
        i = order.index(p)
        pn = ['<nav class="pager" aria-label="Previous and next page">']
        pn.append('<a class="prev" href="%s">&larr; %s</a>' % (esc(prefix + order[i - 1].out()), esc(order[i - 1].front["title"])) if i else "<span></span>")
        pn.append('<a class="next" href="%s">%s &rarr;</a>' % (esc(prefix + order[i + 1].out()), esc(order[i + 1].front["title"])) if i + 1 < len(order) else "<span></span>")
        o.append("".join(pn) + "</nav>")
    bl = backlinks(p, pages)
    if bl:
        o.append('<section class="backlinks"><h2>Also named by</h2>')
        for label, others in bl:
            o.append("<h3>%s</h3><ul>%s</ul>" % (esc(label), "".join(
                '<li><a href="%s">%s</a></li>' % (esc(prefix + q.out()), esc(q.front["title"])) for q in others)))
        o.append("</section>")
    o += ['<footer><p class="hb-footer">%s</p></footer>' % esc(stamp), "</main>",
          '<script src="%sassets/search-index.js"></script>' % prefix]
    if has_mermaid:
        o.append('<script src="%sassets/mermaid.min.js"></script>' % prefix)
    o += ['<script src="%sassets/handbook.js"></script>' % prefix, "</body>", "</html>", ""]
    return "\n".join(o)


def search_index_js(entries):
    """A script, not a JSON file: fetch() is blocked on file://. The text can never
    close the script element, open "<!--" or break a JS string."""
    data = json.dumps(entries, ensure_ascii=False, separators=(",", ":"))
    for ch, rep in (("<", "\\u003c"), (">", "\\u003e"), ("&", "\\u0026"),
                    ("\u2028", "\\u2028"), ("\u2029", "\\u2029")):
        data = data.replace(ch, rep)
    return ("window.HB_SEARCH = " + data + ";\n").encode("utf-8")


def short_sha(sha):
    return sha[:12]


SHA_RE = re.compile(r"^[0-9a-f]{7,40}$")
DATE_RE = re.compile(r"^\d{4}-\d{2}-\d{2}$")


def build(root, sha, date, registry=None):
    """Render the whole handbook in memory: {path relative to docs/handbook: bytes}.
    Every problem is collected and raised together, each naming page and reference."""
    problems = []
    if not SHA_RE.match(sha or ""):
        problems.append("stamp sha %r is not a 7-40 digit lower-case hex commit" % sha)
    if not DATE_RE.match(date or ""):
        problems.append("stamp date %r is not YYYY-MM-DD" % date)
    facts = Facts(root, registry or GoRegistry(root))
    problems += facts.problems
    pages, pp = load_pages(root)
    problems += pp
    by_rel = {p.src_rel(): p for p in pages}
    if "index.md" not in by_rel:
        problems.append("docs/handbook/src/index.md: the home page is missing")
    nav, order, np_ = load_nav(root, pages)
    problems += np_
    stamp = "Content generated against main @ %s (%s)" % (short_sha(sha or ""), date)
    out, diagrams, entries = {}, {}, []
    for p in pages:
        problems += check_refs(facts, p)
        prefix = "" if p.section == HOME else "../"
        expanded, gp = expand_gen(facts, p.body)
        problems += ["%s: %s" % (p.src, g) for g in gp]
        ctx = Ctx(facts, p, by_rel, prefix, diagrams)
        body = render_blocks(ctx, expanded.split("\n"))
        problems += ctx.problems
        out[p.out()] = render_page(p, pages, nav, order, body, ctx.mermaid, stamp).encode("utf-8")
        entries.append({"url": p.out(), "title": p.front["title"], "section": p.section, "text": plain_text(body)})
    if problems:
        raise BuildError(sorted(problems))
    for name, data in diagrams.items():
        out["diagrams/" + name] = data
    out["assets/search-index.js"] = search_index_js(entries)
    for a in ("handbook.css", "handbook.js"):
        with open(os.path.join(HERE, "assets", a), "rb") as f:
            out["assets/" + a] = f.read().replace(b"\r\n", b"\n")
    mermaid = os.path.join(root, HANDBOOK, "assets", "mermaid.min.js")
    if not os.path.exists(mermaid):
        raise BuildError(["docs/handbook/assets/mermaid.min.js: the pinned Mermaid is missing"])
    with open(mermaid, "rb") as f:
        out["assets/mermaid.min.js"] = f.read()
    problems = offline_violations(out)
    if problems:
        raise BuildError(problems)
    return out


# ------------------------------------------------------------ offline check
# The handbook must open from file:// with no network request. Plain <a href>
# to GitHub is allowed: an anchor loads nothing. The pinned mermaid.min.js is a
# vendored bundle holding http(s) strings (XML namespaces, upstream doc links)
# that are never fetched; it is skipped, and the page CSP (script-src 'self')
# stops it loading more. search-index.js is page text as data (a page may quote
# a URL or fetch() in prose), so it is skipped too.

LOADING_TAG = re.compile(r"(?is)<(script|img|link|iframe|frame|embed|object|source|video|audio|track|input|image|use|meta)\b[^>]*>")
REMOTE_ATTR = re.compile(r"(?is)\b(?:src|href|data|srcset|poster|xlink:href|action|formaction)\s*=\s*[\"']?\s*(?:https?:)?//")
REMOTE_REFRESH = re.compile(r"(?is)http-equiv\s*=\s*[\"']?refresh")
CSS_IMPORT = re.compile(r"(?is)@import\b")
CSS_URL = re.compile(r"(?is)url\(\s*[\"']?\s*(?:https?:)?//")
JS_NETWORK = re.compile(r"\b(?:fetch|importScripts|sendBeacon)\s*\(|XMLHttpRequest|new\s+(?:WebSocket|EventSource)\b")
JS_REMOTE = re.compile(r"""(?i)["'`]\s*(?:https?:)?//[a-z0-9]""")


def offline_file_violations(name, data):
    s = data.decode("utf-8", "replace") if isinstance(data, bytes) else data
    out = []
    if name.endswith(".html"):
        for m in LOADING_TAG.finditer(s):
            if REMOTE_ATTR.search(m.group(0)) or REMOTE_REFRESH.search(m.group(0)):
                out.append("%s: remote load in %s" % (name, m.group(0)))
        out += ["%s: %s" % (name, m.group(0)) for m in CSS_IMPORT.finditer(s)]
        out += ["%s: %s" % (name, m.group(0)) for m in CSS_URL.finditer(s)]
        for want in ("default-src 'self'", "script-src 'self'", "object-src 'none'", "style-src 'self'"):
            if want not in s:
                out.append("%s: the page lacks the CSP %s" % (name, want))
        if "<script>" in s:
            out.append("%s: has an inline script" % name)
    elif name.endswith(".css"):
        out += ["%s: %s" % (name, m.group(0)) for m in CSS_IMPORT.finditer(s)]
        out += ["%s: %s" % (name, m.group(0)) for m in CSS_URL.finditer(s)]
    elif name.endswith(".js"):
        out += ["%s: %s" % (name, m.group(0)) for m in JS_NETWORK.finditer(s)]
        out += ["%s: remote string %s" % (name, m.group(0)) for m in JS_REMOTE.finditer(s)]
    return out


def offline_violations(output):
    out = []
    for name in sorted(output):
        if name in ("assets/mermaid.min.js", "assets/search-index.js"):
            continue  # vendored bundle; page text as data
        out += offline_file_violations(name, output[name])
    return out


# ----------------------------------------------------------------- writing

# Top-level directories under docs/handbook that are written by hand: the page
# sources, this generator, and the example record types (TICK-789).
HAND_AUTHORED_DIRS = ("src", "build", "examples")


def generated_files(base):
    found = set()
    for dirpath, dirs, files in os.walk(base):
        rel_dir = os.path.relpath(dirpath, base).replace(os.sep, "/")
        if rel_dir == ".":
            dirs[:] = [d for d in dirs if d not in HAND_AUTHORED_DIRS]
        for f in files:
            rel = f if rel_dir == "." else rel_dir + "/" + f
            if rel != "README.md":
                found.add(rel)
    return found


def is_generated_name(rel):
    """Only these paths are the build's own: section pages, index.html, the three
    generated assets and copied diagrams. Anything else under docs/handbook is
    never deleted by a build; --check reports it instead."""
    if rel in ("index.html", "assets/handbook.css", "assets/handbook.js", "assets/search-index.js"):
        return True
    parts = rel.split("/")
    if len(parts) == 2 and parts[0] in SECTIONS and parts[1].endswith(".html"):
        return True
    return len(parts) == 2 and parts[0] == "diagrams" and parts[1].endswith(".svg")


def write_output(root, output):
    base = os.path.join(root, HANDBOOK)
    for rel in sorted(generated_files(base)):
        if rel in output or not is_generated_name(rel):
            if rel not in output and rel != "assets/mermaid.min.js":
                print("handbook: leaving %s/%s alone: the build does not own it" % (HANDBOOK, rel), file=sys.stderr)
            continue
        os.remove(os.path.join(base, *rel.split("/")))
    for rel, data in output.items():
        p = os.path.join(base, *rel.split("/"))
        os.makedirs(os.path.dirname(p), exist_ok=True)
        if os.path.exists(p):
            with open(p, "rb") as f:
                if f.read() == data:
                    continue
        with open(p, "wb") as f:
            f.write(data)


STAMP_RE = re.compile(rb"Content generated against main @ [^<]*")
STAMP_SHA_RE = re.compile(rb"Content generated against main @ ([0-9a-f]{7,40}) \(")
PIN_RE = re.compile(r"(?m)^\| `mermaid`[^\n]*sha256 `([0-9a-f]{64})`")


def normalise(data):
    """Drop the footer's sha and date, so a moving main never makes the pages stale."""
    return STAMP_RE.sub(b"Content generated against main @ STAMP", data)


def no_rules(rel, data):
    """The sensitivity-scanner hook (HB-17, TICK-735): one finding string per
    problem. The shipped rule set is empty."""
    return []


class Git:
    def __init__(self, root):
        self.root = root

    def run(self, *args):
        return subprocess.run(["git"] + list(args), cwd=self.root, capture_output=True, text=True, check=True).stdout.strip()

    def is_ancestor(self, sha):
        r = subprocess.run(["git", "merge-base", "--is-ancestor", sha, "HEAD"], cwd=self.root,
                           capture_output=True, text=True)
        if r.returncode in (0, 1):
            return r.returncode == 0
        raise RuntimeError("git merge-base --is-ancestor: %s (CI lint needs fetch-depth: 0)" % r.stderr.strip())


def check(root, git=None, scanner=no_rules, registry=None):
    """Rebuild in memory and compare with the committed files. Returns problems."""
    out = build(root, "0000000", "1970-01-01", registry)
    base = os.path.join(root, HANDBOOK)
    have = generated_files(base)
    problems = []
    for rel in sorted(out):
        p = os.path.join(base, *rel.split("/"))
        if not os.path.exists(p):
            problems.append("%s/%s is missing; run `task handbook` and commit it" % (HANDBOOK, rel))
        else:
            with open(p, "rb") as f:
                if normalise(f.read()) != normalise(out[rel]):
                    problems.append("%s/%s is stale; run `task handbook` and commit it" % (HANDBOOK, rel))
        have.discard(rel)
    for rel in sorted(have):
        problems.append("%s/%s is not generated by the build; remove it" % (HANDBOOK, rel))
    problems += check_mermaid_pin(root)
    problems += check_stamp(base, git)
    if scanner:
        scanned = [(rel, out[rel]) for rel in sorted(out)]
        for extra in ("src/database/schema.json",):
            p = os.path.join(base, *extra.split("/"))
            if os.path.exists(p):
                with open(p, "rb") as f:
                    scanned.append((extra, f.read()))
        d = os.path.join(base, "src", "diagrams")
        if os.path.isdir(d):
            for name in sorted(os.listdir(d)):
                if name.endswith(".svg"):
                    with open(os.path.join(d, name), "rb") as f:
                        scanned.append(("src/diagrams/" + name, f.read()))
        for rel, data in scanned:
            for finding in scanner(rel, data):
                problems.append("sensitivity scan: %s: %s" % (rel, finding))
    return problems


def check_mermaid_pin(root):
    try:
        pins = read_text(os.path.join(root, "docs", "pins.md"))
    except OSError as e:
        return ["docs/pins.md: %s" % e]
    m = PIN_RE.search(pins)
    if not m:
        return ["docs/pins.md has no `mermaid` row with a sha256"]
    with open(os.path.join(root, HANDBOOK, "assets", "mermaid.min.js"), "rb") as f:
        got = hashlib.sha256(f.read()).hexdigest()
    if got != m.group(1):
        return ["docs/handbook/assets/mermaid.min.js has sha256 %s, docs/pins.md pins %s" % (got, m.group(1))]
    return []


def check_stamp(base, git):
    p = os.path.join(base, "index.html")
    if not os.path.exists(p):
        return []
    with open(p, "rb") as f:
        m = STAMP_SHA_RE.search(f.read())
    if not m:
        return ["docs/handbook/index.html has no footer stamp"]
    if git is None:
        return []
    sha = m.group(1).decode()
    try:
        ok = git.is_ancestor(sha)
    except (RuntimeError, OSError) as e:
        return ["footer sha %s: %s" % (sha, e)]
    if not ok:
        return ["footer sha %s is not an ancestor of HEAD; rebuild with `task handbook` on a branch that contains it" % sha]
    return []


# --------------------------------------------------------------------- CLI

def main(argv=None):
    ap = argparse.ArgumentParser(description="Build the product handbook (docs/handbook).")
    ap.add_argument("--root", default=ROOT, help="repository root")
    ap.add_argument("--sha", default=os.environ.get("HANDBOOK_SHA", ""),
                    help="main commit the content is generated against (default $HANDBOOK_SHA, else git merge-base HEAD origin/main)")
    ap.add_argument("--date", default=os.environ.get("HANDBOOK_DATE", ""),
                    help="date of that commit, YYYY-MM-DD (default $HANDBOOK_DATE, else the commit's date)")
    ap.add_argument("--check", action="store_true", help="fail when the committed handbook is stale")
    ap.add_argument("--capture-migrations", action="store_true",
                    help="rewrite %s from git history (needs origin/main), then build" % MIGRATION_HISTORY)
    ap.add_argument("--completeness", action="store_true",
                    help="print the product completeness and go-live percentages, and write nothing")
    args = ap.parse_args(argv)
    if args.completeness and (args.check or args.capture_migrations):
        ap.error("--completeness cannot be combined with --check or --capture-migrations")
    root = os.path.abspath(args.root)
    git = Git(root)
    try:
        if args.completeness:
            print_completeness(root)
            return 0
        if args.capture_migrations:
            n = capture_migrations(root, git)
            print("handbook: captured the history of %d migrations" % n)
        if args.check:
            problems = check(root, git)
            for p in problems:
                print("handbook:", p, file=sys.stderr)
            if problems:
                return 1
            print("handbook: ok")
            return 0
        sha, date = args.sha, args.date
        if not sha:
            try:
                sha = git.run("merge-base", "HEAD", "origin/main")
            except (subprocess.CalledProcessError, OSError) as e:
                print("handbook: cannot find the main commit (git merge-base HEAD origin/main failed); "
                      "pass --sha or set HANDBOOK_SHA: %s" % e, file=sys.stderr)
                return 2
        if not date:
            try:
                date = git.run("show", "-s", "--format=%cs", sha)
            except (subprocess.CalledProcessError, OSError) as e:
                print("handbook: cannot read the date of %s; pass --date or set HANDBOOK_DATE: %s" % (sha, e), file=sys.stderr)
                return 2
        output = build(root, sha, date)
        write_output(root, output)
        print("handbook: wrote %d files under docs/handbook" % len(output))
        return 0
    except BuildError as e:
        print("handbook:", e, file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
