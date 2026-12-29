// What the list, the outline, the canvas and the side panel share: step names and icons, way-out labels, the
// "Add a step" menu and the narrow-screen rule.
import * as React from "react"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@nava/ui"
import { BellIcon, CirclePlayIcon, FlagIcon, HourglassIcon, NetworkIcon, SplitIcon, SquareDashedIcon, SquarePenIcon, TableIcon } from "lucide-react"

import type { DraftMessageId, DraftTranslate } from "../i18n"
import type { RecordType } from "./client"
import { canInsert, findStep, MAX_STEPS, plainText, type Ref, type WorkflowBody } from "./model"

const TYPES = ["condition", "branch", "timer", "wait_signal", "update_record", "action", "rules", "end"] as const
type KnownType = (typeof TYPES)[number]
const known = (type: string): type is KnownType => (TYPES as readonly string[]).includes(type)
const ICONS = { condition: SplitIcon, branch: NetworkIcon, timer: HourglassIcon, wait_signal: BellIcon, update_record: SquarePenIcon, action: CirclePlayIcon, rules: TableIcon, end: FlagIcon }

export const typeName = (t: DraftTranslate, type: string) => t(known(type) ? (`drafts.wf.step.${type}` as DraftMessageId) : "drafts.wf.step.other")

export function StepIcon({ type }: { type: string }) {
  const Icon = known(type) ? ICONS[type] : SquareDashedIcon
  return <Icon aria-hidden="true" className="size-4 shrink-0" />
}

/** The label, else the key (specs, "Names"). */
export const stepName = (labels: Record<string, string>, key: string) => labels[key] || plainText(key)

export function wayName(t: DraftTranslate, body: WorkflowBody, ref: Ref): string {
  const type = ref.from ? findStep(body, ref.from)?.type : undefined
  if (ref.way === "then") return t("drafts.wf.way.then")
  if (ref.way === "else") return t("drafts.wf.way.else")
  if (ref.way === "default") return t("drafts.wf.way.default")
  if (ref.way === "on_rejected") return t("drafts.wf.way.rejected")
  if (ref.way === "on_timeout") return t("drafts.wf.way.timer")
  if (ref.way.startsWith("cases/")) return t("drafts.wf.way.case", { n: Number(ref.way.slice(6)) + 1 })
  if (type === "timer") return t("drafts.wf.way.timer")
  if (type === "wait_signal") return t("drafts.wf.way.event")
  return t("drafts.wf.way.next")
}

export function lineName(t: DraftTranslate, body: WorkflowBody, labels: Record<string, string>, ref: Ref): string {
  if (ref.from === null) return t("drafts.wf.add.start")
  return t("drafts.wf.add.line", { from: stepName(labels, ref.from), way: wayName(t, body, ref) })
}

export function triggerName(t: DraftTranslate, trigger: { on: string; entity: string; field?: unknown }, types: RecordType[]): string {
  const type = types.find((x) => x.key === trigger.entity)
  const label = type?.label ?? trigger.entity
  if (trigger.on === "date.due") {
    const field = type?.date_fields?.find((f) => f.key === trigger.field)?.label ?? String(trigger.field ?? "")
    return t("drafts.wf.trigger.due", { type: label, field })
  }
  return t(trigger.on === "record.updated" ? "drafts.wf.trigger.updated" : "drafts.wf.trigger.created", { type: label })
}

/** One menu item per step type the server offers. */
export function StepItems({ t, body, refTo, types, onAdd }: { t: DraftTranslate; body: WorkflowBody; refTo: Ref; types: string[]; onAdd(ref: Ref, type: string): void }) {
  return types.map((type) => (
    <DropdownMenuItem key={type} className="min-h-11 items-start gap-3 px-2 py-1.5" disabled={!canInsert(body, refTo, type)} onSelect={() => onAdd(refTo, type)}>
      <StepIcon type={type} />
      <span className="flex flex-col">
        <span className="font-medium">{typeName(t, type)}</span>
        {known(type) ? (
          <span className="text-xs text-muted-foreground">
            {/* Below the step limit, only an End that would cut off the next step is refused. */}
            {t(!canInsert(body, refTo, type) && body.steps.length < MAX_STEPS ? "drafts.wf.step.end.cutOff" : (`drafts.wf.step.${type}.about` as DraftMessageId))}
          </span>
        ) : null}
      </span>
    </DropdownMenuItem>
  ))
}

/** The "Add a step" menu of one line. It lists what the server offers, never a fixed list. */
export function AddStepMenu({ t, body, refTo, types, trigger, label, onAdd }: {
  t: DraftTranslate
  body: WorkflowBody
  refTo: Ref
  types: string[]
  trigger: React.ReactElement
  /** The trigger's accessible name, which says which line it is on. */
  label: string
  onAdd(ref: Ref, type: string): void
}) {
  // A disabled "+" at the step limit (specs, "Limits").
  const full = !types.some((type) => canInsert(body, refTo, type))
  return (
    <DropdownMenu>
      <DropdownMenuTrigger disabled={full} aria-label={label} render={trigger} />
      <DropdownMenuContent aria-label={t("drafts.wf.add.title")} className="w-80">
        <p role="presentation" className="px-2 py-1 text-xs font-semibold text-muted-foreground">
          {t("drafts.wf.add.title")}
        </p>
        <StepItems t={t} body={body} refTo={refTo} types={types} onAdd={onAdd} />
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** Below 1024px the builder is not offered (owner decision, 2026-12-25). */
export function useNarrow(): boolean {
  const query = "(max-width: 1023px)"
  return React.useSyncExternalStore(
    (changed) => {
      const list = window.matchMedia(query)
      list.addEventListener("change", changed)
      return () => list.removeEventListener("change", changed)
    },
    () => window.matchMedia(query).matches,
  )
}
