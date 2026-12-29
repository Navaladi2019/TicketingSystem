// The side panel of the builder: the frame around a step's form (name, Remove step) with the form of ./StepForm, and
// the Remove step dialog (Stitch 01b41b8918ff43a0b74b0fe669d051e1). A step this console may not edit shows no form;
// one that tests an access policy shows what it tests as text (Stitch 5419d6c11c3d4a9eadf222421ca9a4e7).
import * as React from "react"
import { Button, Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@nava/ui"
import { LockIcon, Trash2Icon, XIcon } from "lucide-react"

import type { DraftTranslate } from "../i18n"
import type { RecordField, RecordType, StepType } from "./client"
import { getAt, isReadOnly } from "./form"
import { defaultReplacement, findStep, incoming, plainText, removalTargets, type Ref, type Step, type WorkflowBody, waysOut } from "./model"
import { stepName, typeName } from "./parts"
import { input, StepForm } from "./StepForm"

export function StepPanel({ t, body, labels, resultLabels, trigger, types, stepTypes, fields, records, stepKey, onClose, onName, onChange, onConnect, onAdd, onRemove }: {
  t: DraftTranslate
  body: WorkflowBody
  labels: Record<string, string>
  resultLabels: Record<string, string>
  trigger: string
  types: string[]
  stepTypes: StepType[]
  /** The fields of the trigger's record type. */
  fields: RecordField[]
  records: RecordType[]
  /** "" for the trigger. */
  stepKey: string
  onClose(): void
  onName(key: string, name: string): void
  onChange(step: Step, tag?: string, resultLabels?: Record<string, string>): void
  onConnect(ref: Ref, to: string | undefined): void
  onAdd(ref: Ref, type: string): void
  onRemove(key: string): void
}) {
  const step = stepKey === "" ? undefined : findStep(body, stepKey)
  const title = step ? stepName(labels, step.key) : trigger
  const ids = React.useId()
  const type = step ? stepTypes.find((x) => x.type === step.type) : undefined
  const readOnly = step ? isReadOnly(step, type) : false
  const testsPolicy = readOnly && !!step && getAt(step, "/policy") !== undefined
  return (
    <aside aria-labelledby={`${ids}-title`} className="flex w-[360px] shrink-0 flex-col gap-4 overflow-y-auto border-l bg-card p-4">
      <div className="flex items-start justify-between gap-2">
        <div>
          <h2 id={`${ids}-title`} className="text-base font-semibold">
            {title}
          </h2>
          <p className="text-xs text-muted-foreground">{step ? typeName(t, step.type) : t("drafts.wf.trigger.starts")}</p>
        </div>
        <Button variant="ghost" className="size-11" aria-label={t("drafts.wf.panel.close")} onClick={onClose}>
          <XIcon aria-hidden="true" />
        </Button>
      </div>
      {step ? (
        <>
          {testsPolicy ? (
            <PolicyTest t={t} body={body} labels={labels} step={step} records={records} />
          ) : readOnly ? (
            <>
              <Locked text={t("drafts.wf.panel.unknownControl")} />
              <dl className="grid gap-4">
                <Row term={t("drafts.wf.panel.name")} value={stepName(labels, step.key)} />
              </dl>
            </>
          ) : (
            <>
              <label className="grid gap-1 text-sm font-medium">
                {t("drafts.wf.panel.name")}
                <input data-step-name={step.key} className={input} maxLength={120} value={labels[step.key] ?? ""} placeholder={stepName({}, step.key)} onChange={(e) => onName(step.key, e.target.value)} />
              </label>
              {type ? (
                <>
                  <StepForm key={step.key} t={t} body={body} labels={labels} resultLabels={resultLabels} step={step} type={type} fields={fields} types={types} onChange={onChange} onConnect={onConnect} onAdd={onAdd} />
                  {waysOut(step).length > 0 ? <p className="text-xs text-muted-foreground">{t("drafts.wf.panel.loopHint")}</p> : null}
                </>
              ) : null}
            </>
          )}
          <div className="mt-auto border-t pt-3">
            <Button variant="ghost" className="h-11 text-destructive" onClick={() => onRemove(step.key)}>
              <Trash2Icon aria-hidden="true" />
              {t("drafts.wf.panel.remove")}
            </Button>
          </div>
        </>
      ) : null}
    </aside>
  )
}

/** Why a step can't be changed here. */
function Locked({ text }: { text: string }) {
  return (
    <p className="flex gap-2 rounded-md bg-muted p-3 text-[13px]">
      <LockIcon aria-hidden="true" className="size-4 shrink-0" />
      {text}
    </p>
  )
}

function Row({ term, value, detail }: { term: string; value: string; detail?: string | undefined }) {
  return (
    <div className="grid gap-1">
      <dt className="text-[13px] font-medium text-muted-foreground">{term}</dt>
      <dd className="text-sm break-words">{value}</dd>
      {detail ? <dd className="text-xs text-muted-foreground">{detail}</dd> : null}
    </div>
  )
}

/** What a policy test does, as text: nothing here can be changed. */
function PolicyTest({ t, body, labels, step, records }: { t: DraftTranslate; body: WorkflowBody; labels: Record<string, string>; step: Step; records: RecordType[] }) {
  const text = (pointer: string) => plainText(getAt(step, pointer))
  const who = text("/who")
  const op = text("/op")
  const record = text("/policy/entity_type")
  const goTo = (way: "then" | "else") => {
    const to = waysOut(step).find((w) => w.id === way)?.to
    return to && findStep(body, to) ? stepName(labels, to) : t("drafts.wf.panel.noStep")
  }
  const rows: Array<[string, string, string?]> = [
    [t("drafts.wf.panel.name"), stepName(labels, step.key)],
    [t("drafts.wf.policy.who"), who === "requester" || who === "assignee" ? t(`drafts.wf.policy.${who}`) : who],
    [t("drafts.wf.policy.tested"), op === "read" || op === "write" ? t(`drafts.wf.policy.${op}`) : op],
    [t("drafts.wf.policy.name"), text("/policy/name"), t("drafts.wf.policy.recordType", { type: records.find((r) => r.key === record)?.label ?? record })],
    [t("drafts.wf.way.goTo", { way: t("drafts.wf.way.then") }), goTo("then")],
    [t("drafts.wf.way.goTo", { way: t("drafts.wf.way.else") }), goTo("else")],
  ]
  return (
    <>
      <Locked text={t("drafts.wf.policy.notice")} />
      <dl className="grid gap-4">
        {rows.map(([term, value, detail]) => (
          <Row key={term} term={term} value={value} detail={detail} />
        ))}
      </dl>
    </>
  )
}

export function RemoveStepDialog({ t, body, labels, stepKey, onCancel, onRemove }: {
  t: DraftTranslate
  body: WorkflowBody
  labels: Record<string, string>
  stepKey: string
  onCancel(): void
  onRemove(replacement: string | undefined): void
}) {
  const [to, setTo] = React.useState(() => defaultReplacement(body, stepKey) ?? "")
  const cancel = React.useRef<HTMLButtonElement>(null)
  const sources = incoming(body, stepKey)
  const names = [...new Set(sources.flatMap((r) => (r.from ? [stepName(labels, r.from)] : [])))]
  const fromStart = sources.some((r) => r.from === null)
  const n = names.length + (fromStart ? 1 : 0)
  return (
    <Dialog open onOpenChange={(open) => !open && onCancel()}>
      <DialogContent showCloseButton={false} className="sm:max-w-md" initialFocus={() => cancel.current}>
        <DialogHeader>
          <DialogTitle>{t("drafts.wf.remove.title", { step: stepName(labels, stepKey) })}</DialogTitle>
          <DialogDescription>
            {n === 0 ? t("drafts.wf.remove.none") : t("drafts.wf.remove.leads", { n, names: [...(fromStart ? [t("drafts.wf.trigger.starts")] : []), ...names].join(", ") })}
          </DialogDescription>
        </DialogHeader>
        {n > 0 ? (
          <label className="grid gap-1 text-sm font-medium">
            {t("drafts.wf.remove.goTo")}
            <select className={input} value={to} onChange={(e) => setTo(e.target.value)}>
              <option value="">{t("drafts.wf.panel.noStep")}</option>
              {removalTargets(body, stepKey).map((key) => (
                <option key={key} value={key}>
                  {stepName(labels, key)}
                </option>
              ))}
            </select>
          </label>
        ) : null}
        <p className="text-xs text-muted-foreground">{t("drafts.wf.remove.undoable")}</p>
        <DialogFooter>
          <DialogClose render={<Button ref={cancel} variant="outline" className="h-11" />}>{t("drafts.wf.cancel")}</DialogClose>
          <Button variant="destructive" className="h-11" onClick={() => onRemove(to || undefined)}>
            {t("drafts.wf.panel.remove")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
