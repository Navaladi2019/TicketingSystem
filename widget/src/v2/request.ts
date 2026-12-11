import { NavaProblem, PRINCIPALS_MAX_IDS } from "@nava/sdk";
import type { Comment, RecordChange, RecordTransition } from "@nava/sdk";
import { V2Element, defineOnce, el } from "./base.ts";
import { CLOSED, titleOf } from "./my-requests.ts";

import { optionsOf } from "../render.ts";
import type { JsonSchema } from "../render.ts";

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);
const sub = (schema: JsonSchema | undefined, key: string): JsonSchema | undefined => {
  const p = (schema as { properties?: Record<string, unknown> } | undefined)?.properties?.[key];
  return isObj(p) ? (p as JsonSchema) : undefined;
};
const titleIn = (schema: JsonSchema | undefined, key: string): string => {
  const t = sub(schema, key)?.title;
  return typeof t === "string" && t ? t : key === "state" ? "Status" : key;
};
/** One value as text (SEC-S3: always text): a choice shows its title, an object its titled members, a removed value readable words. */
export function valueText(schema: JsonSchema | undefined, v: unknown, removed = ""): string {
  if (v === undefined || v === null) return removed;
  if (isObj(v)) return Object.entries(v).map(([k, x]) => `${titleIn(schema, k)}: ${valueText(sub(schema, k), x, removed)}`).join(", ");
  if (Array.isArray(v)) return v.map((x) => valueText(schema && isObj((schema as { items?: unknown }).items) ? ((schema as { items: JsonSchema }).items) : undefined, x, removed)).join(", ");
  const opt = schema ? optionsOf(schema)?.find((o) => o.value === v) : undefined;
  if (opt) return opt.label;
  return typeof v === "string" ? v : JSON.stringify(v);
}
/** A JSON pointer ("/data/address/city") as its decoded segments (RFC 6901: ~1 is "/", ~0 is "~"). */
export function pointerSegments(p: string): string[] {
  return p.split("/").slice(p.startsWith("/") ? 1 : 0).map((x) => x.replaceAll("~1", "/").replaceAll("~0", "~"));
}
const walk = (obj: unknown, segs: string[]): unknown => segs.reduce<unknown>((o, k) => (isObj(o) ? o[k] : undefined), obj);
/** A readable, browser-locale time inside <time datetime>. */
const timeEl = (iso: string): HTMLElement => {
  const t = el("time", "entry-time", Number.isNaN(Date.parse(iso)) ? iso : new Date(iso).toLocaleString());
  t.setAttribute("datetime", iso);
  return t;
};

/** `Accept-Language` from the browser locale (plan C5): the user's list, in order, with descending weights. */
export function acceptLanguage(): string | undefined {
  const nav = (globalThis as { navigator?: { languages?: readonly string[]; language?: string } }).navigator;
  const langs = nav?.languages?.length ? nav.languages : nav?.language ? [nav.language] : [];
  if (langs.length === 0) return undefined;
  return langs.map((l, i) => (i === 0 ? l : `${l};q=${Math.max(0.1, 1 - i * 0.1).toFixed(1)}`)).join(",");
}

/**
 * `<nava-request entity record-id>` (ADR-007-A2 A2-3): one request, with its public timeline, a comment composer, Details and the actions.
 * Server truth (A2-2): only keys the API returned are shown, work notes are never asked for, and the actions are exactly `GET .../transitions`.
 * Everything a session holds (record, timeline, actions, an unsent comment, retry keys) lives in one `load` closure, so sign-out, a user switch
 * or a changed attribute drops all of it, and a response that arrives later is ignored.
 */
export class NavaRequest extends V2Element {
  static observedAttributes = ["base-url", "entity", "record-id"];

  protected configProblem(): string | undefined {
    return this.missing(["entity", "record-id"]);
  }

  protected async load(current: () => boolean): Promise<void> {
    const entity = this.getAttribute("entity")!;
    const id = this.getAttribute("record-id")!;
    const client = this.client!;
    const skeleton = el("div", "skeleton");
    skeleton.setAttribute("role", "status");
    skeleton.setAttribute("aria-label", "Loading");
    this.root.replaceChildren(skeleton);

    const header = el("div", "header");
    const title = el("h2", "title");
    const status = el("span", "status");
    header.append(title, status);
    const notice = el("div", "banner");
    notice.setAttribute("role", "status");
    notice.hidden = true;
    const timeline = el("ol", "timeline");
    timeline.setAttribute("role", "list");
    const composerForm = el("form", "composer");
    const textarea = el("textarea", "input");
    textarea.setAttribute("aria-label", "Add a comment");
    const send = el("button", "button primary", "Add comment");
    send.setAttribute("type", "submit");
    composerForm.append(textarea, send);
    const detailsBox = el("dl", "details");
    const actionsBox = el("div", "actions");
    actionsBox.setAttribute("role", "group");

    let version = 0;
    let state = "";
    let shown = false; // the sections are on screen (the first load finished)
    let busy = false; // one write at a time
    let commentAttempt: { key: string; body: string } | undefined;
    let actionAttempt: { key: string; to: string; version: number } | undefined;

    const say = (text: string | undefined): void => {
      notice.textContent = text ?? "";
      notice.hidden = !text;
    };
    const notFound = (): void => {
      this.show("empty", "Not found", "status");
    };

    /** Follows `next_cursor` (50 per page) so a long request still shows its newest comment; bounded so a runaway cursor cannot loop. */
    const allPages = async <T>(page: (cursor?: string) => Promise<{ items: T[]; next_cursor?: string }>): Promise<{ items: T[] }> => {
      const items: T[] = [];
      let cursor: string | undefined;
      for (let i = 0; i < 100; i++) {
        const p = await page(cursor);
        items.push(...p.items);
        if (!p.next_cursor) break;
        cursor = p.next_cursor;
      }
      return { items };
    };
    const fetchAll = async () => {
      const lang = acceptLanguage();
      const [got, type, comments, history, transitions] = await Promise.all([
        client.records.get(entity, id),
        client.entityTypes.get(entity),
        allPages((cursor) => client.records.comments.list(entity, id, cursor ? { cursor } : {})),
        // Over 500 audit entries the API answers 422 history_too_long: the comments still show, with a note instead of the changes.
        allPages((cursor) => client.records.history(entity, id, cursor ? { cursor } : {})).catch((err: unknown) => {
          if (err instanceof NavaProblem && err.code === "history_too_long") return { items: [] as RecordChange[], unavailable: true };
          throw err;
        }),
        client.records.transitions.list(entity, id, lang ? { acceptLanguage: lang } : {}),
      ]);
      return { got, type, comments, history, transitions };
    };
    let meId: Promise<string | undefined> | undefined;
    // A failed GET /me is not kept: the next read tries again.
    const whoAmI = (): Promise<string | undefined> => {
      const p = (meId ??= client.me.get().then((m) => m.user_id, () => undefined));
      void p.then((v) => { if (v === undefined && meId === p) meId = undefined; });
      return p;
    };
    const names = new Map<string, string>(); // author id -> display name, kept for the session
    const nameAuthors = async (ids: string[]): Promise<void> => {
      const todo = [...new Set(ids)].filter((x) => !names.has(x));
      for (let i = 0; i < todo.length; i += PRINCIPALS_MAX_IDS) {
        try {
          for (const n of await client.principals.list(todo.slice(i, i + PRINCIPALS_MAX_IDS))) if (n.display_name) names.set(n.id, n.display_name);
        } catch { /* a name is a nicety: the element still loads, the author reads "User" */ }
      }
    };

    /** Reads everything again and redraws the sections together. Returns false when the view is gone or the record is. */
    const reload = async (): Promise<boolean> => {
      let data;
      try {
        data = await fetchAll();
      } catch (err) {
        if (!current()) return false;
        const p = this.emitError(err);
        if (!current()) return false; // a nava-error listener may sign out
        if (p instanceof NavaProblem && p.status === 404) {
          notFound();
          return false;
        }
        if (!shown) this.show("error-summary", p.detail || p.title || p.code, "alert");
        else say(p.detail || p.title || p.code);
        return false;
      }
      if (!current()) return false;
      const { got, type, comments, history, transitions } = data;
      const rec = got.record;
      version = got.version;
      state = rec.state ?? "";
      const schema = ((type as { form_schema?: unknown }).form_schema ?? type.schema) as JsonSchema | undefined;
      const me = await whoAmI();
      await nameAuthors((comments.items as Comment[]).filter((c) => c.visibility === "public" && c.author_id !== me).map((c) => c.author_id));
      if (!current()) return false;
      const label = (key: string): string => titleIn(schema, key);

      title.textContent = titleOf(rec);
      status.setAttribute("part", state && CLOSED.has(state.toLowerCase()) ? "status status-closed" : "status status-open");
      status.textContent = state;
      status.hidden = !state;

      const entries: { at: string; node: HTMLElement }[] = [];
      for (const c of comments.items as Comment[]) {
        if (c.visibility !== "public") continue; // a work note is never shown here
        const li = el("li", "entry comment");
        li.append(el("span", "entry-author", me && c.author_id === me ? "You" : names.get(c.author_id) ?? "User"), timeEl(c.created_at), el("p", undefined, c.body));
        entries.push({ at: c.created_at, node: li });
      }
      for (const ch of history.items as RecordChange[]) {
        if (ch.subject) continue; // comments are listed above; links are not part of this view
        const li = el("li", "entry change");
        li.append(el("span", "entry-author", ch.action === "create" ? "Request created" : "Updated"), timeEl(ch.at));
        if (ch.action === "update") {
          for (const pointer of ch.changed) {
            const segs = pointerSegments(pointer);
            const path = segs[0] === "data" ? segs.slice(1) : segs; // the record's own fields live under /data
            if (path.length === 0) continue;
            // The label is the first field's title; a nested change adds the member's title after it.
            let sch: JsonSchema | undefined = schema;
            const names = path.map((k) => { const n = titleIn(sch, k); sch = sub(sch, k); return n; });
            const after = ch.after as Record<string, unknown> | undefined;
            const value = walk(after, path); // `after` is the flat record body; only the `changed` pointers start with /data
            li.append(el("p", undefined, `${names.join(" / ")}: ${valueText(sch, value, "(removed)")}`));
          }
        }
        entries.push({ at: ch.at, node: li });
      }
      entries.sort((a, b) => Date.parse(a.at) - Date.parse(b.at));
      const nodes = entries.map((e) => e.node);
      if ((history as { unavailable?: boolean }).unavailable) nodes.unshift(el("li", "hint", "Change history is not available"));
      timeline.replaceChildren(...nodes);

      detailsBox.replaceChildren();
      for (const [k, v] of Object.entries(rec.data)) {
        const row = el("div", "details-row");
        row.append(el("dt", undefined, label(k)));
        const dd = el("dd");
        if (isObj(v)) {
          // An object field is a labelled group of rows with its members' titles: never raw JSON.
          const group = el("dl", "details");
          group.setAttribute("role", "group");
          group.setAttribute("aria-label", label(k));
          for (const [mk, mv] of Object.entries(v)) {
            const r = el("div", "details-row");
            r.append(el("dt", undefined, titleIn(sub(schema, k), mk)), el("dd", undefined, valueText(sub(sub(schema, k), mk), mv)));
            group.append(r);
          }
          dd.append(group);
        } else dd.textContent = valueText(sub(schema, k), v);
        row.append(dd);
        detailsBox.append(row);
      }

      actionsBox.replaceChildren();
      for (const t of transitions as RecordTransition[]) {
        const b = el("button", "button secondary", t.label);
        b.setAttribute("type", "button");
        b.addEventListener("click", () => void take(t.to, b));
        if (busy) b.setAttribute("disabled", ""); // a comment is being sent
        actionsBox.append(b);
      }
      actionsBox.hidden = transitions.length === 0; // an empty list shows no actions area
      return true;
    };

    const enableActions = (): void => {
      for (const b of Array.from(actionsBox.children)) b.removeAttribute("disabled");
    };
    const refocus = (button: HTMLElement): void => {
      // A re-read replaces the buttons: find the one that ran by its label, else the composer.
      ((Array.from(actionsBox.children).find((b) => b.textContent === button.textContent) as HTMLElement | undefined) ?? textarea).focus();
    };
    const take = async (to: string, button: HTMLElement): Promise<void> => {
      if (busy) return;
      busy = true;
      say(undefined);
      // The same action on the same version is a retry of that submission, so the key stays (I7).
      if (!actionAttempt || actionAttempt.to !== to || actionAttempt.version !== version) actionAttempt = { key: globalThis.crypto.randomUUID(), to, version };
      send.setAttribute("disabled", "");
      for (const b of Array.from(actionsBox.children)) b.setAttribute("disabled", "");
      try {
        const done = await client.records.transitions.take(entity, id, to, { version, idempotencyKey: actionAttempt.key });
        actionAttempt = undefined;
        if (!current()) return;
        const ok = await reload();
        if (!current()) return; // signed out during the re-read: nothing more is said to the host
        this.emit("nava-transitioned", { entity, record_id: id, state: done.state });
        enableActions();
        if (ok) refocus(button);
      } catch (err) {
        if (!current()) return;
        const p = this.emitError(err);
        if (!current()) return; // a nava-error listener may sign out
        if (p instanceof NavaProblem && p.status === 404) return notFound();
        if (p instanceof NavaProblem && (p.status === 403 || p.status === 412)) {
          say(p.status === 412 ? "This request changed. It has been refreshed." : "You can no longer do that.");
          actionAttempt = undefined;
          const ok = await reload();
          if (current()) {
            enableActions();
            if (ok) refocus(button);
          }
        } else {
          say(p.detail || p.title || p.code);
          enableActions();
        }
      } finally {
        busy = false;
        send.removeAttribute("disabled");
      }
    };

    composerForm.addEventListener("submit", (e) => {
      (e as Event).preventDefault?.();
      void comment();
    });
    const comment = async (): Promise<void> => {
      const body = textarea.value.trim();
      if (busy || !body) return;
      busy = true;
      say(undefined);
      // The same text as a failed attempt is a retry of it, so the key stays; edited text is a new comment (I7).
      if (!commentAttempt || commentAttempt.body !== body) commentAttempt = { key: globalThis.crypto.randomUUID(), body };
      send.setAttribute("disabled", "");
      for (const b of Array.from(actionsBox.children)) b.setAttribute("disabled", "");
      try {
        const added = await client.records.comments.add(entity, id, body, { visibility: "public", idempotencyKey: commentAttempt.key });
        commentAttempt = undefined;
        if (!current()) return; // signed out while sending: the next user's host hears nothing of it
        this.emit("nava-commented", { entity, record_id: id, comment_id: added.id });
        if (!current()) return; // a listener may have signed out
        if (textarea.value.trim() === body) textarea.value = ""; // text typed while sending stays
        await reload();
        if (current()) textarea.focus();
      } catch (err) {
        if (!current()) return;
        const p = this.emitError(err);
        if (!current()) return; // a nava-error listener may sign out
        if (p instanceof NavaProblem && p.status === 404) return notFound();
        if (p instanceof NavaProblem && (p.status === 403 || p.status === 412)) {
          say(p.status === 412 ? "This request changed. It has been refreshed." : "You can no longer comment.");
          commentAttempt = undefined;
          await reload();
        } else say(p.detail || p.title || p.code);
      } finally {
        busy = false;
        send.removeAttribute("disabled");
        enableActions();
      }
    };

    if (!(await reload())) return;
    this.root.replaceChildren(header, notice, timeline, composerForm, detailsBox, actionsBox);
    shown = true;
  }
}

defineRequest();
export function defineRequest(): void {
  defineOnce("nava-request", NavaRequest);
}
