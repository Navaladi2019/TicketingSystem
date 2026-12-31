// Admin / Workflow builder (Stitch Canvas e8d0989f9663482b88e05016247c6497, Outline, New workflow, Remove step dialog,
// Loading, Could not load, Draft changed by someone else 996a6de26dd44dd69af8debc2be3f960, and "Save and limit
// states"). Canvas and outline edit one draft; ./CheckPage checks and publishes it.
import * as React from "react"
import { Button, buttonVariants, Skeleton } from "@nava/ui"
import { CheckIcon, ExternalLinkIcon, InfoIcon, MinusIcon, PencilIcon, PlusIcon, ScanIcon, TriangleAlertIcon, Undo2Icon } from "lucide-react"

import { useI18n } from "~/i18n/i18n"
import { useT } from "~/i18n/i18n"
import { CheckPage, type Mark, type Unanswered } from "./CheckPage"
import { problemText } from "./check"
import { WorkflowError, type RecordType, type StepType, type WorkflowClient } from "./client"
import { connect, incoming, insertStep, MAX_STEPS, newHistory, push, readBody, redo, removeStep, replaceStep, undo, type History, type Ref, type Step } from "./model"
import { stepName, triggerName, useNarrow } from "./parts"
import { RemoveStepDialog, StepPanel } from "./StepPanel"
import { WorkflowCanvas, type CanvasHandle } from "./WorkflowCanvas"
import { WorkflowOutline } from "./WorkflowOutline"
import { LeaveDialog, NarrowPage } from "./Unsaved"
import { useDraftSaving, type Draft, type SaveTiming } from "./useDraftSaving"

interface Loaded {
  stepTypes: StepType[]
  records: RecordType[]
  zone: string
}

/** Where focus goes after a change: a new step's name field, a step in the view, or the workflow's name. */
type Focus = { name: string } | { step: string } | { heading: true }

export function BuilderPage({ client, workflowKey, onBack, onPublished, onUnsaved, leaving, timing }: {
  client: WorkflowClient
  workflowKey: string
  onBack(): void
  onPublished?(version: number): void
  /** True while leaving would drop a change the server does not hold, so the route asks first. */
  onUnsaved?(unsaved: boolean): void
  /** The route has held a navigation back: the person stays, or leaves and loses the change. */
  leaving?: { stay(): void; leave(): void } | undefined
  timing?: SaveTiming
}) {
  const t = useT()
  const { locale } = useI18n()
  const narrow = useNarrow()
  const [loaded, setLoaded] = React.useState<Loaded | "error" | "denied" | "missing" | null>(null)
  const [history, setHistory] = React.useState<History<Draft> | null>(null)
  const [view, setView] = React.useState<"canvas" | "outline">("canvas")
  const [selected, setSelected] = React.useState<string | null>(null)
  const [removing, setRemoving] = React.useState<string | null>(null)
  const [renaming, setRenaming] = React.useState(false)
  const [checking, setChecking] = React.useState(false)
  /** What the last check found, each with the step as it was, so a changed step loses its mark. */
  const [found, setFound] = React.useState<Array<{ problem: Mark; step: Step | undefined }>>([])
  const [announce, setAnnounce] = React.useState<"added" | "removed" | null>(null)
  const [focus, setFocus] = React.useState<Focus | null>(null)
  const canvas = React.useRef<CanvasHandle>(null)
  const onCheckPage = React.useRef(false)
  onCheckPage.current = checking
  const draft = history?.present
  const unanswered = React.useRef<Unanswered | null>(null)
  // A save the server took shows that an unanswered publish never happened: publishing removes the draft.
  const saver = useDraftSaving(client, workflowKey, draft, timing, () => (unanswered.current = null))
  const { reset } = saver

  // Aborted when the page is left, so the record types are not read on.
  const left = React.useRef<AbortController>(null)
  const load = React.useCallback(() => {
    setLoaded(null)
    const { signal } = left.current!
    client.whoami({ signal }).then(
      (me) => {
        // What a stopped load answers is nobody's: the page has gone on.
        if (signal.aborted) return
        if (!me.admin) return setLoaded("denied")
        // A body that does not read fails the load, as a lost connection does.
        // A 404 here means neither a draft nor a version: the address names no workflow of this organisation.
        let missing = false
        const read = client.draft(workflowKey, { signal }).then(
          ({ draft: d, etag }) => ({ draft: { ...d, body: readBody(d.body) } as Draft, etag }),
          (error: unknown) => {
            missing = error instanceof WorkflowError && error.status === 404
            throw error
          },
        )
        Promise.all([read, client.stepTypes({ signal }), client.recordTypes({ signal, recent: true })]).then(
          ([{ draft, etag }, stepTypes, records]) => {
            if (signal.aborted) return
            reset(draft, etag)
            setHistory(newHistory(draft))
            setLoaded({ stepTypes, records, zone: me.time_zone })
          },
          () => {
            if (!signal.aborted) setLoaded(missing ? "missing" : "error")
          },
        )
      },
      () => {
        if (!signal.aborted) setLoaded("error")
      },
    )
  }, [client, workflowKey, reset])
  React.useEffect(() => {
    const page = (left.current = new AbortController())
    load()
    return () => page.abort()
  }, [load])
  const missingHeading = React.useRef<HTMLHeadingElement>(null)
  React.useEffect(() => missingHeading.current?.focus(), [loaded])

  /** "Keep as a new draft" is on its way. */
  const [keeping, setKeeping] = React.useState(false)
  const [publishing, setPublishing] = React.useState(false)
  const unsaved = keeping || ["retrying", "failed", "conflict", "gone", "refused"].includes(saver.status.state)
  React.useEffect(() => {
    onUnsaved?.(unsaved)
  }, [unsaved])
  // A retry got through while the question was open: there is nothing left to ask.
  React.useEffect(() => {
    if (leaving && !unsaved) leaving.stay()
  }, [leaving, unsaved])
  const stopped = saver.status.state === "conflict" || saver.status.state === "gone"
  // The check page has nothing to show once saving has stopped: the builder says why.
  const refused = saver.status.state === "refused"
  if (checking && (stopped || refused)) setChecking(false)

  // Below 1024px, and for an auditor, a link to a draft opens the list (specs, "Layout by width"). A narrow window
  // does not close the builder over an unsaved change, or over a publish that has no answer.
  const held = unsaved || publishing || unanswered.current !== null
  const leave = (narrow && !held) || loaded === "denied"
  React.useEffect(() => {
    if (leave) onBack()
  }, [leave, onBack])

  // Menus and dialogs give focus back to their button when they close, so this waits until they have.
  React.useEffect(() => {
    if (!focus) return
    const selector = "heading" in focus ? "[data-builder-heading]" : "name" in focus ? `[data-step-name="${CSS.escape(focus.name)}"]` : `[data-step-key="${CSS.escape(focus.step)}"]`
    const timer = setTimeout(() => {
      document.querySelector<HTMLElement>(selector)?.focus()
      setFocus(null)
    }, 150)
    return () => clearTimeout(timer)
  }, [focus])

  const change = (next: (d: Draft) => Draft | null, tag?: string) => {
    // "Step removed. Undo" goes at the next change: its Undo would reverse that one instead.
    setAnnounce(null)
    setHistory((h) => {
      if (!h) return h
      const d = next(h.present)
      return d ? push(h, d, tag) : h
    })
  }

  const stepTypes = loaded && typeof loaded === "object" ? loaded.stepTypes : []
  const add = (ref: Ref, type: string) => {
    if (!draft) return
    const defaults = stepTypes.find((x) => x.type === type)?.defaults
    const r = insertStep(draft.body, draft.labels, ref, type, defaults, stepTypes)
    if (!r) return
    change((d) => ({ ...d, body: r.body }))
    setSelected(r.key)
    setAnnounce("added")
    setFocus({ name: r.key })
  }
  const link = (ref: Ref, to: string | undefined) =>
    change((d) => {
      const body = connect(d.body, ref, to, stepTypes)
      return body ? { ...d, body } : null
    })
  const rename = (key: string, name: string) =>
    change((d) => {
      const labels = { ...d.labels }
      if (name) labels[key] = name
      else delete labels[key]
      return { ...d, labels }
    }, `name:${key}`)
  const edit = (step: Step, tag?: string, resultLabels?: Record<string, string>) =>
    change((d) => ({ ...d, body: replaceStep(d.body, step), ...(resultLabels ? { result_labels: resultLabels } : {}) }), tag)
  const remove = (key: string, replacement: string | undefined) => {
    if (!draft) return
    const body = removeStep(draft.body, key, replacement)
    setRemoving(null)
    if (!body) return
    // Focus goes to the step before the removed one, else the trigger.
    const before = incoming(draft.body, key).find((r) => r.from)?.from ?? ""
    change((d) => {
      const labels = { ...d.labels }
      delete labels[key]
      return { ...d, body, labels }
    })
    setSelected(null)
    setAnnounce("removed")
    setFocus({ step: before })
  }
  const back = () => {
    setHistory((h) => (h ? undo(h) : h))
    setAnnounce(null)
  }

  React.useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!(e.ctrlKey || e.metaKey) || e.key.toLowerCase() !== "z") return
      // A text field keeps its own undo.
      // The check page shows none of the draft that an undo would change.
      if (onCheckPage.current) return
      if (e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement) return
      e.preventDefault()
      setAnnounce(null)
      setHistory((h) => (h ? (e.shiftKey ? redo(h) : undo(h)) : h))
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [])

  // On every page of the builder: a link held back without its question would look dead.
  const question = leaving ? <LeaveDialog t={t} onStay={leaving.stay} onLeave={leaving.leave} /> : null

  if (leave) return null
  if (loaded === "missing") {
    return (
      <div className="grid justify-items-start gap-2 p-4">
        <button type="button" className="min-h-6 text-sm text-primary hover:underline" onClick={onBack}>
          {t("admin.wf.title")}
        </button>
        <div className="grid w-full justify-items-start gap-2 rounded-lg border bg-card p-8">
          <h1 ref={missingHeading} tabIndex={-1} className="font-semibold">
            {t("admin.wf.builder.missingTitle")}
          </h1>
          <p className="text-sm text-muted-foreground">{t("admin.wf.builder.missingText")}</p>
          <Button className="h-11" onClick={onBack}>
            {t("admin.wf.gone.list")}
          </Button>
        </div>
      </div>
    )
  }
  if (loaded === "error") {
    return (
      <div className="grid justify-items-start gap-2 p-4">
        <button type="button" className="min-h-6 text-sm text-primary hover:underline" onClick={onBack}>
          {t("admin.wf.title")}
        </button>
        <div role="alert" className="grid w-full justify-items-start gap-2 rounded-lg border bg-card p-8">
          <h1 className="font-semibold">{t("admin.wf.builder.loadTitle")}</h1>
          <p className="text-sm text-muted-foreground">{t("admin.wf.builder.loadText")}</p>
          <Button className="h-11" onClick={load}>
            {t("admin.wf.retry")}
          </Button>
        </div>
        {question}
      </div>
    )
  }
  if (!loaded || !history || !draft) {
    return (
      <div role="status" aria-label={t("admin.wf.builder.loading")} className="grid gap-2 p-4">
        <Skeleton className="h-10 w-1/2" />
        <Skeleton className="h-11 w-40" />
        <div className="grid justify-items-center gap-10 py-6">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-[72px] w-60 rounded-lg" />
          ))}
        </div>
        {question}
      </div>
    )
  }

  const trigger = triggerName(t, draft.body.trigger, loaded.records)
  const shown = selected !== null && (selected === "" || draft.body.steps.some((s) => s.key === selected)) ? selected : null
  const types = loaded.stepTypes.map((x) => x.type)
  const fields = loaded.records.find((r) => r.key === draft.body.trigger.entity)?.fields ?? []
  const problems: Record<string, string> = {}
  for (const { problem, step } of found) {
    if (problem.step !== null && step && draft.body.steps.includes(step)) problems[problem.step] ??= problem.text ?? problemText(t, draft.body, draft.labels, loaded.stepTypes, problem, fields)
  }
  const shared = { rules: loaded.stepTypes, problems, t, body: draft.body, labels: draft.labels, trigger, types, selected: shown, onSelect: setSelected, onAdd: add }
  const mark = (list: Mark[]) => setFound(list.map((problem) => ({ problem, step: draft.body.steps.find((s) => s.key === problem.step) })))
  const time = (iso: string) => new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit", timeZone: loaded.zone }).format(new Date(iso))
  const save = saver.status
  const tab = "h-9 rounded-md px-3 text-sm has-checked:border has-checked:bg-background has-checked:font-semibold has-focus-visible:ring-2 has-focus-visible:ring-ring flex items-center"

  const narrowPage = narrow ? (
    <NarrowPage
      t={t}
      name={draft.name}
      status={save.state === "retrying" ? t("admin.wf.builder.retrying") : unsaved ? t(keeping ? "admin.wf.builder.saving" : "admin.wf.builder.notSaved") : undefined}
      detail={unsaved ? t("admin.wf.narrow.unsaved") : !publishing && unanswered.current ? t("admin.wf.narrow.unconfirmed", { n: unanswered.current.result.current_version + 1 }) : undefined}
      onList={onBack}
      onRetry={save.state === "failed" ? () => void saver.flush() : undefined}
    />
  ) : null

  // A 412 or a 404 hands the draft back to the builder.
  if (checking && !stopped) {
    // Hidden, not closed, in a narrow window: wider again, the person finds the page as it was.
    return (
      <>
      {narrowPage}
      {question}
      <div hidden={narrow}>
      <CheckPage
        t={t}
        client={client}
        workflowKey={workflowKey}
        draft={draft}
        records={loaded.records}
        stepTypes={loaded.stepTypes}
        trigger={trigger}
        flush={() => saver.flush(true)}
        etag={saver.etag}
        onConflict={saver.conflict}
        onGone={saver.gone}
        unanswered={unanswered}
        onPublishing={setPublishing}
        onRebase={(version) => {
          // Not a step of Undo: going back would put the draft under the version again.
          const rebase = (d: Draft): Draft => ({ ...d, base_version: version })
          setHistory((h) => h && { past: h.past.map(rebase), present: rebase(h.present), future: h.future.map(rebase) })
        }}
        onBack={(list) => {
          if (list) mark(list)
          setChecking(false)
        }}
        onList={onBack}
        onGoToStep={(key, list) => {
          mark(list)
          setChecking(false)
          setSelected(key)
          setFocus({ step: key })
        }}
        onGoToName={() => {
          setChecking(false)
          setRenaming(true)
        }}
        onPublished={(version) => (onPublished ?? onBack)(version)}
      />
      </div>
      </>
    )
  }

  if (narrow) {
    return (
      <>
        {narrowPage}
        {question}
      </>
    )
  }

  const warning = "m-4 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-nava-warning-border bg-nava-warning-subtle p-3"
  const warningIcon = <TriangleAlertIcon aria-hidden="true" className="size-5 shrink-0 text-nava-warning" />

  return (
    <div className="flex h-full min-h-0 flex-col">
      <header className="flex flex-wrap items-start justify-between gap-3 border-b bg-card p-4">
        <div className="grid gap-1">
          <nav aria-label={t("admin.wf.builder.breadcrumb")} className="flex items-center gap-2 text-sm">
            <button type="button" className="min-h-6 text-primary hover:underline" onClick={onBack}>
              {t("admin.wf.title")}
            </button>
            <span aria-hidden="true">{">"}</span>
            <span aria-current="page">{draft.name}</span>
          </nav>
          <div className="flex flex-wrap items-center gap-2">
            {renaming ? (
              <input
                autoFocus
                aria-label={t("admin.wf.builder.name")}
                className="h-11 rounded-md border bg-background px-3 text-xl font-semibold"
                maxLength={120}
                defaultValue={draft.name}
                onBlur={(e) => {
                  const name = e.target.value.trim()
                  if (name && name !== draft.name) change((d) => ({ ...d, name }))
                  setRenaming(false)
                }}
                onKeyDown={(e) => {
                  if (e.key === "Escape") e.currentTarget.value = draft.name
                  if (e.key === "Enter" || e.key === "Escape") e.currentTarget.blur()
                }}
              />
            ) : (
              <>
                <h1 data-builder-heading tabIndex={-1} className="text-xl font-semibold">
                  {draft.name}
                </h1>
                <Button variant="ghost" className="size-11" aria-label={t("admin.wf.builder.rename")} onClick={() => setRenaming(true)}>
                  <PencilIcon aria-hidden="true" />
                </Button>
              </>
            )}
            <span className="rounded-full bg-muted px-2 py-0.5 text-xs font-medium">{t("admin.wf.builder.draft")}</span>
            <span className="text-sm text-muted-foreground">{draft.base_version > 0 ? t("admin.wf.builder.based", { n: draft.base_version }) : t("admin.wf.builder.neverPublished")}</span>
            <span role="status" className="flex items-center gap-1 text-sm text-muted-foreground">
              {save.state === "saving" ? t("admin.wf.builder.saving") : null}
              {unsaved ? (
                <span className="flex items-center gap-1 text-nava-warning">
                  <TriangleAlertIcon aria-hidden="true" className="size-4" />
                  {t(save.state === "retrying" ? "admin.wf.builder.retrying" : "admin.wf.builder.notSaved")}
                </span>
              ) : null}
              {save.state === "saved" ? (
                <>
                  <CheckIcon aria-hidden="true" className="size-4" />
                  {t("admin.wf.builder.saved", { time: time(save.at) })}
                </>
              ) : null}
            </span>
          </div>
        </div>
        <div className="flex gap-2">
          <Button variant="outline" className="h-11 bg-card" disabled={history.past.length === 0} onClick={back}>
            <Undo2Icon aria-hidden="true" />
            {t("admin.wf.builder.undo")}
          </Button>
          <Button className="h-11" disabled={stopped || refused || keeping} onClick={() => setChecking(true)}>
            {t("admin.wf.builder.check")}
          </Button>
        </div>
      </header>

      <div className="flex items-center justify-between gap-2 border-b bg-card px-4 py-2">
        <fieldset className="flex gap-1 rounded-lg bg-muted p-1">
          <legend className="sr-only">{t("admin.wf.builder.view")}</legend>
          {(["canvas", "outline"] as const).map((v) => (
            <label key={v} className={tab}>
              <input type="radio" name="workflow-view" className="sr-only" checked={view === v} onChange={() => setView(v)} />
              {t(v === "canvas" ? "admin.wf.builder.canvas" : "admin.wf.builder.outline")}
            </label>
          ))}
        </fieldset>
        {view === "canvas" ? (
          <div className="flex gap-1">
            <Button variant="outline" className="size-11 bg-card" aria-label={t("admin.wf.builder.zoomOut")} onClick={() => canvas.current?.zoomOut()}>
              <MinusIcon aria-hidden="true" />
            </Button>
            <Button variant="outline" className="size-11 bg-card" aria-label={t("admin.wf.builder.zoomIn")} onClick={() => canvas.current?.zoomIn()}>
              <PlusIcon aria-hidden="true" />
            </Button>
            <Button variant="outline" className="size-11 bg-card" aria-label={t("admin.wf.builder.fit")} onClick={() => canvas.current?.fit()}>
              <ScanIcon aria-hidden="true" />
            </Button>
          </div>
        ) : null}
      </div>

      {save.state === "gone" || (keeping && save.state === "saving") ? (
        <div role="alert" className={warning}>
          {warningIcon}
          <div className="mr-auto">
            <p className="text-sm font-semibold">{t("admin.wf.gone.title")}</p>
            <p className="text-sm">{t("admin.wf.gone.text")}</p>
          </div>
          <Button variant="outline" className="h-11 bg-card" disabled={keeping} onClick={onBack}>
            {t("admin.wf.gone.list")}
          </Button>
          <Button
            className="h-11"
            disabled={keeping}
            onClick={() => {
              setKeeping(true)
              void saver
                .keepAsNew()
                .then((ok) => ok && setFocus({ heading: true }))
                .finally(() => setKeeping(false))
            }}
          >
            {t("admin.wf.gone.keep")}
          </Button>
        </div>
      ) : null}
      {save.state === "failed" ? (
        <div role="alert" className={warning}>
          {warningIcon}
          <div className="mr-auto">
            <p className="text-sm font-semibold">{t("admin.wf.builder.unsavedTitle")}</p>
            <p className="text-sm">{t("admin.wf.builder.unsavedText")}</p>
          </div>
          <Button variant="outline" className="h-11" onClick={() => void saver.flush().then((ok) => ok && setFocus({ heading: true }))}>
            {t("admin.wf.retry")}
          </Button>
        </div>
      ) : null}
      {save.state === "refused" ? (
        <div role="alert" className={warning}>
          {warningIcon}
          <p className="mr-auto text-sm font-semibold">{t(`admin.wf.refused.${save.code}`)}</p>
          {/* Another draft has to go first; a draft that is too large is saved again by the next change. */}
          {save.code === "too_many_drafts" ? (
            <div className="flex gap-3">
              {/* A new tab: these edits are not saved, and leaving the page would lose them. */}
              <a className={buttonVariants({ variant: "outline", className: "h-11 border-input! bg-card" })} href="/admin/workflows" target="_blank" rel="noopener">
                {t("admin.wf.refused.openList")}
                <ExternalLinkIcon aria-hidden="true" />
              </a>
              <Button variant="outline" className="h-11 bg-card" onClick={() => void saver.flush().then((ok) => ok && setFocus({ heading: true }))}>
                {t("admin.wf.retry")}
              </Button>
            </div>
          ) : null}
        </div>
      ) : null}
      {save.state === "conflict" ? (
        <div role="alert" className={warning}>
          {warningIcon}
          <div className="mr-auto">
            <p className="text-sm font-semibold">
              {save.by && save.at ? t("admin.wf.builder.conflictTitle", { name: save.by, time: time(save.at) }) : t("admin.wf.builder.conflictTitleNoName")}
            </p>
            <p className="text-sm">{t("admin.wf.builder.conflictText")}</p>
          </div>
          <Button variant="outline" className="h-11 bg-card" onClick={load}>
            {t("admin.wf.builder.loadTheirs")}
          </Button>
        </div>
      ) : null}
      {draft.body.steps.length >= MAX_STEPS ? (
        <p className="m-4 flex items-center gap-2 rounded-lg border bg-muted p-3 text-sm">
          <InfoIcon aria-hidden="true" className="size-4 shrink-0" />
          {t("admin.wf.builder.limit")}
        </p>
      ) : null}

      <div className="flex min-h-0 flex-1">
        <div className="min-w-0 flex-1 overflow-auto">
          {view === "canvas" ? <WorkflowCanvas ref={canvas} {...shared} onConnect={link} /> : <WorkflowOutline {...shared} onRemove={setRemoving} />}
        </div>
        {shown !== null ? (
          <StepPanel
            t={t}
            body={draft.body}
            labels={draft.labels}
            trigger={trigger}
            types={types}
            stepTypes={loaded.stepTypes}
            fields={fields}
            records={loaded.records}
            resultLabels={draft.result_labels ?? {}}
            onChange={edit}
            stepKey={shown}
            onClose={() => {
              setSelected(null)
              setFocus({ step: shown })
            }}
            onName={rename}
            onConnect={link}
            onAdd={add}
            onRemove={setRemoving}
          />
        ) : null}
      </div>

      {announce === "removed" ? (
        <div className="fixed bottom-4 left-1/2 flex -translate-x-1/2 items-center gap-4 rounded-lg bg-foreground px-4 py-2 text-sm text-background">
          {t("admin.wf.builder.removed")}
          <button type="button" className="min-h-11 font-semibold underline" onClick={back}>
            {t("admin.wf.builder.undo")}
          </button>
        </div>
      ) : null}
      <p aria-live="polite" className="sr-only" data-testid="announce">
        {announce ? `${t(announce === "added" ? "admin.wf.builder.added" : "admin.wf.builder.removed")} ${announce === "added" && shown ? stepName(draft.labels, shown) : ""}` : ""}
      </p>
      {removing !== null ? <RemoveStepDialog t={t} body={draft.body} labels={draft.labels} stepKey={removing} onCancel={() => setRemoving(null)} onRemove={(to) => remove(removing, to)} /> : null}
      {question}
    </div>
  )
}
