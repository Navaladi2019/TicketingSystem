// The side panel of the builder: the frame around a step's form (name, ways out, Remove step), and the Remove step
// dialog (Stitch 01b41b8918ff43a0b74b0fe669d051e1). The form itself comes with S90's step types (P24-10), whose shape
// is not fixed, so the frame holds no fields of it.
import * as React from "react"
import { Button, Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@nava/ui"
import { PlusIcon, Trash2Icon, XIcon } from "lucide-react"

import type { DraftTranslate } from "../i18n"
import { allowedTargets, defaultReplacement, findStep, incoming, removalTargets, targetOf, waysOut, type Ref, type WorkflowBody } from "./model"
import { AddStepMenu, lineName, stepName, typeName, wayName } from "./parts"

const select = "h-11 w-full rounded-md border border-input bg-background px-3 text-sm"

export function StepPanel({ t, body, labels, trigger, types, stepKey, onClose, onName, onConnect, onAdd, onRemove }: {
  t: DraftTranslate
  body: WorkflowBody
  labels: Record<string, string>
  trigger: string
  types: string[]
  /** "" for the trigger. */
  stepKey: string
  onClose(): void
  onName(key: string, name: string): void
  onConnect(ref: Ref, to: string | undefined): void
  onAdd(ref: Ref, type: string): void
  onRemove(key: string): void
}) {
  const step = stepKey === "" ? undefined : findStep(body, stepKey)
  const title = step ? stepName(labels, step.key) : trigger
  const ids = React.useId()
  return (
    <aside aria-labelledby={`${ids}-title`} className="flex w-[360px] shrink-0 flex-col gap-4 overflow-y-auto border-l bg-background p-4">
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
          <label className="grid gap-1 text-sm font-medium">
            {t("drafts.wf.panel.name")}
            <input data-step-name={step.key} className={select} maxLength={120} value={labels[step.key] ?? ""} placeholder={step.key} onChange={(e) => onName(step.key, e.target.value)} />
          </label>
          {/* The step type's form goes here (P24-16). */}
          <div data-slot="step-form" />
          {waysOut(step).map((way) => {
            const ref: Ref = { from: step.key, way: way.id }
            const goTo = t("drafts.wf.way.goTo", { way: wayName(t, body, ref) })
            const targets = allowedTargets(body, ref)
            return (
              <div key={way.id} className="grid gap-1">
                <label className="grid gap-1 text-sm font-medium">
                  {goTo}
                  <select className={select} value={targetOf(body, ref) ?? ""} onChange={(e) => onConnect(ref, e.target.value || undefined)} aria-describedby={`${ids}-loop`}>
                    <option value="">{t("drafts.wf.panel.noStep")}</option>
                    {targets.map((key) => (
                      <option key={key} value={key}>
                        {stepName(labels, key)}
                      </option>
                    ))}
                  </select>
                </label>
                <AddStepMenu
                  t={t}
                  body={body}
                  refTo={ref}
                  types={types}
                  onAdd={onAdd}
                  label={`${t("drafts.wf.add.new")}. ${lineName(t, body, labels, ref)}`}
                  trigger={
                    <Button variant="ghost" className="h-11 justify-self-start text-primary">
                      <PlusIcon aria-hidden="true" />
                      {t("drafts.wf.add.new")}
                    </Button>
                  }
                />
              </div>
            )
          })}
          {waysOut(step).length > 0 ? (
            <p id={`${ids}-loop`} className="text-xs text-muted-foreground">
              {t("drafts.wf.panel.loopHint")}
            </p>
          ) : null}
          <div className="mt-auto border-t pt-3">
            <Button variant="ghost" className="h-11 text-destructive" onClick={() => onRemove(step.key)}>
              <Trash2Icon aria-hidden="true" />
              {t("drafts.wf.panel.remove")}
            </Button>
          </div>
        </>
      ) : (
        // The trigger's form (record type, event, conditions) comes with the step forms.
        <div data-slot="step-form" />
      )}
    </aside>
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
            <select className={select} value={to} onChange={(e) => setTo(e.target.value)}>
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
